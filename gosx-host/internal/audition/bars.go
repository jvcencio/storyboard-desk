package audition

import "fmt"

// Use an observed downbeat, not the picture offset. Convert each bar from
// its absolute index, so rounding to milliseconds never compounds.
type BarGrid struct {
	First        int64
	BPM100       int
	Beats, Every int
}

func (g BarGrid) Markers(duration int64) ([]Cue, error) {
	if g.First < 0 || g.First >= duration || duration > 6000000 {
		return nil, fmt.Errorf("Choose a first downbeat inside a recording up to 100 minutes.")
	}
	if g.BPM100 < 4000 || g.BPM100 > 20000 {
		return nil, fmt.Errorf("Enter a tempo from 40 to 200 BPM.")
	}
	if (g.Beats != 3 && g.Beats != 4) || (g.Every != 1 && g.Every != 2 && g.Every != 4) {
		return nil, fmt.Errorf("Choose a meter and bar spacing.")
	}
	bpm := int64(g.BPM100)
	var out []Cue
	for bar := 0; ; bar += g.Every {
		ms := g.First + (int64(bar*g.Beats)*6000000+bpm/2)/bpm
		if ms >= duration {
			break
		}
		if len(out) == 500 {
			return nil, fmt.Errorf("This would exceed 500 cues. Choose wider bar spacing or a shorter recording.")
		}
		out = append(out, Cue{ms, fmt.Sprintf("Bar %d", bar+1)})
	}
	return out, nil
}

// Measure four complete bars from the first downbeat to the fifth.
func FourBarTempo(start, end int64, beats int) (int, bool) {
	if start < 0 || end <= start || end-start > 24000 || (beats != 3 && beats != 4) {
		return 0, false
	}
	span := end - start
	bpm := int((int64(4*beats)*6000000 + span/2) / span)
	return bpm, bpm >= 4000 && bpm <= 20000
}
