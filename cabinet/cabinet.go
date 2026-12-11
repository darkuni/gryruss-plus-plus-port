// Package cabinet is Gyruss as an ebiten.Game that other programs can run: the
// standalone gyruss command and the MonroeWorld's Arcade++ collection both use
// it. Update returns ebiten.Termination when the player quits (in a host, Esc
// first ends a game in progress, back to the title screen).
//
// Gyruss - Konami's 1983 arcade game, running natively in Go in a widescreen
// layout, with the Roland drum kit that Retrocade's Gyruss driver used.
//
// The game needs the original ROM set (gyruss.zip) for its program, graphics
// and sound; none of Konami's data is bundled with this program. The Roland
// drum kit from Retrocade's Gyruss driver is built in (with permission); a
// "drums" folder of Audio01.wav..Audio07.wav next to the program replaces it,
// and a WAV.PAK can be given in Options.DrumPak.
//
// Controls: arrows move, Z / Space / Left Ctrl fire, 5 coin, 1 / 2 start,
// L widescreen / original upright, P Gyruss+ panels, D drums (Roland /
// original), - / = Roland drum level, S effects (Retrocade style / arcade
// chip), B bass (cabinet / full range), W stereo (blended / full
// separation), F11 full screen, Esc quit.
package cabinet

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/darkuni/gryruss-plus-plus-port/internal/achieve"
	"github.com/darkuni/gryruss-plus-plus-port/internal/hiscore"
	"image"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/darkuni/gryruss-plus-plus-port/internal/assets"
	"github.com/darkuni/gryruss-plus-plus-port/internal/board"
	"github.com/darkuni/gryruss-plus-plus-port/internal/dipui"
	"github.com/darkuni/gryruss-plus-plus-port/internal/drums"
	"github.com/darkuni/gryruss-plus-plus-port/internal/stats"
	"github.com/darkuni/gryruss-plus-plus-port/internal/video"
)

type Cabinet struct {
	b      *board.Board
	up     *image.RGBA
	hud    *image.RGBA
	land   *image.RGBA
	screen *ebiten.Image
	coin   int
	view   int // 0 widescreen, 1 original upright
	plus   bool
	roland bool
	kit    *board.Kit
	drumLv int // Roland kit level in percent of the default mix
	retro  bool
	wide   bool
	cab    bool
	pad    padTracker
	ring   *ring
	tr     *stats.Tracker
	frames int
	toast  string
	toastT int
	hsNext time.Time

	// DIP switch screen
	dip      *dipui.Screen
	hoverBtn bool
	prevNav  [5]bool
	dipMX    int
	dipMY    int
	// where the last picture went on the window, for mouse clicks
	k, ox, oy float64

	// embedded: running inside a host program (Arcade++)
	embedded bool
	player   *audio.Player
	hi       *hiscore.Table // the high-score table, kept between sessions
	ach      *achieve.Engine
	run      achRun // this game's achievement progress
}

// ring is a small stereo sample FIFO between the emulation and the audio
// device. The board always renders at board.SampleRate (its filters and drum
// playback are tuned for it); when the device runs at another rate, Read
// resamples with cubic interpolation.
type ring struct {
	mu   sync.Mutex
	buf  []float32 // interleaved L,R at board.SampleRate
	step float64   // source frames per output frame
	pos  float64   // read position in frames, from buf[0]
}

func newRing(outRate int) *ring {
	return &ring{step: float64(board.SampleRate) / float64(outRate), pos: 1}
}

func (r *ring) write(s []float32) {
	r.mu.Lock()
	r.buf = append(r.buf, s...)
	if over := len(r.buf) - board.SampleRate/2; over > 0 { // keep latency under 250 ms
		r.buf = r.buf[over&^1:]
	}
	r.mu.Unlock()
}

