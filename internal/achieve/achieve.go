// Package achieve is the achievement engine shared by MonroeWorld's
// Arcade++ ports: the list for a game, the player's progress (one file for
// every game, shared by the standalone builds and Arcade++), the rules for
// when achievements can be earned, and the unlock pop-up and chime.
//
// The same file is copied into each game's repository; keep the copies
// identical.
package achieve

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2/audio"
)

// Def is one achievement. IDs are stable: never renumber or reuse one.
type Def struct {
	ID     int
	Title  string
	Desc   string
	Points int
	Kind   string // "progression", "win" or "" (as RetroAchievements types them)
}

// File is the progress file, shared by every game and by Arcade++.
type File struct {
	Disabled bool                         `json:"disabled,omitempty"`
	Games    map[string]map[string]string `json:"games"` // game -> id -> unlock time (RFC 3339)
}

var mu sync.Mutex

// Path is where the progress file lives.
func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "monroeworld-arcadepp", "achievements.json")
}

// Load reads the progress file (an empty one if there is none).
func Load() File {
	mu.Lock()
	defer mu.Unlock()
	return load()
}

func load() File {
	f := File{Games: map[string]map[string]string{}}
	if d, err := os.ReadFile(Path()); err == nil {
		_ = json.Unmarshal(d, &f)
	}
	if f.Games == nil {
		f.Games = map[string]map[string]string{}
	}
	return f
}

// Update reads the file, lets fn change it and writes it back.
func Update(fn func(f *File)) error {
	mu.Lock()
	defer mu.Unlock()
	f := load()
	fn(&f)
	d, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, d, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Engine runs one game's achievements.
type Engine struct {
	Game string
	Defs []Def

	got      map[int]time.Time
	disabled bool
	eligible bool
	why      string // why achievements are off, for the side bar
	toasts   []toast
	ctx      *audio.Context
	chime    []byte
	checked  time.Time
}

type toast struct {
	d Def
	t int // frames shown
}

// New loads a game's progress. ctx (may be nil) plays the unlock chime.
func New(game string, defs []Def, ctx *audio.Context) *Engine {
	e := &Engine{Game: game, Defs: defs, ctx: ctx, eligible: true}
	e.reload()
	return e
}

func (e *Engine) reload() {
	f := Load()
	e.disabled = f.Disabled
	e.got = map[int]time.Time{}
	for k, v := range f.Games[e.Game] {
		id, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		t, _ := time.Parse(time.RFC3339, v)
		e.got[id] = t
	}
	e.checked = time.Now()
}

// SetEligible says whether the machine is set up as stock (factory DIP
// switches); why is shown when it isn't.
func (e *Engine) SetEligible(ok bool, why string) { e.eligible, e.why = ok, why }

// Active reports whether achievements can be earned right now.
func (e *Engine) Active() bool { return !e.disabled && e.eligible }

// Status is a short line for the side bar: "" when achievements are live.
func (e *Engine) Status() string {
	switch {
	case e.disabled:
		return "ACHIEVEMENTS OFF"
	case !e.eligible:
		return e.why
	}
	return ""
}

// Showing reports whether a pop-up is on screen (for hosts that only draw
// an overlay when there is one).
func (e *Engine) Showing() bool { return len(e.toasts) > 0 }

// Has reports whether an achievement is earned.
func (e *Engine) Has(id int) bool { _, ok := e.got[id]; return ok }

// Count is earned / total achievements and points.
func (e *Engine) Count() (got, total, gotPts, totalPts int) {
	for _, d := range e.Defs {
		total++
		totalPts += d.Points
		if e.Has(d.ID) {
			got++
			gotPts += d.Points
		}
	}
	return
}

// Unlock awards an achievement (once, and only while Active).
func (e *Engine) Unlock(id int) {
	if !e.Active() || e.Has(id) {
		return
	}
	var def *Def
	for i := range e.Defs {
		if e.Defs[i].ID == id {
			def = &e.Defs[i]
		}
	}
	if def == nil {
		return
	}
	now := time.Now()
	e.got[id] = now
	_ = Update(func(f *File) {
		if f.Games[e.Game] == nil {
			f.Games[e.Game] = map[string]string{}
		}
		f.Games[e.Game][strconv.Itoa(id)] = now.UTC().Format(time.RFC3339)
	})
	e.toasts = append(e.toasts, toast{d: *def})
	e.playChime()
}

// Frame ages the pop-ups and picks up changes made elsewhere (Arcade++'s
// options page) every few seconds. Call once per frame.
func (e *Engine) Frame() {
	if len(e.toasts) > 0 {
		e.toasts[0].t++
		if e.toasts[0].t > toastFrames {
			e.toasts = e.toasts[1:]
		}
	}
	if time.Since(e.checked) > 3*time.Second {
		e.reload()
	}
}

// Sorted is the list in display order (by ID).
func (e *Engine) Sorted() []Def {
	d := append([]Def(nil), e.Defs...)
	sort.Slice(d, func(i, j int) bool { return d[i].ID < d[j].ID })
	return d
}

// ---- the pop-up ----------------------------------------------------------

const toastFrames = 240

var (
	colBox   = color.RGBA{16, 20, 44, 235}
	colEdge  = color.RGBA{255, 210, 60, 255}
	colHead  = color.RGBA{255, 210, 60, 255}
	colTitle = color.RGBA{255, 255, 255, 255}
	colDesc  = color.RGBA{150, 190, 255, 255}
)

// DrawToast draws the current pop-up centred at the bottom of the area
// x0..x0+w of dst (the play field).
func (e *Engine) DrawToast(dst *image.RGBA, x0, w int) {
	if len(e.toasts) == 0 {
		return
	}
	t := e.toasts[0]
	b := dst.Bounds()
	bw := min(w-8, 196)
	bh := 30
	// slide up in the first 12 frames, down in the last 12
	off := 0
	if t.t < 12 {
		off = (12 - t.t) * (bh + 6) / 12
	} else if t.t > toastFrames-12 {
		off = (t.t - (toastFrames - 12)) * (bh + 6) / 12
	}
	x := x0 + (w-bw)/2
	y := b.Max.Y - bh - 6 + off
	fill(dst, x, y, bw, bh, colBox)
	fill(dst, x, y, bw, 1, colEdge)
	fill(dst, x, y+bh-1, bw, 1, colEdge)
	fill(dst, x, y, 1, bh, colEdge)
	fill(dst, x+bw-1, y, 1, bh, colEdge)
	head := "ACHIEVEMENT UNLOCKED"
	pts := strconv.Itoa(t.d.Points) + " PTS"
	text(dst, x+5, y+4, head, colHead)
	text(dst, x+bw-5-textWidth(pts), y+4, pts, colHead)
	text(dst, x+5, y+13, clip(t.d.Title, (bw-10)/4), colTitle)
	text(dst, x+5, y+21, clip(t.d.Desc, (bw-10)/4), colDesc)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-2]) + ".."
}

