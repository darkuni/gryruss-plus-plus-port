package cabinet

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// fitScale picks the picture's scale: a whole number when that costs little
// of the window, otherwise the exact fit (the picture fills the window).
func fitScale(k float64) float64 {
	if ki := math.Floor(k); ki >= 1 && ki/k >= 0.92 {
		return ki
	}
	return k
}

var sharpBuf *ebiten.Image

// drawScaled draws src with op (a scale of k, then a move). A whole-number
// scale is drawn directly; any other is first magnified by the next whole
// number, pixel for pixel, then brought down to size smoothly, so pixels
// stay sharp and even.
func drawScaled(dst, src *ebiten.Image, op *ebiten.DrawImageOptions, k float64) {
	if k == math.Floor(k) || k < 1 {
		dst.DrawImage(src, op)
		return
	}
	n := math.Ceil(k)
	w, h := src.Bounds().Dx()*int(n), src.Bounds().Dy()*int(n)
	if sharpBuf == nil || sharpBuf.Bounds().Dx() != w || sharpBuf.Bounds().Dy() != h {
		sharpBuf = ebiten.NewImage(w, h)
	}
	up := &ebiten.DrawImageOptions{}
	up.GeoM.Scale(n, n)
	sharpBuf.DrawImage(src, up)
	ox, oy := op.GeoM.Apply(0, 0)
	down := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	down.GeoM.Scale(k/n, k/n)
	down.GeoM.Translate(ox, oy)
	dst.DrawImage(sharpBuf, down)
}
