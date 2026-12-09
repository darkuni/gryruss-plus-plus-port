// dipshot runs the game headless with a little random play and writes PNGs
// of the widescreen picture (with the Gyruss+ panels and the DIP SWITCHES
// button) and of the DIP switch screen (development tool):
//
//	dipshot <gyruss.zip> <out-prefix> <frames...>
package main

import (
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"os"
	"strconv"

	"github.com/darkuni/gryruss-plus-plus-port/internal/assets"
	"github.com/darkuni/gryruss-plus-plus-port/internal/board"
	"github.com/darkuni/gryruss-plus-plus-port/internal/dipui"
	"github.com/darkuni/gryruss-plus-plus-port/internal/stats"
	"github.com/darkuni/gryruss-plus-plus-port/internal/video"
)

func save(img image.Image, name string) {
	o, _ := os.Create(name)
	png.Encode(o, img)
	o.Close()
}

func main() {
	roms, err := assets.Load(os.Args[1])
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	b := board.New(roms)
	tr := stats.New()
	tr.Attach(b)
	dip := b.DIPScreen()
	dipButton := dipui.Rect{X: 3, Y: 176, W: video.SideW - 8, H: 14} // as in cmd/gyruss
	want := map[int]bool{}
	last := 0
	for _, a := range os.Args[3:] {
		n, _ := strconv.Atoi(a)
		want[n] = true
		if n > last {
			last = n
		}
	}
	up := image.NewRGBA(image.Rect(0, 0, video.ScreenW, video.ScreenH))
	hud := image.NewRGBA(image.Rect(0, 0, video.ScreenW, video.ScreenH))
	land := image.NewRGBA(image.Rect(0, 0, video.LandW, video.LandH))
	r := rand.New(rand.NewSource(3))
	dirs := []byte{board.JoyLeft, board.JoyRight, board.JoyUp, board.JoyDown}
	dir := byte(0)
	for f := 1; f <= last; f++ {
		sys, joy := byte(0xff), byte(0xff)
		switch {
		case f >= 300 && f < 304:
			sys &^= board.Coin1
		case f >= 400 && f < 404:
			sys &^= board.Start1
		case f > 500:
			if f%30 == 0 {
				dir = dirs[r.Intn(4)]
			}
			joy &^= dir
			if f%8 < 3 {
				joy &^= board.JoyFire
			}
		}
		b.System, b.P1, b.P2 = sys, joy, joy
		b.RunFrame()
		b.DrainSamples()
		tr.Frame(b, joy)
		if want[f] {
			pal := b.Palette()
			video.Upright(up, b.Frame[:], &pal)
			video.Upright(hud, b.Tiles[:], &pal)
			video.Landscape(land, up, hud)
			stats.DrawPanels(land, tr)
			dip.DrawButton(land, dipButton, false, tr.Active)
			save(land, fmt.Sprintf("%s%05d.png", os.Args[2], f))
		}
	}
	b.DSW2 = 0x38 // 255 lives
	dip.Focus = 3
	dip.Draw(land)
	save(land, os.Args[2]+"dips.png")
}
