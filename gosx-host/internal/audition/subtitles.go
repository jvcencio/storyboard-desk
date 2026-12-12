package audition

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func normalizedLines(raw string) []string {
	return strings.Split(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"), "\n")
}

// Convert imported files once. The editable sheet always has one time and
// label per line, so marking, retiming and undo never edit metadata.
func readLRC(raw string) (string, string, error) {
	var cues []Cue
	expanded := false
	for i, row := range normalizedLines(raw) {
		line := strings.TrimSpace(row)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "[") {
			return "", "", fmt.Errorf("Expected a bracketed LRC time on line %d.", i+1)
		}
		var times []int64
		for strings.HasPrefix(line, "[") {
			tag, rest, ok := strings.Cut(line[1:], "]")
			if !ok {
				return "", "", fmt.Errorf("Incomplete LRC timestamp on line %d.", i+1)
			}
			time, timed := clock(tag)
			if !timed {
				// Preserve bracketed labels such as [Chorus].
				if len(times) > 0 {
					break
				}
				key, value, has := strings.Cut(tag, ":")
				known := false
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "ar", "al", "ti", "au", "by", "re", "ve", "length", "la":
					known = true
				case "offset":
					offset, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
					if err != nil || offset != 0 {
						return "", "", fmt.Errorf("Line %d has an LRC offset. Apply the offset to the timestamps before importing.", i+1)
					}
					known = true
				}
				if !known || !has || strings.TrimSpace(rest) != "" {
					return "", "", fmt.Errorf("Check the LRC tag or time on line %d.", i+1)
				}
				expanded = true
				line = ""
				break
			}
			if len(times)+len(cues) >= 500 {
				return "", "", fmt.Errorf("Use up to 500 cues per take.")
			}
			times = append(times, time)
			line = strings.TrimSpace(rest)
		}
		if len(times) == 0 {
			continue
		}
		if len(times) > 1 {
			expanded = true
		}
		if line == "" {
			return "", "", fmt.Errorf("Line %d needs a label after the timestamp.", i+1)
		}
		for _, at := range times {
			cues = append(cues, Cue{at, line})
		}
	}
	if !expanded {
		return raw, "", nil
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].At < cues[j].At })
	text, err := cueLines(cues)
	return text, "LRC header tags omitted. Repeated timestamps become separate cues in time order.", err
}

func cueLines(cues []Cue) (string, error) {
	var out strings.Builder
	for i, c := range cues {
		if i > 0 {
			out.WriteByte('\n')
		}
		if out.Len()+len(c.Label) > 128*1024 {
			return "", fmt.Errorf("Keep timings under 128 KB after expanding repeated lines.")
		}
		out.WriteString(Seconds(c.At) + " | " + c.Label)
	}
	return out.String(), nil
}

func subtitleTime(s string, vtt bool) (int64, bool) {
	delimiter := ","
	if vtt {
		delimiter = "."
	}
	base, fraction, ok := strings.Cut(s, delimiter)
	if !ok || len(fraction) != 3 || strings.Trim(fraction, "0123456789") != "" {
		return 0, false
	}
	fields := strings.Split(base, ":")
	if len(fields) == 2 && vtt {
		fields = append([]string{"00"}, fields...)
	}
	if len(fields) != 3 {
		return 0, false
	}
	for _, part := range fields {
		if len(part) != 2 || strings.Trim(part, "0123456789") != "" {
			return 0, false
		}
	}
	hours, _ := strconv.ParseInt(fields[0], 10, 32)
	if fields[1] >= "60" {
		return 0, false
	}
	ms, valid := clock(fields[1] + ":" + fields[2] + "." + fraction)
	return hours*3600000 + ms, valid
}

// Import plain subtitle starts on the original recording's clock. Reject
// unrecognized blocks instead of silently reinterpreting text as timings.
func readSubtitles(raw string, vtt bool, duration int64) (string, error) {
	lines := normalizedLines(raw)
	i := 0
	if vtt {
		if strings.TrimSpace(lines[0]) != "WEBVTT" || len(lines) < 2 || strings.TrimSpace(lines[1]) != "" {
			return "", fmt.Errorf("Use a plain WEBVTT header followed by a blank line.")
		}
		i = 2
	}
	var cues []Cue
	for i < len(lines) {
		if strings.TrimSpace(lines[i]) == "" {
			i++
			continue
		}
		if len(cues) == 500 {
			return "", fmt.Errorf("Use up to 500 cues per take.")
		}
		startLine := i + 1
		line := strings.TrimSpace(lines[i])
		if strings.Trim(line, "0123456789") == "" {
			i++
		}
		if i >= len(lines) {
			return "", fmt.Errorf("Missing subtitle time after line %d.", startLine)
		}
		begin, finish, has := strings.Cut(lines[i], "-->")
		at, ok := subtitleTime(strings.TrimSpace(begin), vtt)
		end, okEnd := subtitleTime(strings.TrimSpace(finish), vtt)
		if !has || !ok || !okEnd || end <= at || at >= duration || end > duration {
			return "", fmt.Errorf("Check the plain subtitle range on line %d against the song duration.", i+1)
		}
		i++
		var rows []string
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			row := strings.TrimSpace(lines[i])
			if strings.Contains(row, "-->") || strings.ContainsAny(row, "<>") {
				return "", fmt.Errorf("Use plain subtitle text and blank lines between cues. Check line %d.", i+1)
			}
			if vtt {
				row = strings.ReplaceAll(row, "&amp;", "&")
			}
			rows = append(rows, row)
			i++
		}
		if len(rows) == 0 {
			return "", fmt.Errorf("Missing subtitle text in the block on line %d.", startLine)
		}
		cues = append(cues, Cue{at, strings.Join(rows, " ")})
	}
	return cueLines(cues)
}