// Read streams the FIFO as 16-bit stereo little-endian samples.
func (r *ring) Read(out []byte) (int, error) {
	n := len(out) / 4
	r.mu.Lock()
	frames := len(r.buf) / 2
	for i := 0; i < n; i++ {
		var lv, rv float32
		if r.step == 1 {
			if len(r.buf) >= 2 {
				lv, rv = r.buf[0], r.buf[1]
				r.buf = r.buf[2:]
			}
		} else if j := int(r.pos); j+2 < frames {
			t := float32(r.pos - float64(j))
			lv = cubic(r.buf[2*(j-1)], r.buf[2*j], r.buf[2*(j+1)], r.buf[2*(j+2)], t)
			rv = cubic(r.buf[2*(j-1)+1], r.buf[2*j+1], r.buf[2*(j+1)+1], r.buf[2*(j+2)+1], t)
			r.pos += r.step
		}
		l, rr := int16(clamp(lv)*30000), int16(clamp(rv)*30000)
		out[4*i], out[4*i+1] = byte(l), byte(uint16(l)>>8)
		out[4*i+2], out[4*i+3] = byte(rr), byte(uint16(rr)>>8)
	}
	if r.step != 1 {
		// drop what has been played, keeping one frame of history
		if drop := int(r.pos) - 1; drop > 0 {
			r.buf = r.buf[2*drop:]
			r.pos -= float64(drop)
		}
	}
	r.mu.Unlock()
	return n * 4, nil
}

// cubic is Catmull-Rom interpolation between b and c.
func cubic(a, b, c, d, t float32) float32 {
	return b + 0.5*t*(c-a+t*(2*a-5*b+4*c-d+t*(3*(b-c)+d-a)))
}

func clamp(v float32) float32 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}

func (a *Cabinet) say(s string) { a.toast, a.toastT = s, 120 }

func (a *Cabinet) setDrums(roland bool) {
	if roland && a.kit == nil {
		a.say("NO DRUM KIT")
		roland = false
	}
	a.roland = roland
	if roland {
		a.b.SetKit(a.kit)
	} else {
		a.b.SetKit(nil)
	}
}

func (a *Cabinet) applyWidth() {
	if a.wide {
		board.Width = 1
	} else {
		board.Width = 0.6
	}
}

// kitGain is the Roland kit's gain at 100%. It was matched against a
// recording of Retrocade's Gyruss driver: the hi-hat band (5-10 kHz)
// against the melody band (0.6-3 kHz) comes out at the same ratio.
const kitGain = 0.8

func (a *Cabinet) setDrumLevel(lv int) {
	if lv < 0 {
		lv = 0
	}
	if lv > 200 {
		lv = 200
	}
	a.drumLv = lv
	if a.kit != nil {
		a.kit.Gain = kitGain * float64(lv) / 100
	}
}

