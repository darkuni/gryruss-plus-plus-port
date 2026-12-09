package board

import (
	"os"
	"testing"

	"github.com/darkuni/gryruss-plus-plus-port/internal/assets"
)

// TestLivesSwitch checks the DIP screen's switches reach the game: a game
// started with Lives on 5 has two more reserve ships than one on 3. Needs
// the ROM set: GYRUSS_ROMS=path/to/gyruss.zip go test ./internal/board
func TestLivesSwitch(t *testing.T) {
	zip := os.Getenv("GYRUSS_ROMS")
	if zip == "" {
		t.Skip("GYRUSS_ROMS not set")
	}
	roms, err := assets.Load(zip)
	if err != nil {
		t.Fatal(err)
	}
	reserve := func(lives byte) byte {
		b := New(roms)
		s := b.DIPScreen()
		s.Set(1, b.DSW2&^0x03|lives) // as a click on the LIVES setting does
		s.Reset()
		for f := 0; f < 900; f++ {
			b.System = 0xff
			if f >= 300 && f < 304 {
				b.System &^= Coin1
			}
			if f >= 400 && f < 404 {
				b.System &^= Start1
			}
			b.RunFrame()
			b.DrainSamples()
		}
		return b.MainRAM[0x600]
	}
	three, five := reserve(0x03), reserve(0x01)
	t.Logf("reserve ships: lives 3 -> %d, lives 5 -> %d", three, five)
	if five != three+2 {
		t.Fatalf("lives switch didn't reach the game: %d vs %d", three, five)
	}
}
