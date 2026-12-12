package audition

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestWaveEnvelope(t *testing.T) {
	env := make(Envelope, 500)
	block := make([]byte, 4*WaveRate)
	place := func(sample int, value float32) {
		binary.LittleEndian.PutUint32(block[4*sample:], math.Float32bits(value))
	}
	place(0, -1)
	place(WaveRate/2, -.5)
	place(WaveRate-1, .125)
	env.Merge(block)
	clear(block)
	place(0, .5)
	place(47, -.25)
	place(200, float32(math.NaN()))
	place(WaveRate-1, 1.2)
	env.Merge(block)
	if env[0] != 255 || env[1] != 64 || env[250] != 128 || env[499] != 255 || env[8] != 0 {
		t.Fatal("stereo peaks", env[:10], env[250], env[499])
	}
	if bars := env.Bars(0, 1000, 100); len(bars) != 100 || bars[0] != 255 || bars[49] != 0 || bars[50] != 128 || bars[99] != 255 {
		t.Fatal(bars)
	}
	if bars := env.Bars(500, 502, 600); bars[0] != 128 || bars[599] != 128 {
		t.Fatal("small range lost a peak")
	}
	for _, v := range [][5]int64{{1000, 18000, 0, 0, 18000}, {250, 18000, 2000, 0, 2000}, {6250, 18000, 2000, 5250, 7250}, {18000, 18000, 10000, 8000, 18000}, {0, 1000, 2000, 0, 1000}} {
		start, end := WaveWindow(v[0], v[1], v[2])
		if start != v[3] || end != v[4] {
			t.Fatal(v, start, end)
		}
	}
}