func (a *Cabinet) Update() error {
	pd := a.pad.poll()
	if pd.quit {
		return a.quit()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF3) {
		a.dip.Reset()
	}
	if a.dip.Open {
		// the machine keeps running, with nothing pressed
		a.updateDips(pd)
		if inpututil.IsKeyJustPressed(ebiten.KeyF11) {
			ebiten.SetFullscreen(!ebiten.IsFullscreen())
		}
		a.b.System, a.b.P1, a.b.P2 = 0xff, 0xff, 0xff
		a.b.RunFrame()
		a.ring.write(a.b.DrainSamples())
		a.tr.Frame(a.b, 0xff)
		a.frames++
		if a.toastT > 0 {
			a.toastT--
		}
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return a.quit()
	}
	a.dipOpenInput(pd)
	if inpututil.IsKeyJustPressed(ebiten.KeyL) || pd.view {
		a.view = (a.view + 1) % 2
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyP) || pd.plus {
		a.plus = !a.plus
		if a.plus {
			a.say("GYRUSS+ ON")
		} else {
			a.say("GYRUSS+ OFF")
		}
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyD) || pd.drums {
		a.setDrums(!a.roland)
		if a.roland {
			a.say("DRUMS: ROLAND KIT")
		} else if a.kit != nil {
			a.say("DRUMS: ORIGINAL 8039")
		}
		a.saveSettings()
	}
	step := 0
	if inpututil.IsKeyJustPressed(ebiten.KeyMinus) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadSubtract) {
		step = -10
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEqual) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadAdd) {
		step = 10
	}
	if step != 0 {
		a.setDrumLevel(a.drumLv + step)
		a.say(fmt.Sprintf("ROLAND DRUM LEVEL %d%%", a.drumLv))
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyS) {
		a.retro = !a.retro
		a.b.SetRetroSFX(a.retro)
		if a.retro {
			a.say("EFFECTS: RETROCADE STYLE")
		} else {
			a.say("EFFECTS: ARCADE CHIP")
		}
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyW) {
		a.wide = !a.wide
		a.applyWidth()
		if a.wide {
			a.say("STEREO: FULL SEPARATION")
		} else {
			a.say("STEREO: BLENDED")
		}
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyB) {
		a.cab = !a.cab
		a.b.Cabinet = a.cab
		if a.cab {
			a.say("BASS: CABINET")
		} else {
			a.say("BASS: FULL RANGE")
		}
		a.saveSettings()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF11) {
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
	}
	down := ebiten.IsKeyPressed
	joy := byte(0xff)
	if down(ebiten.KeyLeft) || pd.left {
		joy &^= board.JoyLeft
	}
	if down(ebiten.KeyRight) || pd.right {
		joy &^= board.JoyRight
	}
	if down(ebiten.KeyUp) || pd.up {
		joy &^= board.JoyUp
	}
	if down(ebiten.KeyDown) || pd.down {
		joy &^= board.JoyDown
	}
	if down(ebiten.KeyZ) || down(ebiten.KeySpace) || down(ebiten.KeyControlLeft) || pd.fire {
		joy &^= board.JoyFire
	}
	sys := byte(0xff)
	if down(ebiten.Key1) || pd.start1 {
		sys &^= board.Start1
	}
	if down(ebiten.Key2) || pd.start2 {
		sys &^= board.Start2
	}
	if inpututil.IsKeyJustPressed(ebiten.Key5) || pd.coin {
		a.coin = 4
	}
	if a.coin > 0 {
		sys &^= board.Coin1
		a.coin--
	}
	if down(ebiten.Key9) {
		sys &^= board.Service
	}
	a.b.System, a.b.P1, a.b.P2 = sys, joy, joy

	a.b.RunFrame()
	a.ring.write(a.b.DrainSamples())
	a.tr.Frame(a.b, joy)
	a.updateAchievements()
	a.hi.Frame()
	a.frames++
	if a.toastT > 0 {
		a.toastT--
	}
	if a.frames%600 == 0 {
		a.saveStats()
	}
	return nil
}

func (a *Cabinet) Draw(screen *ebiten.Image) {
	pal := a.b.Palette()
	video.Upright(a.up, a.b.Frame[:], &pal)
	img := a.up
	if a.dip.Open {
		a.dip.Frames = a.frames
		a.dip.Draw(a.land)
		img = a.land
	} else if a.view == 0 {
		video.Upright(a.hud, a.b.Tiles[:], &pal)
		video.Landscape(a.land, a.up, a.hud)
		if a.plus {
			stats.DrawPanels(a.land, a.tr)
		}
		a.dip.DrawButton(a.land, dipButton, a.hoverBtn, a.tr.Active)
		a.drawAchievements(a.land, video.SideW)
		img = a.land
	} else {
		a.drawAchievements(a.up, 0)
	}
	if a.toastT > 0 {
		stats.DrawToast(img, a.toast)
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if a.screen == nil || a.screen.Bounds().Dx() != w || a.screen.Bounds().Dy() != h {
		a.screen = ebiten.NewImage(w, h)
	}
	a.screen.WritePixels(img.Pix)
	sw, sh := screen.Bounds().Dx(), screen.Bounds().Dy()
	k := float64(sw) / float64(w)
	if ky := float64(sh) / float64(h); ky < k {
		k = ky
	}
	if k >= 1 {
		k = float64(int(k))
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(k, k)
	a.k, a.ox, a.oy = k, (float64(sw)-k*float64(w))/2, (float64(sh)-k*float64(h))/2
	op.GeoM.Translate(a.ox, a.oy)
	screen.DrawImage(a.screen, op)
}

func (a *Cabinet) Layout(outW, outH int) (int, int) {
	// work in device pixels so the picture can be scaled by whole numbers
	s := ebiten.Monitor().DeviceScaleFactor()
	return int(float64(outW) * s), int(float64(outH) * s)
}

// ---- settings ----------------------------------------------------------------

type settings struct {
	View     int
	Plus     bool
	Roland   bool
	Drums    *int
	RetroSFX bool // zero-period tones silent, as Retrocade played them
	Cabinet  bool // bass roll-off like an arcade speaker
	Wide     bool // hard left / right split instead of the blended stereo
	DSW1     *int // DIP switch banks
	DSW2     *int
	DSW3     *int
}

func configFile(name string) string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "gyruss", name)
}

