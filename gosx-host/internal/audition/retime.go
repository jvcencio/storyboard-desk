package audition

import (
	"fmt"
	"strings"
	"unicode"
)

// A shift keeps cue order and distances inside the selected block. The
// bounds are half open to match the song and shot clocks.
type Shift struct {
	First, End int
	Delta      int64
}

func PlanShift(cues []Cue, from, to, duration int64, scope string) (Shift, error) {
	var empty Shift
	if to < 0 || to >= duration {
		return empty, fmt.Errorf("Move inside the song first.")
	}
	for i, c := range cues {
		if c.At != from {
			continue
		}
		plan := Shift{i, i + 1, to - from}
		switch scope {
		case "one":
		case "rest":
			plan.End = len(cues)
		case "all":
			plan.First, plan.End = 0, len(cues)
		default:
			return empty, fmt.Errorf("Choose which cues to move.")
		}
		first, last := cues[plan.First].At, cues[plan.End-1].At
		if plan.Delta < -first {
			return empty, fmt.Errorf("The first cue would fall before the recording. Move the playhead later.")
		}
		if plan.Delta >= duration-last {
			return empty, fmt.Errorf("The last cue would fall outside the recording. Move the playhead earlier.")
		}
		if plan.First > 0 && first+plan.Delta <= cues[plan.First-1].At || plan.End < len(cues) && last+plan.Delta >= cues[plan.End].At {
			return empty, fmt.Errorf("Keep this cue between its neighbors.")
		}
		return plan, nil
	}
	return empty, fmt.Errorf("Choose a cue from the list again.")
}

func Retime(raw string, from, to, duration int64) (string, error) {
	return ShiftCues(raw, from, to, duration, "one")
}

// Edit timestamps only. Keep LRC brackets, tab separators, leading
// whitespace, original labels and all other lines byte-for-byte.
func ShiftCues(raw string, from, to, duration int64, scope string) (string, error) {
	cues, e := Parse(raw, duration)
	if e != nil {
		return raw, e
	}
	plan, e := PlanShift(cues, from, to, duration, scope)
	if e != nil || plan.Delta == 0 {
		return raw, e
	}
	body := strings.TrimPrefix(raw, "\ufeff")
	var out strings.Builder
	out.WriteString(raw[:len(raw)-len(body)])
	index := 0
	for part := range strings.SplitAfterSeq(body, "\n") {
		line := strings.TrimLeftFunc(part, unicode.IsSpace)
		if len(line) == 0 {
			out.WriteString(part)
			continue
		}
		i := index
		index++
		if i < plan.First || i >= plan.End {
			out.WriteString(part)
			continue
		}
		at := cues[i].At + plan.Delta
		replacement := Seconds(at)
		var stop int
		if strings.HasPrefix(line, "[") {
			stop = strings.IndexByte(line, ']')
			replacement = fmt.Sprintf("[%02d:%02d.%03d", at/60000, at/1000%60, at%1000)
		} else {
			stop = strings.IndexAny(line, "|\t")
			if stop >= 0 {
				stop = len(strings.TrimRightFunc(line[:stop], unicode.IsSpace))
			}
		}
		if stop < 1 {
			return raw, fmt.Errorf("Check the selected times.")
		}
		out.WriteString(part[:len(part)-len(line)])
		out.WriteString(replacement)
		out.WriteString(line[stop:])
	}
	updated := out.String()
	if _, e = Parse(updated, duration); e != nil {
		return raw, e
	}
	return updated, nil
}
