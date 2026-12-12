package audition

import (
	"fmt"
	"strings"
	"unicode"
)

type CaptionDraft struct {
	SRT, VTT              string
	Count, Skipped, Brief int
}

func captionClock(ms int64, separator byte) string {
	return fmt.Sprintf("%02d:%02d:%02d%c%03d", ms/3600000, ms/60000%60, ms/1000%60, separator, ms%1000)
}

// Draft only from the visible cue starts. A cue outside the selected
// interval is omitted, never pulled forward to a different onset.
func DraftCaptions(cues []Cue, duration, start, length, hold int64) (CaptionDraft, error) {
	var out CaptionDraft
	if duration <= 0 || duration >= 100*3600000 || start < 0 || start >= duration || length <= 0 || hold < 1000 || hold > 8000 {
		return out, fmt.Errorf("Check the recording, picture start and caption length.")
	}
	end := start + min(length, duration-start)
	var srt, vtt strings.Builder
	vtt.WriteString("WEBVTT\n\n")
	for i, c := range cues {
		if c.At < 0 || c.At >= duration || i > 0 && c.At <= cues[i-1].At {
			return CaptionDraft{}, fmt.Errorf("Check the start time of cue %d.", i+1)
		}
		if c.At < start || c.At >= end {
			out.Skipped++
			continue
		}
		label := strings.TrimSpace(c.Label)
		if label == "" || strings.ContainsAny(label, "<>") || strings.IndexFunc(label, unicode.IsControl) >= 0 || strings.Contains(label, "{\\") {
			return CaptionDraft{}, fmt.Errorf("Use plain text without markup or control characters in cue %d.", i+1)
		}
		stop := min(end, c.At+hold)
		if i+1 < len(cues) {
			stop = min(stop, cues[i+1].At)
		}
		if stop-c.At < 500 {
			out.Brief++
		}
		out.Count++
		a, b := c.At-start, stop-start
		fmt.Fprintf(&srt, "%d\r\n%s --> %s\r\n%s\r\n\r\n", out.Count, captionClock(a, ','), captionClock(b, ','), label)
		fmt.Fprintf(&vtt, "%s --> %s\n%s\n\n", captionClock(a, '.'), captionClock(b, '.'), strings.ReplaceAll(label, "&", "&amp;"))
	}
	if out.Count == 0 {
		return out, fmt.Errorf("No cue starts fall in this interval. Choose the whole recording or check the picture start.")
	}
	out.SRT, out.VTT = srt.String(), vtt.String()
	return out, nil
}