func (a *Cabinet) saveSettings() {
	f := configFile("settings.json")
	if f == "" {
		return
	}
	d1, d2, d3 := int(a.b.DSW1), int(a.b.DSW2), int(a.b.DSW3)
	d, _ := json.Marshal(settings{View: a.view, Plus: a.plus, Roland: a.roland, Drums: &a.drumLv, RetroSFX: a.retro, Cabinet: a.cab, Wide: a.wide, DSW1: &d1, DSW2: &d2, DSW3: &d3})
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	_ = os.WriteFile(f, d, 0o644)
}

func loadSettings() settings {
	s := settings{View: 0, Plus: true, Roland: true}
	if f := configFile("settings.json"); f != "" {
		if d, err := os.ReadFile(f); err == nil {
			_ = json.Unmarshal(d, &s)
		}
	}
	if s.View < 0 || s.View > 1 {
		s.View = 0
	}
	return s
}

func (a *Cabinet) saveStats() {
	if f := configFile("stats.json"); f != "" && a.tr.Dirty {
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		_ = a.tr.Save(f)
	}
}

// ---- ROM and drum kit lookup ---------------------------------------------------

func searchDirs() []string {
	dirs := []string{"."}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, d, filepath.Join(d, "roms"), filepath.Join(d, "..", "Resources"), filepath.Join(d, "..", "..", ".."))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, home)
	}
	return dirs
}

