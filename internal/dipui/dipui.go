// Package dipui is the on-screen DIP switch screen shared by the arcade
// ports: the switch banks drawn as they sit on the PCB with every switch
// clickable, every setting listed (click to step through it), and a RESET
// button, because most games only read their switches at start up.
//
// The package is self-contained (its own font and drawing helpers) so the
// same file can be dropped into every port. Each game supplies a Spec, taken
// from MAME's driver for the game, and hooks to read and write its banks.
//
// The screen draws onto a 384x216 canvas.
package dipui

import (
	"fmt"
	"image"
	"image/color"
)

// Setting is one named value of a field. Warn shows it in red.
type Setting struct {
	Value byte
	Name  string
	Warn  bool
}

// Field is a group of switch bits with a meaning.
type Field struct {
	Bank     int
	Mask     byte
	Name     string
	Settings []Setting
	Other    string // shown for a value not in Settings ("" = "?")
}

// Bank is one block of 8 switches. Switch[i] is the number printed on the
// PCB for bit i (1..8, from MAME's DIPLOCATION); 0 means bit i is not a
// switch (wired to something else) and can't be changed.
type Bank struct {
	Name    string // as printed on the PCB, e.g. "SW1"
	Port    string // the port name in MAME, e.g. "DSW0"
	Default byte
	Switch  [8]int
}

// Spec describes a game's switches.
type Spec struct {
	Title  string // e.g. "MR. DO! DIP SWITCHES"
	Banks  []Bank
	Fields []Field
	Notes  []string // a few short lines shown under the settings
}

// Straight is Switch numbering where bit 0 is switch 1.
var Straight = [8]int{1, 2, 3, 4, 5, 6, 7, 8}

// Reversed is Switch numbering where bit 0 is switch 8.
var Reversed = [8]int{8, 7, 6, 5, 4, 3, 2, 1}

// Screen holds the DIP screen's state.
type Screen struct {
	Spec    *Spec
	Get     func(bank int) byte
	Set     func(bank int, v byte)
	OnReset func()       // reset the machine
	Changed func()       // the switches were changed (save them)
	Say     func(string) // show a message
	Open    bool
	Focus   int    // highlighted item: under the mouse, or moved to with keys / pad; -1 none
	Boot    []byte // banks as they were at the last reset
	Frames  int
}

// New makes a screen and records the current switches as the ones the
// machine started with.
func New(spec *Spec, get func(int) byte, set func(int, byte)) *Screen {
	s := &Screen{Spec: spec, Get: get, Set: set, Focus: -1}
	s.Snapshot()
	return s
}

// Snapshot records the current switches as the ones the machine started with.
func (a *Screen) Snapshot() {
	a.Boot = make([]byte, len(a.Spec.Banks))
	for i := range a.Boot {
		a.Boot[i] = a.Get(i)
	}
}

// Defaults returns the factory settings of every bank.
func (sp *Spec) Defaults() []byte {
	d := make([]byte, len(sp.Banks))
	for i, b := range sp.Banks {
		d[i] = b.Default
	}
	return d
}

// AtDefaults reports whether every bank is at its factory setting.
func (a *Screen) AtDefaults() bool {
	for i, b := range a.Spec.Banks {
		if a.Get(i) != b.Default {
			return false
		}
	}
	return true
}

// Pending reports whether a switch changed since the last reset.
func (a *Screen) Pending() bool {
	for i := range a.Spec.Banks {
		if a.Get(i) != a.Boot[i] {
			return true
		}
	}
	return false
}

// Hit is a clickable area.
type Hit struct {
	R    Rect
	kind int
	bank int
	bit  int
	fld  int
}

const (
	hitSwitch = iota
	hitField
	hitReset
	hitDefaults
	hitClose
)

const (
	CanvasW = 384
	CanvasH = 216
	bankX   = 14
	swW     = 10
	swH     = 22
	listX   = 136
	listW   = 236
	listY   = 34
)

// layout positions, which depend on how many banks and fields there are
func (a *Screen) bankY(i int) int {
	if len(a.Spec.Banks) <= 2 {
		return 34 + i*78
	}
	return 34 + i*45
}

func (a *Screen) bankBodyH() int {
	if len(a.Spec.Banks) <= 2 {
		return swH + 8
	}
	return swH + 4
}

func (a *Screen) resetY() int {
	if len(a.Spec.Banks) <= 2 {
		return 164
	}
	return 172
}

func (a *Screen) rowH() int {
	n := len(a.Spec.Fields)
	h := 15
	for n*h > 150 && h > 11 {
		h--
	}
	return h
}

