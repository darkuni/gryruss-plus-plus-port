package cabinet

import (
	"os"
	"testing"

	"github.com/darkuni/gryruss-plus-plus-port/internal/achieve"
	"github.com/darkuni/gryruss-plus-plus-port/internal/assets"
	"github.com/darkuni/gryruss-plus-plus-port/internal/board"
	"github.com/darkuni/gryruss-plus-plus-port/internal/stats"
)

// TestAchievementsPlay runs a scripted game (lives held) and lists what
// unlocks, and when. ROM: $ROM_ZIP.
func TestAchievementsPlay(t *testing.T) {
	zip := os.Getenv("ROM_ZIP")
	if zip == "" {
		t.Skip("ROM_ZIP not set")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	r, err := assets.Load(zip)
	if err != nil {
		t.Fatal(err)
	}
	b := board.New(r)
	a := &Cabinet{b: b, tr: stats.New()}
	a.tr.Attach(b)
	a.ach = achieve.New(achievementGame, achievementList, nil)
	var lastForm byte
	for f := 0; f < 60000; f++ {
		sys, joy := byte(0xff), byte(0xff)
		switch {
		case f >= 300 && f < 306:
			sys &^= board.Coin1
		case f >= 360 && f < 366:
			sys &^= board.Start1
		}
		if f > 400 {
			if f%10 < 5 {
				joy &^= board.JoyFire
			}
			if f%400 < 200 {
				joy &^= board.JoyLeft
			}
		}
		b.System, b.P1, b.P2 = sys, joy, joy
		if f < 58000 && a.tr.Active {
			b.MainRAM[gyReserve] = 2
		}
		b.RunFrame()
		b.DrainSamples()
		a.tr.Frame(b, joy)
		if v := b.MainRAM[gyFormBonus]; v != lastForm {
			t.Logf("f%d form bonus %02x stage %d", f, v, b.MainRAM[gyStage]+1)
			lastForm = v
		}
		before := map[int]bool{}
		for _, d := range achievementList {
			before[d.ID] = a.ach.Has(d.ID)
		}
		a.updateAchievements()
		for _, d := range achievementList {
			if a.ach.Has(d.ID) && !before[d.ID] {
				t.Logf("frame %5d stage %d: %s", f, b.MainRAM[gyStage]+1, d.Title)
			}
		}
	}
	t.Logf("counts %+v", a.tr.GameP[0])
	n, total, p, all := a.ach.Count()
	t.Logf("%d / %d achievements, %d / %d points", n, total, p, all)
}
