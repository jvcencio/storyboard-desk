package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/http"
	"sync"
	"time"
)

// Two original offline studies for the six-shot sample. Render a take only
// when requested. Nothing is added to any board or written to a media folder.
var labScores = map[string]func() []byte{
	"/lab-audio/first-light.wav": sync.OnceValue(func() []byte { return labScore(false) }),
	"/lab-audio/river-pulse.wav": sync.OnceValue(func() []byte { return labScore(true) }),
}

func (h *workspaceHandler) labAudio(w http.ResponseWriter, r *http.Request) {
	score := labScores[r.URL.Path]
	if h.store == nil || !h.store.lab || h.store.labSample == "" || score == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(score()))
}

func labScore(pulse bool) []byte {
	// At 80 bpm each four-beat bar spans one three-second shot. The second
	// arrangement has a two-beat pickup so the chorus initially misses its cut.
	const rate = 24000
	const beat = .75
	lead := 0
	if pulse {
		lead = 2
	}
	mix := make([]float64, int(float64(24+lead)*beat*rate))
	type voice int
	const (
		keys voice = iota
		bell
		bass
		kick
	)
	play := func(part voice, note int, start, length, gain float64) {
		freq := 440 * math.Exp2(float64(note-69)/12)
		begin := int(start * beat * rate)
		end := min(len(mix), begin+int(length*beat*rate))
		for i := begin; i < end; i++ {
			t := float64(i-begin) / rate
			phase := 2 * math.Pi * freq * t
			release := min(1, float64(end-i)/(.07*rate))
			var wave float64
			switch part {
			case keys:
				wave = (math.Sin(phase) + .32*math.Sin(phase*2.002) + .12*math.Sin(phase*3)) * math.Exp(-1.65*t) * min(1, t/.018)
			case bell:
				wave = (math.Sin(phase) + .41*math.Sin(phase*2.008)*math.Exp(-4*t) + .12*math.Sin(phase*4.03)*math.Exp(-9*t)) * math.Exp(-2.6*t) * min(1, t/.006)
			case bass:
				wave = (math.Sin(phase) + .24*math.Sin(2*phase)) * math.Exp(-1.3*t) * min(1, t/.02)
			case kick:
				wave = math.Sin(2*math.Pi*(51*t+1.7*(1-math.Exp(-48*t)))) * math.Exp(-15*t) * min(1, t/.003)
			}
			mix[i] += gain * wave * release
		}
	}
	chords := [][5]int{
		{43, 55, 59, 62, 69}, {40, 55, 59, 62, 67}, {36, 52, 59, 62, 67},
		{38, 54, 57, 62, 64}, {33, 52, 55, 60, 64}, {31, 50, 55, 59, 62},
	}
	melody := [][4]int{{71, 74, 76, 0}, {74, 71, 69, 0}, {79, 76, 74, 71}, {69, 74, 76, 0}, {72, 71, 67, 69}, {71, 0, 67, 0}}
	if pulse {
		play(bell, 62, 0, 1.9, .23)
		play(bell, 69, 1, 1.8, .17)
		play(bell, 71, 1.5, 1.2, .14)
	}
	for bar, chord := range chords {
		at := float64(lead + 4*bar)
		for i, n := range chord[1:] {
			start := at + float64(i)*.045
			if pulse {
				start = at + float64(i)*.5
			}
			play(keys, n, start, 3.9, .082)
		}
		play(bass, chord[0], at, 3.75, .19)
		if pulse && bar < 5 {
			for _, b := range []float64{0, 1.5, 2.5, 3.5} {
				play(kick, 0, at+b, .48, .14)
			}
			play(bass, chord[0]+12, at+2.5, 1.3, .105)
		}
		for i, n := range melody[bar] {
			if n == 0 {
				continue
			}
			start := at + []float64{0, 1, 1.5, 3}[i]
			if pulse && i == 1 {
				start -= .25
			}
			play(bell, n, start, 2.7, .21)
			if bar == 2 || bar == 3 {
				play(keys, n-12, start, 1.4, .095)
			}
		}
	}
	// Short, offset echoes give each channel its own space. Fade the final chord.
	pcm := make([]byte, 44+len(mix)*4)
	put := binary.LittleEndian.PutUint32
	copy(pcm, "RIFF")
	put(pcm[4:], uint32(len(pcm)-8))
	copy(pcm[8:], "WAVEfmt ")
	put(pcm[16:], 16)
	binary.LittleEndian.PutUint16(pcm[20:], 1)
	binary.LittleEndian.PutUint16(pcm[22:], 2)
	put(pcm[24:], rate)
	put(pcm[28:], rate*4)
	binary.LittleEndian.PutUint16(pcm[32:], 4)
	binary.LittleEndian.PutUint16(pcm[34:], 16)
	copy(pcm[36:], "data")
	put(pcm[40:], uint32(len(pcm)-44))
	for i, v := range mix {
		fade := min(1, float64(len(mix)-i)/(.62*rate))
		for ch, delay := range [2]int{rate * 3 / 16, rate * 9 / 32} {
			sample := v
			if i >= delay {
				sample += .19 * mix[i-delay]
			}
			if i >= 2*delay {
				sample += .095 * mix[i-2*delay]
			}
			binary.LittleEndian.PutUint16(pcm[44+4*i+2*ch:], uint16(int16(28000*math.Tanh(sample)*fade)))
		}
	}
	return pcm
}