// slot is where switch number n (1..8) of a bank is drawn.
func (a *Screen) slot(bank, n int) Rect {
	by := a.bankY(bank)
	off := 8
	if len(a.Spec.Banks) > 2 {
		off = 6
	}
	return Rect{bankX + 6 + (n-1)*(swW+2), by + off, swW, swH}
}

// bitFor returns the bit of a bank that switch number n is, or -1.
func (b Bank) bitFor(n int) int {
	for i, s := range b.Switch {
		if s == n {
			return i
		}
	}
	return -1
}

// Hits lists the clickable areas.
func (a *Screen) Hits() []Hit {
	var hs []Hit
	for bank, bk := range a.Spec.Banks {
		by := a.bankY(bank)
		for n := 1; n <= 8; n++ {
			bit := bk.bitFor(n)
			if bit < 0 {
				continue
			}
			// the whole column is clickable: no gaps between switches, from
			// the top of the red body down to the switch number
			x := bankX + 5 + (n-1)*(swW+2)
			w := swW + 2
			if n == 1 {
				x, w = bankX, w+5
			}
			if n == 8 {
				w += 5
			}
			hs = append(hs, Hit{R: Rect{x, by + 4, w, a.bankBodyH() + 10}, kind: hitSwitch, bank: bank, bit: bit})
		}
	}
	rh := a.rowH()
	for i := range a.Spec.Fields {
		hs = append(hs, Hit{R: Rect{listX, listY + i*rh, listW, rh - 2}, kind: hitField, fld: i})
	}
	ry := a.resetY()
	hs = append(hs,
		Hit{R: Rect{bankX, ry, 112, 18}, kind: hitReset},
		Hit{R: Rect{bankX, ry + 24, 54, 14}, kind: hitDefaults},
		Hit{R: Rect{bankX + 58, ry + 24, 54, 14}, kind: hitClose},
	)
	return hs
}

// At returns the index of the item at canvas position (x, y), or -1.
func (a *Screen) At(x, y int) int {
	for i, h := range a.Hits() {
		if In(h.R, x, y) {
			return i
		}
	}
	return -1
}

func (a *Screen) set(bank int, v byte) {
	a.Set(bank, v)
	if a.Changed != nil {
		a.Changed()
	}
}

// Click performs the action of hit h.
func (a *Screen) Click(h Hit) {
	switch h.kind {
	case hitSwitch:
		a.set(h.bank, a.Get(h.bank)^byte(1<<h.bit))
	case hitField:
		f := a.Spec.Fields[h.fld]
		v := a.Get(f.Bank)
		next := f.Settings[0].Value
		for i, s := range f.Settings {
			if v&f.Mask == s.Value {
				next = f.Settings[(i+1)%len(f.Settings)].Value
				break
			}
		}
		a.set(f.Bank, v&^f.Mask|next)
	case hitReset:
		a.Reset()
	case hitDefaults:
		for i, d := range a.Spec.Defaults() {
			a.Set(i, d)
		}
		if a.Changed != nil {
			a.Changed()
		}
		if a.Say != nil {
			a.Say("FACTORY SETTINGS")
		}
	case hitClose:
		a.Open = false
	}
}

// ClickAt performs the action at canvas position (x, y), if any, and
// highlights it. It reports whether something was there.
func (a *Screen) ClickAt(x, y int) bool {
	i := a.At(x, y)
	if i < 0 {
		return false
	}
	a.Focus = i
	a.Click(a.Hits()[i])
	return true
}

// Activate performs the highlighted item (keyboard Enter / gamepad A).
func (a *Screen) Activate() {
	hs := a.Hits()
	if a.Focus >= 0 && a.Focus < len(hs) {
		a.Click(hs[a.Focus])
	}
}

// Move moves the highlight by d items (keyboard / gamepad).
func (a *Screen) Move(d int) {
	n := len(a.Hits())
	if a.Focus < 0 {
		a.Focus = 0
		return
	}
	a.Focus = ((a.Focus+d)%n + n) % n
}

// Hover highlights the item under the mouse, if any.
func (a *Screen) Hover(x, y int) {
	if i := a.At(x, y); i >= 0 {
		a.Focus = i
	}
}

// Reset resets the machine and remembers the switches it started with.
func (a *Screen) Reset() {
	if a.OnReset != nil {
		a.OnReset()
	}
	a.Snapshot()
	if a.Say != nil {
		a.Say("MACHINE RESET")
	}
}

// Describe returns the setting name of field f for bank value v.
func (f Field) Describe(v byte) string {
	for _, s := range f.Settings {
		if v&f.Mask == s.Value {
			return s.Name
		}
	}
	if f.Other != "" {
		return f.Other
	}
	return "?"
}