// FindROMs returns the ROM sets it can find next to the program, in a
// "roms" folder there, the working directory or home.
func FindROMs() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range searchDirs() {
		for _, n := range []string{"gyruss.zip", "gyrussce.zip", "gyrussb.zip", "venus.zip"} {
			c, _ := filepath.Abs(filepath.Join(d, n))
			if seen[c] {
				continue
			}
			if _, err := os.Stat(c); err == nil {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// findKit picks the drum kit: the given WAV.PAK, a drums folder of
// AudioNN.wav files, or the built-in Roland kit.
func findKit(pak string) *board.Kit {
	try := func(k *drums.Kit, err error) *board.Kit {
		if err != nil || k == nil {
			return nil
		}
		return &board.Kit{Samples: k.Samples, Rate: k.Rate, Gain: 1}
	}
	if pak != "" {
		if k := try(drums.FromPak(pak)); k != nil {
			return k
		}
	}
	// a drums folder of AudioNN.wav files lets players swap in their own kit
	for _, d := range searchDirs() {
		for _, p := range []string{"drums", "gyruss_drums"} {
			if k := try(drums.FromWavDir(filepath.Join(d, p))); k != nil {
				return k
			}
		}
	}
	return try(drums.Builtin(), nil)
}

// romProblem explains a ROM loading failure, for the error New returns.
func romProblem(err error, paths []string) string {
	var me *assets.MissingError
	switch {
	case len(paths) == 0:
		return "ROM set not found.\n\nPut gyruss.zip next to\ngyruss.exe, or drag the zip\nonto the exe."
	case errors.As(err, &me):
		m := "Found:\n"
		for _, p := range paths {
			m += "  " + filepath.Base(p) + "\n"
		}
		m += "\nbut these files are missing:\n"
		for i, n := range me.Missing {
			m += " " + n
			if i%4 == 3 {
				m += "\n"
			}
		}
		return m
	}
	return fmt.Sprintf("Could not load the ROMs:\n%v", err)
}

// Name is the game's title; ROMZips the MAME sets it can use.
const Name = "Gyruss"

var ROMZips = []string{"gyruss.zip", "gyrussce.zip", "gyrussb.zip", "venus.zip"}

// Options for New.
type Options struct {
	// ROMPaths are the ROM zips; empty searches the usual places (FindROMs).
	ROMPaths []string
	// DrumPak is a Retrocade WAV.PAK to use for the Roland drums.
	DrumPak string
	// Classic: the plain original game (upright, no read-outs, 8039 drums,
	// effects and bass as the board makes them). Plus forces the widescreen
	// Gyruss+ view. Neither: the remembered settings.
	Classic, Plus bool
	// Audio is the host's audio context. Nil makes one at board.SampleRate.
	Audio *audio.Context
	// Embedded means a host owns the window.
	Embedded bool
}

// New loads the ROMs, boots the machine and starts its sound. A ROM problem
// comes back as an error whose text explains it.
func New(opt Options) (*Cabinet, error) {
	paths := opt.ROMPaths
	if len(paths) == 0 {
		paths = FindROMs()
	}
	roms, err := assets.Load(paths...)
	if err != nil {
		return nil, errors.New(romProblem(err, paths))
	}
	b := board.New(roms)
	st := loadSettings()
	for _, v := range []struct {
		p   *int
		dst *byte
	}{{st.DSW1, &b.DSW1}, {st.DSW2, &b.DSW2}, {st.DSW3, &b.DSW3}} {
		if v.p != nil {
			*v.dst = byte(*v.p)
		}
	}
	if opt.Classic {
		st.View, st.Plus, st.Roland, st.RetroSFX, st.Cabinet, st.Wide = 1, false, false, false, false, true
	} else if opt.Plus {
		st.View, st.Plus = 0, true
	}
	ctx := opt.Audio
	if ctx == nil {
		ctx = audio.NewContext(board.SampleRate)
	}
	a := &Cabinet{
		b:        b,
		up:       image.NewRGBA(image.Rect(0, 0, video.ScreenW, video.ScreenH)),
		hud:      image.NewRGBA(image.Rect(0, 0, video.ScreenW, video.ScreenH)),
		land:     image.NewRGBA(image.Rect(0, 0, video.LandW, video.LandH)),
		ring:     newRing(ctx.SampleRate()),
		view:     st.View,
		plus:     st.Plus,
		kit:      findKit(opt.DrumPak),
		tr:       stats.New(),
		embedded: opt.Embedded,
	}
	b.OnDrum = func(cmd byte) { b.TriggerDrum(int(cmd)) }
	a.dip = b.DIPScreen()
	a.dip.Changed, a.dip.Say = a.saveSettings, a.say
	lv := 100
	if st.Drums != nil {
		lv = *st.Drums
	}
	a.setDrumLevel(lv)
	a.setDrums(st.Roland)
	a.retro, a.cab, a.wide = st.RetroSFX, st.Cabinet, st.Wide
	a.applyWidth()
	b.SetRetroSFX(a.retro)
	b.Cabinet = a.cab
	a.toastT = 0
	if f := configFile("stats.json"); f != "" {
		a.tr.Load(f)
	}
	a.tr.Attach(b)
	a.ach = achieve.New(achievementGame, achievementList, ctx)
	{
		mem := a.b.MainRAM[:] // MAME hiscore.dat's gyruss entry
		a.hi = hiscore.New("gyruss",
			hiscore.Region{Mem: mem, Off: 0x488, Len: 0x28, Start: 0x00, End: 0x83},
			hiscore.Region{Mem: mem, Off: 0x40b, Len: 0x3, Start: 0x00, End: 0x01})
	}
	a.player, err = ctx.NewPlayer(a.ring)
	if err != nil {
		return nil, err
	}
	a.player.SetBufferSize(70 * time.Millisecond)
	a.player.Play()
	return a, nil
}

// WindowSize is the window size the standalone program opens with.
func WindowSize() (int, int) { return video.LandW * 3, video.LandH * 3 }

// Close stops the sound and saves statistics and settings.
func (a *Cabinet) Close() {
	if a.player != nil {
		a.player.Pause()
		_ = a.player.Close()
		a.player = nil
	}
	a.saveStats()
	a.saveSettings()
}

// quit is Esc or the Select+Start hold. Standalone it closes the program. In
// a host it first ends a game in progress with a PCB reset, which brings the
// title screen back; from the title screen it hands control back to the host.
func (a *Cabinet) quit() error {
	if a.embedded && a.tr.Active {
		a.dip.Reset()
		a.tr.Active = false
		return nil
	}
	return ebiten.Termination
}
