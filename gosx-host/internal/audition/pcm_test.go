package audition

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestWorkingPCM(t *testing.T) {
	le := binary.LittleEndian
	header := PCMHeader(4, 2, WorkingRate)
	if string(header[:4]) != "RIFF" || le.Uint32(header[4:]) != 52 || le.Uint32(header[24:]) != 44100 || le.Uint32(header[40:]) != 16 {
		t.Fatal(header)
	}
	var src, dst [16]byte
	for i, x := range []float32{-1.03, -.5, .25, 1.25} {
		le.PutUint32(src[i*4:], math.Float32bits(x))
	}
	WriteChannel(dst[:], src[:], 1, 2)
	for i, x := range []int16{-32768, -16384, 8192, 32767} {
		if le.Uint16(dst[i*4:]) != 0 || int16(le.Uint16(dst[i*4+2:])) != x {
			t.Fatal(dst)
		}
	}
	for name, want := range map[string]string{"...MP3": "Recording", "river.2026.MP3": "river.2026", "Song/2: Finale.mp3": "Song-2- Finale"} {
		if got := WorkingName(name, "00aabb991122"); got != want+" 00aabb99 - working.wav" {
			t.Fatal(got)
		}
	}
}
