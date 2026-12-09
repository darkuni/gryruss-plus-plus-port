package cabinet

import (
	"math"
	"testing"
)

// A 1 kHz tone resampled from 44.1 to 48 kHz keeps its frequency and level.
func TestRingResample(t *testing.T) {
	r := newRing(48000)
	in := make([]float32, 2*4410)
	for i := 0; i < 4410; i++ {
		v := float32(0.5 * math.Sin(2*math.Pi*1000*float64(i)/44100))
		in[2*i], in[2*i+1] = v, v
	}
	r.write(in)
	out := make([]byte, 4*4000)
	r.Read(out)
	cross, peak := 0, 0.0
	prev := int16(0)
	for i := 0; i < 4000; i++ {
		v := int16(uint16(out[4*i]) | uint16(out[4*i+1])<<8)
		if i > 0 && prev < 0 && v >= 0 {
			cross++
		}
		prev = v
		peak = math.Max(peak, math.Abs(float64(v)))
	}
	// 4000 samples at 48 kHz = 83.3 ms = 83 cycles of 1 kHz
	if cross < 82 || cross > 84 {
		t.Fatalf("zero crossings %d, want ~83", cross)
	}
	if peak < 14500 || peak > 15500 {
		t.Fatalf("peak %v, want ~15000", peak)
	}
}
