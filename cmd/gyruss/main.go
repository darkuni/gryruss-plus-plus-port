// Gyruss - Konami's 1983 arcade game, running natively in Go in a widescreen
// layout, with the Roland drum kit that Retrocade's Gyruss driver used.
//
// The game needs the original ROM set (gyruss.zip); put it next to the
// program or drag it onto the exe. A WAV.PAK given on the command line
// replaces the built-in drum kit. See package cabinet for the controls.
// Option -classic gives the plain original game, -plus the widescreen
// Gyruss+ view.
package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"

	"github.com/darkuni/gryruss-plus-plus-port/cabinet"
)

func main() {
	var opt cabinet.Options
	for _, arg := range os.Args[1:] {
		switch {
		case arg == "-classic" || arg == "--classic":
			opt.Classic = true
		case arg == "-plus" || arg == "--plus":
			opt.Plus = true
		case strings.EqualFold(filepath.Ext(arg), ".pak"):
			opt.DrumPak = arg
		case len(arg) > 0 && arg[0] != '-':
			opt.ROMPaths = append(opt.ROMPaths, arg)
		}
	}
	a, err := cabinet.New(opt)
	if err != nil {
		showError(err.Error())
	}
	ebiten.SetWindowTitle(cabinet.Name)
	ebiten.SetWindowSize(cabinet.WindowSize())
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(60)
	err = ebiten.RunGame(a)
	a.Close()
	if err != nil && !errors.Is(err, ebiten.Termination) {
		log.Fatal(err)
	}
}

// errApp shows a problem in the window, because the Windows build has no
// console to print to.
type errApp struct{ msg string }

func (e *errApp) Update() error { return nil }
func (e *errApp) Draw(s *ebiten.Image) {
	ebitenutil.DebugPrintAt(s, e.msg, 6, 6)
}
func (e *errApp) Layout(_, _ int) (int, int) { return 320, 240 }

func showError(msg string) {
	log.Print(msg)
	ebiten.SetWindowTitle("Gyruss - ROM problem")
	ebiten.SetWindowSize(320*3, 240*3)
	_ = ebiten.RunGame(&errApp{msg})
	os.Exit(1)
}