func (f Field) warn(v byte) bool {
	for _, s := range f.Settings {
		if v&f.Mask == s.Value {
			return s.Warn
		}
	}
	return false
}

// ---- drawing ------------------------------------------------------------------

var (
	pcbGreen  = color.RGBA{18, 60, 34, 255}
	dipRed    = color.RGBA{190, 30, 30, 255}
	dipEdge   = color.RGBA{120, 15, 15, 255}
	dipSlot   = color.RGBA{70, 10, 10, 255}
	knob      = color.RGBA{245, 245, 235, 255}
	btnFace   = color.RGBA{50, 70, 55, 255}
	btnEdge   = color.RGBA{80, 110, 85, 255}
	btnFocus  = color.RGBA{255, 220, 60, 255}
	resetFace = color.RGBA{170, 25, 25, 255}
	colTitle  = color.RGBA{255, 220, 60, 255}
	colLabel  = color.RGBA{120, 220, 90, 255}
	colValue  = color.RGBA{255, 255, 255, 255}
	colDim    = color.RGBA{120, 130, 120, 255}
	colRed    = color.RGBA{235, 60, 50, 255}
)

func ifFocus(f bool, normal color.RGBA) color.RGBA {
	if f {
		return btnFocus
	}
	return normal
}

// switchRange describes which switches a field uses, e.g. "SW2-5..8".
func (a *Screen) switchRange(f Field) string {
	b := a.Spec.Banks[f.Bank]
	lo, hi := 9, 0
	for bit := 0; bit < 8; bit++ {
		if f.Mask>>bit&1 != 0 {
			n := b.Switch[bit]
			if n < lo {
				lo = n
			}
			if n > hi {
				hi = n
			}
		}
	}
	switch {
	case hi == lo:
		return fmt.Sprintf("%s-%d", b.Name, lo)
	case hi-lo == 1:
		return fmt.Sprintf("%s-%d,%d", b.Name, lo, hi)
	}
	return fmt.Sprintf("%s-%d..%d", b.Name, lo, hi)
}

// Draw draws the DIP switch screen over a 384x216 canvas.
func (a *Screen) Draw(dst *image.RGBA) {
	Fill(dst, Rect{0, 0, CanvasW, CanvasH}, pcbGreen)
	DrawText(dst, bankX, 8, a.Spec.Title, colTitle, 2)
	DrawText(dst, bankX, 22, "CLICK A SWITCH OR A SETTING. THE GAME READS THEM AT START UP, SO PRESS RESET.", colDim, 1)
	hs := a.Hits()
	focus := -1
	if a.Focus >= 0 && a.Focus < len(hs) {
		focus = a.Focus
	}
	hi := 0
	for bank, bk := range a.Spec.Banks {
		by := a.bankY(bank)
		v := a.Get(bank)
		bodyH := a.bankBodyH()
		body := Rect{bankX, by + 4, 8*(swW+2) + 10, bodyH}
		Box(dst, body, dipRed, dipEdge)
		DrawText(dst, body.X+body.W+4, body.Y+2, "ON", knob, 1)
		DrawText(dst, body.X+body.W+4, body.Y+body.H-7, "OFF", colDim, 1)
		DrawText(dst, bankX, by-4, fmt.Sprintf("%s  (%s %02X)", bk.Name, bk.Port, v), colValue, 1)
		if v != a.Boot[bank] {
			DrawText(dst, bankX+TextWidth(fmt.Sprintf("%s  (%s %02X)  ", bk.Name, bk.Port, v), 1), by-4, "CHANGED", colRed, 1)
		}
		for n := 1; n <= 8; n++ {
			r := a.slot(bank, n)
			bit := bk.bitFor(n)
			Fill(dst, r, dipSlot)
			if bit < 0 {
				// not a switch on this board (wired elsewhere)
				DrawText(dst, r.X+4, body.Y+body.H+2, "-", colDim, 1)
				continue
			}
			on := v>>bit&1 == 0 // active low: ON grounds the bit
			k := Rect{r.X + 2, r.Y + swH - 11, r.W - 4, 9}
			if on {
				k.Y = r.Y + 2
			}
			Fill(dst, k, knob)
			DrawText(dst, r.X+4, body.Y+body.H+2, fmt.Sprint(n), colValue, 1)
			if hi == focus {
				Outline(dst, Rect{r.X - 1, r.Y - 1, r.W + 2, r.H + 2}, btnFocus)
			}
			hi++
		}
	}
	// the settings list; the switch column clears the longest name
	rangeX := 76
	for _, f := range a.Spec.Fields {
		if w := TextWidth(f.Name, 1) + 14; w > rangeX {
			rangeX = w
		}
	}
	for i, f := range a.Spec.Fields {
		h := hs[hi+i]
		v := a.Get(f.Bank)
		Box(dst, h.R, btnFace, ifFocus(hi+i == focus, btnEdge))
		ty := h.R.Y + (h.R.H-5)/2
		DrawText(dst, h.R.X+4, ty, f.Name, colLabel, 1)
		DrawText(dst, h.R.X+rangeX, ty, a.switchRange(f), colDim, 1)
		val := f.Describe(v)
		col := colValue
		if f.warn(v) {
			col = colRed
		}
		DrawText(dst, h.R.X+h.R.W-4-TextWidth(val, 1), ty, val, col, 1)
	}
	// notes under the list
	ny := listY + len(a.Spec.Fields)*a.rowH() + 4
	for _, n := range append(append([]string{}, a.Spec.Notes...), "TAB OR ESC CLOSES. ARROWS / D-PAD MOVE, ENTER / A CHANGES.") {
		for _, l := range wrap(n, CanvasW-listX-4) {
			if ny > CanvasH-8 {
				break
			}
			DrawText(dst, listX, ny, l, colDim, 1)
			ny += 8
		}
	}
	// buttons
	nb := len(hs)
	rs := hs[nb-3]
	Box(dst, rs.R, resetFace, ifFocus(nb-3 == focus, color.RGBA{255, 120, 120, 255}))
	Centred(dst, rs.R, "RESET", knob, 2)
	if a.Pending() && a.Frames/20%2 == 0 {
		DrawText(dst, rs.R.X, rs.R.Y-8, "RESET TO APPLY CHANGES", colRed, 1)
	}
	df := hs[nb-2]
	Box(dst, df.R, btnFace, ifFocus(nb-2 == focus, btnEdge))
	Centred(dst, df.R, "DEFAULTS", colValue, 1)
	cl := hs[nb-1]
	Box(dst, cl.R, btnFace, ifFocus(nb-1 == focus, btnEdge))
	Centred(dst, cl.R, "CLOSE", colValue, 1)
}

