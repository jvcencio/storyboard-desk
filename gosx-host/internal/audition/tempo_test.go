package audition

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestGuideTempos(t *testing.T) {
	var shots []Shot
	for i := int64(0); i < 6; i++ {
		shots = append(shots, Shot{i * 3000, (i + 1) * 3000, "Do not share"})
	}
	list := Tempos(shots)
	if len(list) != 3 || list[0].BPM != 80 || list[0].Beats != 5 || list[0].Bars != 5 || list[0].Cuts != 5 {
		t.Fatal(list)
	}
	if f, ok := Tempo([]Shot{{}, {Start: 450}, {Start: 1051}, {Start: 1950}, {Start: 240000 + 2049}}, 120); !ok || f.Beats != 3 || f.Bars != 2 {
		t.Fatal(f)
	}
	if _, ok := Tempo(shots, 0); ok || Tempos(shots[:1]) != nil {
		t.Fatal("invalid tempo or one-shot suggestion")
	}
	brief := list[0].Brief(18000, 6000, "  warm strings  ")
	if strings.Contains(brief, "Do not share") || !strings.Contains(brief, "warm strings.") || !strings.Contains(brief, "6.000") || !strings.Contains(brief, "18.000") {
		t.Fatal(brief)
	}
	for bpm := 40; bpm <= 200; bpm++ {
		var irregular []Shot
		want, bar := 0, 0
		for i := int64(0); i < 301; i++ {
			at := i*1273 + i*i
			irregular = append(irregular, Shot{Start: at})
			if i == 0 {
				continue
			}
			beat := math.Round(float64(at) * float64(bpm) / 60000)
			if math.Abs(beat*60000/float64(bpm)-float64(at)) <= 50.00000001 {
				want++
				if int(beat)%4 == 0 {
					bar++
				}
			}
		}
		if f, _ := Tempo(irregular, bpm); f.Beats != want || f.Bars != bar {
			t.Fatal(f, want, bar)
		}
	}
}

func TestClickTrack(t *testing.T) {
	for _, tc := range []struct {
		ms   int64
		bpm  int
		bars int
	}{{18000, 80, 6}, {61234, 137, 35}, {600000, 200, 500}, {1, 40, 1}} {
		wav, raw, e := ClickTrack(tc.ms, tc.bpm)
		if e != nil || int64(len(wav)) != 44+tc.ms*32 || int(binary.LittleEndian.Uint32(wav[40:])) != len(wav)-44 || string(wav[8:12]) != "WAVE" {
			t.Fatalf("bad WAV %v %d", e, len(wav))
		}
		cues, e := Parse(raw, tc.ms)
		if e != nil || len(cues) != tc.bars {
			t.Fatal(tc, e, len(cues))
		}
		for i, c := range cues {
			want := int64(math.Round(float64(i) * 240000 / float64(tc.bpm)))
			if c.At != want {
				t.Fatal(i, c, want)
			}
			if tc.ms-c.At > 2 {
				offset := 44 + int(math.Round(float64(i)*240000*16/float64(tc.bpm)))*2
				if binary.LittleEndian.Uint16(wav[offset:]) != 0 || binary.LittleEndian.Uint16(wav[offset+2:]) == 0 {
					t.Fatal("missed onset", i)
				}
			}
		}
	}
	for _, pair := range [][2]int{{-1, 120}, {600001, 120}, {18000, 201}, {1, 0}} {
		if _, _, err := ClickTrack(int64(pair[0]), pair[1]); err == nil {
			t.Fatal(pair)
		}
	}
}
