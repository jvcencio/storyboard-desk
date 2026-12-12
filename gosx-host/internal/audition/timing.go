// Package audition maps optional, user-provided song timings to the sequence.
// It has no file, project store, provider or network access.
package audition

import (
	"encoding/csv"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
)

// Milliseconds are relative to the start of the song for cues and the start
// of the storyboard for shots. Shot intervals are half-open, including gaps.
type Cue struct {
	At    int64
	Label string
}
type Shot struct {
	Start, End int64
	Title      string
}

func Millis(s float64) int64  { return int64(math.Round(s * 1000)) }
func Seconds(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }

func Locate(shots []Shot, ms int64) int {
	if ms < 0 {
		return -1
	}
	return sort.Search(len(shots), func(i int) bool { return shots[i].End > ms })
}

func Position(shots []Shot, ms int64) string {
	i := Locate(shots, ms)
	switch {
	case i < 0:
		return "Before picture"
	case i >= len(shots):
		return "After picture"
	default:
		return fmt.Sprintf("%03d · %s +%s s", (i+1)*10, shots[i].Title, Seconds(ms-shots[i].Start))
	}
}

func clock(raw string) (int64, bool) {
	minutes, seconds, hasMinutes := strings.Cut(strings.TrimSpace(raw), ":")
	if !hasMinutes {
		seconds, minutes = minutes, "0"
	}
	digits := func(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
	whole, fraction, dot := strings.Cut(seconds, ".")
	if !digits(minutes) || !digits(whole) || dot && (!digits(fraction) || len(fraction) > 3) {
		return 0, false
	}
	m, err := strconv.ParseUint(minutes, 10, 32)
	s, e := strconv.ParseUint(whole, 10, 32)
	if err != nil || e != nil || hasMinutes && s >= 60 {
		return 0, false
	}
	f, _ := strconv.Atoi((fraction + "000")[:3])
	return int64((m*60+s)*1000) + int64(f), true
}

func Parse(raw string, duration int64) ([]Cue, error) {
	if len(raw) > 128*1024 {
		return nil, fmt.Errorf("Keep timings under 128 KB.")
	}
	var cues []Cue
	for i, line := range strings.Split(strings.TrimPrefix(raw, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(cues) == 500 {
			return nil, fmt.Errorf("Use up to 500 cues per take.")
		}
		var stamp, label string
		if strings.HasPrefix(line, "[") {
			stamp, label, _ = strings.Cut(line[1:], "]")
		} else if j := strings.IndexAny(line, "|\t"); j >= 0 {
			stamp, label = line[:j], line[j+1:]
		}
		label = strings.TrimSpace(label)
		at, ok := clock(stamp)
		switch {
		case !ok || label == "" || strings.HasPrefix(label, "[") && strings.Contains(label, ":"):
			return nil, fmt.Errorf("Line %d needs one time and a label, like 3.250 | Chorus.", i+1)
		case at >= duration:
			return nil, fmt.Errorf("Line %d falls outside this %s s track.", i+1, Seconds(duration))
		case len(cues) > 0 && at <= cues[len(cues)-1].At:
			return nil, fmt.Errorf("Line %d must start after the previous cue.", i+1)
		}
		cues = append(cues, Cue{at, label})
	}
	return cues, nil
}

// Mark inserts the current playhead into a valid sheet without rewriting
// existing labels, blank lines or timestamp formats.
func Mark(raw string, at, duration int64) (string, error) {
	cues, e := Parse(raw, duration)
	if e != nil {
		return raw, e
	}
	if at < 0 || at >= duration {
		return raw, fmt.Errorf("Move inside the song to mark a cue.")
	}
	pos := sort.Search(len(cues), func(i int) bool { return cues[i].At >= at })
	if pos < len(cues) && cues[pos].At == at {
		return raw, fmt.Errorf("A cue already starts here.")
	}
	body := strings.TrimPrefix(raw, "\ufeff")
	offset := len(raw) - len(body)
	start := offset
	line := Seconds(at) + " | Marker"
	for row := range strings.SplitAfterSeq(body, "\n") {
		if strings.TrimSpace(row) != "" {
			if pos == 0 {
				line += "\n"
				break
			}
			pos--
		}
		offset += len(row)
	}
	if offset == len(raw) && offset > start && !strings.HasSuffix(raw, "\n") {
		line = "\n" + line
	}
	result := raw[:offset] + line + raw[offset:]
	if _, err := Parse(result, duration); err != nil {
		return raw, err
	}
	return result, nil
}

var header = []string{"Track", "Picture starts (s)", "Song time (s)", "Cue", "Picture time (s)", "Shot", "Title", "Into shot (s)", "Position", "Track length (s)"}
var fingerprintHeader = append(header, "Track SHA-256")

// Keep literal leading quotes distinguishable from spreadsheet protection.
func quoted(s string) string {
	if strings.HasPrefix(s, "'") {
		return "'" + s
	}
	return sheet.Text(s)
}

func CSV(track string, duration, offset int64, cues []Cue, shots []Shot, fingerprint string) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	matchable := audioHash(fingerprint)
	if matchable {
		w.Write(fingerprintHeader)
	} else {
		w.Write(header)
	}
	for _, c := range cues {
		ms := c.At - offset
		i := Locate(shots, ms)
		var number, title, into string
		status := "In picture"
		if i >= 0 && i < len(shots) {
			number = strconv.Itoa((i + 1) * 10)
			title = sheet.Text(shots[i].Title)
			into = Seconds(ms - shots[i].Start)
		} else {
			status = Position(shots, ms)
		}
		row := []string{quoted(track), Seconds(offset), Seconds(c.At), quoted(c.Label), Seconds(ms), number, title, into, status, Seconds(duration)}
		if matchable {
			row = append(row, fingerprint)
		}
		w.Write(row)
	}
	w.Flush()
	return b.String()
}
