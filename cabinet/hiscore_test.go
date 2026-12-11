package cabinet

import (
	"bytes"
	"os"
	"testing"

	"github.com/darkuni/gryruss-plus-plus-port/internal/assets"
	"github.com/darkuni/gryruss-plus-plus-port/internal/board"
	"github.com/darkuni/gryruss-plus-plus-port/internal/hiscore"
)

// TestHiscoreRestore boots the game twice: the first time the table is
// taken from the game, the second time a saved (changed) table must go in
// once the game has set its own up. ROM: $ROM_ZIP.
func TestHiscoreRestore(t *testing.T) {
	zip := os.Getenv("ROM_ZIP")
	if zip == "" {
		t.Skip("ROM_ZIP not set")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	var first []byte
	for pass := 0; pass < 2; pass++ {
		r, err := assets.Load(zip)
		if err != nil {
			t.Fatal(err)
		}
		b := board.New(r)
		a := &Cabinet{b: b}
		{
			mem := a.b.MainRAM[:] // MAME hiscore.dat's gyruss entry
			a.hi = hiscore.New("gyruss",
				hiscore.Region{Mem: mem, Off: 0x488, Len: 0x28, Start: 0x00, End: 0x83},
				hiscore.Region{Mem: mem, Off: 0x40b, Len: 0x3, Start: 0x00, End: 0x01})
		}
		f := 0
		for ; f < 3000 && !a.hi.Restored(); f++ {
			b.System, b.P1, b.P2 = 0xff, 0xff, 0xff
			b.RunFrame()
			b.DrainSamples()
			a.hi.Frame()
		}
		if !a.hi.Restored() {
			t.Fatalf("pass %d: the table never matched its set-up values", pass)
		}
		// and it has to stay: run on through the attract mode
		for k := 0; k < 2000; k++ {
			b.System, b.P1, b.P2 = 0xff, 0xff, 0xff
			b.RunFrame()
			b.DrainSamples()
			a.hi.Frame()
		}
		got := a.hi.Snapshot()
		t.Logf("pass %d: restored at frame %d, table % x", pass, f, got)
		if pass == 0 {
			first = got
			// save a changed table: what pass 1 must find in memory
			mod := append([]byte(nil), got...)
			for i := range mod {
				if mod[i] == 0 {
					mod[i] = 0x05
					break
				}
			}
			os.MkdirAll(dirOf(hiscore.Path("x")), 0o755)
			os.WriteFile(hiscore.Path(a.hi.Game()), mod, 0o644)
			first = mod
			continue
		}
		if !bytes.Equal(got, first) {
			t.Fatalf("restored table % x, want % x", got, first)
		}
	}
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[:i]
		}
	}
	return "."
}