func fill(dst *image.RGBA, x, y, w, h int, c color.RGBA) {
	r := image.Rect(x, y, x+w, y+h).Intersect(dst.Bounds())
	a := uint32(c.A)
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			o := dst.PixOffset(px, py)
			p := dst.Pix[o : o+4 : o+4]
			p[0] = uint8((uint32(c.R)*a + uint32(p[0])*(255-a)) / 255)
			p[1] = uint8((uint32(c.G)*a + uint32(p[1])*(255-a)) / 255)
			p[2] = uint8((uint32(c.B)*a + uint32(p[2])*(255-a)) / 255)
			p[3] = 255
		}
	}
}

// ---- the chime -----------------------------------------------------------

// playChime plays a short rising arpeggio (C6 E6 G6 C7, soft square).
func (e *Engine) playChime() {
	if e.ctx == nil {
		return
	}
	if e.chime == nil {
		rate := float64(e.ctx.SampleRate())
		notes := []float64{1046.5, 1318.5, 1568.0, 2093.0}
		step := int(rate * 0.07)
		n := step*len(notes) + int(rate*0.35)
		buf := make([]byte, 0, n*8)
		for i := 0; i < n; i++ {
			v := 0.0
			for k, f := range notes {
				start := k * step
				if i < start {
					continue
				}
				t := float64(i-start) / rate
				env := math.Exp(-t * 7)
				ph := math.Mod(t*f, 1)
				sq := 1.0
				if ph > 0.5 {
					sq = -1
				}
				v += 0.06 * env * (0.6*sq + 0.4*math.Sin(2*math.Pi*t*f))
			}
			bits := math.Float32bits(float32(v))
			for ch := 0; ch < 2; ch++ {
				buf = append(buf, byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
			}
		}
		e.chime = buf
	}
	p := e.ctx.NewPlayerF32FromBytes(e.chime)
	p.Play()
}

// ---- a tiny 3x5 font ------------------------------------------------------

var glyphs = map[rune][5]string{
	'0': {"###", "# #", "# #", "# #", "###"}, '1': {" # ", "## ", " # ", " # ", "###"},
	'2': {"###", "  #", "###", "#  ", "###"}, '3': {"###", "  #", "###", "  #", "###"},
	'4': {"# #", "# #", "###", "  #", "  #"}, '5': {"###", "#  ", "###", "  #", "###"},
	'6': {"###", "#  ", "###", "# #", "###"}, '7': {"###", "  #", "  #", "  #", "  #"},
	'8': {"###", "# #", "###", "# #", "###"}, '9': {"###", "# #", "###", "  #", "###"},
	'A': {"###", "# #", "###", "# #", "# #"}, 'B': {"## ", "# #", "## ", "# #", "## "},
	'C': {"###", "#  ", "#  ", "#  ", "###"}, 'D': {"## ", "# #", "# #", "# #", "## "},
	'E': {"###", "#  ", "## ", "#  ", "###"}, 'F': {"###", "#  ", "## ", "#  ", "#  "},
	'G': {"###", "#  ", "# #", "# #", "###"}, 'H': {"# #", "# #", "###", "# #", "# #"},
	'I': {"###", " # ", " # ", " # ", "###"}, 'J': {"  #", "  #", "  #", "# #", "###"},
	'K': {"# #", "# #", "## ", "# #", "# #"}, 'L': {"#  ", "#  ", "#  ", "#  ", "###"},
	'M': {"# #", "###", "###", "# #", "# #"}, 'N': {"## ", "# #", "# #", "# #", "# #"},
	'O': {"###", "# #", "# #", "# #", "###"}, 'P': {"###", "# #", "###", "#  ", "#  "},
	'Q': {"###", "# #", "# #", "###", "  #"}, 'R': {"## ", "# #", "## ", "# #", "# #"},
	'S': {"###", "#  ", "###", "  #", "###"}, 'T': {"###", " # ", " # ", " # ", " # "},
	'U': {"# #", "# #", "# #", "# #", "###"}, 'V': {"# #", "# #", "# #", "# #", " # "},
	'W': {"# #", "# #", "###", "###", "# #"}, 'X': {"# #", "# #", " # ", "# #", "# #"},
	'Y': {"# #", "# #", " # ", " # ", " # "}, 'Z': {"###", "  #", " # ", "#  ", "###"},
	':': {"   ", " # ", "   ", " # ", "   "}, '-': {"   ", "   ", "###", "   ", "   "},
	'.': {"   ", "   ", "   ", "   ", " # "}, '/': {"  #", "  #", " # ", "#  ", "#  "},
	'+': {"   ", " # ", "###", " # ", "   "}, ',': {"   ", "   ", "   ", " # ", "#  "},
	'!': {" # ", " # ", " # ", "   ", " # "}, '?': {"###", "  #", " ##", "   ", " # "},
	'%': {"# #", "  #", " # ", "#  ", "# #"},
	'(': {" # ", "#  ", "#  ", "#  ", " # "}, ')': {" # ", "  #", "  #", "  #", " # "},
	'\'': {" # ", " # ", "   ", "   ", "   "}, '*': {"   ", "# #", " # ", "# #", "   "}, ' ': {"   ", "   ", "   ", "   ", "   "},
}

func textWidth(s string) int {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	return n*4 - 1
}

func text(dst *image.RGBA, x, y int, s string, c color.RGBA) {
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		g, ok := glyphs[r]
		if !ok {
			g = glyphs[' ']
		}
		for gy, row := range g {
			for gx, ch := range row {
				if ch == '#' {
					px, py := x+gx, y+gy
					if image.Pt(px, py).In(dst.Bounds()) {
						o := dst.PixOffset(px, py)
						dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = c.R, c.G, c.B, 255
					}
				}
			}
		}
		x += 4
	}
}
