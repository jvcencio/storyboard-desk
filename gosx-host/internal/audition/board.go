package audition

import (
	"encoding/csv"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
)

// A new project template contains no old identities, local file names,
// project references, assets or approvals. Times cover the entire recording.
type Draft struct {
	Aspect string
	Shots  []DraftShot
}

type DraftShot struct {
	Start        int64
	Duration     float64
	Title, Sound string
}

// Nearby cues share a shot. Divide long stretches evenly in whole
// milliseconds so the last shot does not get a tiny tail or drift.
func DraftBoard(duration, minimum int64, cues []Cue, aspect string, labels bool) (Draft, error) {
	var empty Draft
	if minimum < 1000 || minimum > 5000 || duration < minimum {
		return empty, fmt.Errorf("Choose a minimum shot length that fits inside this recording.")
	}
	if duration > 600*10000 {
		return empty, fmt.Errorf("This recording exceeds the 600-shot limit at ten seconds per shot.")
	}
	if aspect != "9:16" && aspect != "16:9" && aspect != "1:1" {
		return empty, fmt.Errorf("Choose a picture format.")
	}
	if len(cues) == 0 {
		return empty, fmt.Errorf("Add at least one cue to plan a storyboard.")
	}
	boundaries := []int64{0}
	for i, c := range cues {
		if c.At < 0 || c.At >= duration || (i > 0 && c.At <= cues[i-1].At) {
			return empty, fmt.Errorf("Check the order and timing of your cues.")
		}
		if c.At-boundaries[len(boundaries)-1] >= minimum && duration-c.At >= minimum {
			boundaries = append(boundaries, c.At)
		}
	}
	boundaries = append(boundaries, duration)
	out := Draft{Aspect: aspect}
	next := 0
	for i, start := range boundaries[:len(boundaries)-1] {
		span := boundaries[i+1] - start
		parts := (span + 9999) / 10000
		for j := int64(0); j < parts; j++ {
			if len(out.Shots) >= 600 {
				return empty, fmt.Errorf("This makes more than 600 shots. Group more cues together or use a shorter recording.")
			}
			from, to := start+span*j/parts, start+span*(j+1)/parts
			shot := DraftShot{Start: from, Duration: float64(to-from) / 1000, Title: fmt.Sprintf("Shot %03d", 10*(len(out.Shots)+1))}
			var lines []string
			for next < len(cues) && cues[next].At < to {
				c := cues[next]
				if labels {
					if len(lines) == 0 {
						title := []rune(c.Label)
						if len(title) > 72 {
							title = append(title[:71], '…')
						}
						shot.Title = string(title)
					}
					lines = append(lines, Seconds(c.At)+" s · "+c.Label)
				}
				next++
			}
			shot.Sound = strings.Join(lines, "\n")
			if utf8.RuneCountInString(shot.Sound) > 12000 {
				return empty, fmt.Errorf("Shorten the cue labels or turn off labels to fit the shot brief.")
			}
			out.Shots = append(out.Shots, shot)
		}
	}
	return out, nil
}

// Use the finished shot boundaries after grouping and subdivision. Each
// numbered overlay holds until the next shot, including the final tail.
// Both guides are derived from the reviewed draft alone.
func (d Draft) CutGuides() (string, string) {
	var table, overlay strings.Builder
	w := csv.NewWriter(&table)
	w.UseCRLF = true
	w.Write([]string{"Shot", "Start (s)", "End (s)", "Duration (s)", "Format", "Title", "Sound notes"})
	for i, shot := range d.Shots {
		length := Millis(shot.Duration)
		end := shot.Start + length
		n := fmt.Sprintf("Shot %03d", (i+1)*10)
		w.Write([]string{n, Seconds(shot.Start), Seconds(end), Seconds(length), d.Aspect, sheet.Text(shot.Title), sheet.Text(shot.Sound)})
		fmt.Fprintf(&overlay, "%d\r\n%s --> %s\r\n%s\r\n\r\n", i+1, captionClock(shot.Start, ','), captionClock(end, ','), n)
	}
	w.Flush()
	return table.String(), overlay.String()
}

// A plain object lets the browser encode JSON without adding a second
// serializer to the editor's WebAssembly bundle.
func (d Draft) Template() map[string]any {
	shots := make([]any, len(d.Shots))
	for i, s := range d.Shots {
		row := map[string]any{"duration": s.Duration, "title": s.Title}
		if s.Sound != "" {
			row["sound"] = s.Sound
		}
		shots[i] = row
	}
	return map[string]any{"template_kind": "storyboard-project-v1", "title": "Song timing draft", "aspect": d.Aspect, "music_video": true, "shots": shots}
}