// DrawButton draws a DIP SWITCHES button at r. While a game is being played
// it is greyed out: a switch change needs a reset, which would end the game.
func (a *Screen) DrawButton(dst *image.RGBA, r Rect, hover, inGame bool) {
	label := "DIP SWITCHES"
	if !a.AtDefaults() {
		label = "DIP SWITCHES *"
	}
	if inGame {
		Box(dst, r, color.RGBA{22, 26, 22, 255}, color.RGBA{45, 52, 45, 255})
		Centred(dst, r, label, color.RGBA{70, 78, 70, 255}, 1)
		return
	}
	Box(dst, r, btnFace, ifFocus(hover, btnEdge))
	Centred(dst, r, label, colValue, 1)
}

// wrap splits s into lines no wider than w pixels, at spaces.
func wrap(s string, w int) []string {
	var lines []string
	for TextWidth(s, 1) > w {
		cut := -1
		for i := range s {
			if s[i] == ' ' && TextWidth(s[:i], 1) <= w {
				cut = i
			}
		}
		if cut <= 0 {
			break
		}
		lines = append(lines, s[:cut])
		s = s[cut+1:]
	}
	return append(lines, s)
}

// ---- helpers ------------------------------------------------------------------

// Rect is a rectangle on the canvas.
type Rect struct{ X, Y, W, H int }

// In reports whether (x, y) is inside r.
func In(r Rect, x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// Fill paints a rectangle.
func Fill(dst *image.RGBA, r Rect, c color.RGBA) {
	b := dst.Bounds()
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if image.Pt(x, y).In(b) {
				o := dst.PixOffset(x, y)
				dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = c.R, c.G, c.B, c.A
			}
		}
	}
}

// Outline draws a rectangle's edge.
func Outline(dst *image.RGBA, r Rect, c color.RGBA) {
	for x := r.X; x < r.X+r.W; x++ {
		dst.SetRGBA(x, r.Y, c)
		dst.SetRGBA(x, r.Y+r.H-1, c)
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		dst.SetRGBA(r.X, y, c)
		dst.SetRGBA(r.X+r.W-1, y, c)
	}
}

// Box is a filled rectangle with an edge.
func Box(dst *image.RGBA, r Rect, fill, edge color.RGBA) {
	Fill(dst, r, fill)
	Outline(dst, r, edge)
}

// Centred draws s in the middle of r.
func Centred(dst *image.RGBA, r Rect, s string, c color.RGBA, scale int) {
	DrawText(dst, r.X+(r.W-TextWidth(s, scale))/2, r.Y+(r.H-5*scale)/2, s, c, scale)
}
