package audition

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Count interior cuts against a constant 4/4 pulse beginning with picture.
// Integer arithmetic keeps the 50 ms tolerance inclusive, even at fractional
// beat periods. Never infer tempo from a recording.
type Fit struct {
	BPM, Cuts, Beats, Bars int
	distance               int64
}

func Tempo(shots []Shot, bpm int) (Fit, bool) {
	if len(shots) == 0 || bpm < 40 || bpm > 200 {
		return Fit{}, false
	}
	f := Fit{BPM: bpm, Cuts: len(shots) - 1}
	for _, shot := range shots[1:] {
		// Phase within four beats. Restart after each four minutes, which
		// is a whole number of bars at every integer BPM.
		phase := (shot.Start % 240000) * int64(bpm) % 240000
		beat := (phase + 30000) / 60000
		err := phase - beat*60000
		if err < 0 {
			err = -err
		}
		f.distance += err
		if err <= 50*int64(bpm) {
			f.Beats++
			if beat%4 == 0 {
				f.Bars++
			}
		}
	}
	return f, true
}

// Favor more cuts on beats, then more of those on bar lines. Break ties by
// total distance to the nearest beat, then proximity to a moderate pace.
func Tempos(shots []Shot) []Fit {
	if len(shots) < 2 {
		return nil
	}
	all := make([]Fit, 0, 101)
	for bpm := 60; bpm <= 160; bpm++ {
		f, _ := Tempo(shots, bpm)
		all = append(all, f)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Beats != b.Beats {
			return a.Beats > b.Beats
		}
		if a.Bars != b.Bars {
			return a.Bars > b.Bars
		}
		if a.distance*int64(b.BPM) != b.distance*int64(a.BPM) {
			return a.distance*int64(b.BPM) < b.distance*int64(a.BPM)
		}
		return math.Abs(float64(a.BPM-100)) < math.Abs(float64(b.BPM-100))
	})
	var choices []Fit
	for _, f := range all {
		distinct := true
		for _, c := range choices {
			if math.Abs(float64(c.BPM-f.BPM)) < 10 {
				distinct = false
			}
		}
		if distinct {
			choices = append(choices, f)
		}
		if len(choices) == 3 {
			break
		}
	}
	return choices
}

// The brief receives no project text or file identifiers. Only style text
// entered directly in the brief can leave the timing-only default.
func (f Fit) Brief(end, accent int64, style string) string {
	brief := fmt.Sprintf("Original instrumental underscore in 4/4 at %d BPM. Start on the first downbeat with no count-in.", f.BPM)
	if style = strings.TrimSpace(style); style != "" {
		brief += " " + style
		if !strings.ContainsAny(style[len(style)-1:], ".!?") {
			brief += "."
		}
	}
	if accent > 0 && accent < end {
		brief += " Aim for a clear musical change around " + Seconds(accent) + " seconds."
	}
	return brief + " Resolve cleanly around " + Seconds(end) + " seconds, with no long fade."
}

// ClickTrack makes a small mono PCM guide in memory. Derive each onset from
// its absolute beat number so rounding never accumulates across long boards.
func ClickTrack(duration int64, bpm int) ([]byte, string, error) {
	if duration < 1 || duration > 600000 {
		return nil, "", fmt.Errorf("Use a board up to 10 minutes long to hear the click track.")
	}
	if bpm < 40 || bpm > 200 {
		return nil, "", fmt.Errorf("Enter a whole tempo from 40 to 200 BPM.")
	}
	const rate = 16000
	samples := duration * rate / 1000
	wav := make([]byte, 44+2*samples)
	le := binary.LittleEndian
	copy(wav, "RIFF")
	le.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1)
	le.PutUint16(wav[22:], 1)
	le.PutUint32(wav[24:], rate)
	le.PutUint32(wav[28:], 2*rate)
	le.PutUint16(wav[32:], 2)
	le.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], uint32(samples*2))
	var cues strings.Builder
	for beat := int64(0); ; beat++ {
		start := (beat*60*rate + int64(bpm)/2) / int64(bpm)
		if start >= samples {
			break
		}
		freq, gain := 660., 6800.
		if beat%4 == 0 {
			freq, gain = 990, 10500
			at := (beat*60000 + int64(bpm)/2) / int64(bpm)
			if at < duration {
				fmt.Fprintf(&cues, "%s | Bar %d\n", Seconds(at), beat/4+1)
			}
		}
		for i := int64(0); i < min(rate/16, samples-start); i++ {
			t := float64(i) / rate
			env := min(1., t*1000) * math.Exp(-95*t) * min(1., float64(samples-start-i-1)/32)
			s := int16(gain * env * math.Sin(2*math.Pi*freq*t))
			le.PutUint16(wav[44+2*(start+i):], uint16(s))
		}
	}
	return wav, strings.TrimSpace(cues.String()), nil
}
