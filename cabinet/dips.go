package cabinet

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/darkuni/gryruss-plus-plus-port/internal/dipui"
	"github.com/darkuni/gryruss-plus-plus-port/internal/video"
)

// dipButton is where the DIP SWITCHES button sits in the left bar, between
// the all-time statistics and the reserve ships.
var dipButton = dipui.Rect{X: 3, Y: 176, W: video.SideW - 8, H: 14}

// canvas converts a window position to canvas pixels.
func (a *Cabinet) canvas(x, y int) (int, int) {
	if a.k == 0 {
		return -1, -1
	}
	return int((float64(x) - a.ox) / a.k), int((float64(y) - a.oy) / a.k)
}

// dipOpenInput handles the ways into the DIP screen while it is closed:
// Tab, a left stick click, or a click on the button (not during a game).
func (a *Cabinet) dipOpenInput(pd padState) {
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) || pd.dips {
		a.openDips(pd.dips)
		return
	}
	a.hoverBtn = false
	if a.view != 0 || a.tr.Active {
		return
	}
	mx, my := a.canvas(ebiten.CursorPosition())
	a.hoverBtn = dipui.In(dipButton, mx, my)
	if a.hoverBtn && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		a.openDips(false)
	}
	for _, id := range inpututil.AppendJustPressedTouchIDs(nil) {
		if tx, ty := a.canvas(ebiten.TouchPosition(id)); dipui.In(dipButton, tx, ty) {
			a.openDips(false)
		}
	}
}

func (a *Cabinet) openDips(pad bool) {
	a.dip.Open, a.dip.Focus = true, -1
	if pad {
		a.dip.Focus = 0
	}
	pd := a.pad.last
	a.prevNav = [5]bool{pd.left, pd.right, pd.up, pd.down, pd.a}
}

// updateDips handles the DIP screen while it is open.
func (a *Cabinet) updateDips(pd padState) {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyTab) || pd.dips || pd.b {
		a.dip.Open = false
		return
	}
	// mouse: the item under the pointer is highlighted, a click changes it
	cx, cy := ebiten.CursorPosition()
	mx, my := a.canvas(cx, cy)
	if cx != a.dipMX || cy != a.dipMY {
		a.dipMX, a.dipMY = cx, cy
		a.dip.Hover(mx, my)
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		a.dip.ClickAt(mx, my)
	}
	for _, id := range inpututil.AppendJustPressedTouchIDs(nil) {
		a.dip.ClickAt(a.canvas(ebiten.TouchPosition(id)))
	}
	// keyboard / gamepad: move the highlight, change the highlighted item
	k := inpututil.IsKeyJustPressed
	nav := [5]bool{pd.left, pd.right, pd.up, pd.down, pd.a}
	edge := func(i int) bool { return nav[i] && !a.prevNav[i] }
	switch {
	case k(ebiten.KeyLeft) || k(ebiten.KeyUp) || edge(0) || edge(2):
		a.dip.Move(-1)
	case k(ebiten.KeyRight) || k(ebiten.KeyDown) || edge(1) || edge(3):
		a.dip.Move(1)
	}
	if k(ebiten.KeyEnter) || k(ebiten.KeySpace) || edge(4) {
		a.dip.Activate()
	}
	a.prevNav = nav
}
