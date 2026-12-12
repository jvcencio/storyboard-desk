package audition

import (
	"fmt"
	"strings"
	"unicode"
)

// Retime edits only the timestamp. Keep LRC brackets, tab separators,
// leading whitespace, original labels and all other lines byte-for-byte.
func Retime(raw string, from, to, duration int64) (string, error) {
	cues, e := Parse(raw, duration)
	if e != nil {
		return raw, e
	}
	if to < 0 || to >= duration {
		return raw, fmt.Errorf("Move inside the song first.")
	}
	body := strings.TrimPrefix(raw, "\ufeff")
	pos := len(raw) - len(body)
	index := 0
	for part := range strings.SplitAfterSeq(body, "\n") {
		line := strings.TrimLeftFunc(part, unicode.IsSpace)
		if len(line) > 0 {
			if index >= len(cues) {
				break
			}
			if cues[index].At == from {
				if index > 0 && to <= cues[index-1].At || index+1 < len(cues) && to >= cues[index+1].At {
					return raw, fmt.Errorf("Keep this cue between its neighbors.")
				}
				offset := pos + len(part) - len(line)
				replacement := Seconds(to)
				var stop int
				if strings.HasPrefix(line, "[") {
					stop = strings.IndexByte(line, ']')
					replacement = fmt.Sprintf("[%02d:%02d.%03d", to/60000, to/1000%60, to%1000)
				} else {
					stop = strings.IndexAny(line, "|\t")
					if stop >= 0 {
						stop = len(strings.TrimRightFunc(line[:stop], unicode.IsSpace))
					}
				}
				if stop < 1 {
					break
				}
				updated := raw[:offset] + replacement + raw[offset+stop:]
				if _, e = Parse(updated, duration); e != nil {
					return raw, e
				}
				return updated, nil
			}
			index++
		}
		pos += len(part)
	}
	return raw, fmt.Errorf("Choose a cue from the list again.")
}
