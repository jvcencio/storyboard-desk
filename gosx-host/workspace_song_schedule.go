package main

import (
	"cmp"
	"slices"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"m31labs.dev/gosx"
)

type songInterval struct{ start, end float64 }
type songSchedule struct {
	duration, gap, overlap  float64
	gaps, overlaps          []songInterval
	valid, invalid, earlier int
}
type songBounds struct {
	Track string  `json:"track_sha256"`
	Start float64 `json:"start_seconds"`
	End   float64 `json:"end_seconds"`
}

func (b songBounds) validFor(duration float64) bool {
	return b.Start >= 0 && roundSeconds(b.End) > roundSeconds(b.Start) && roundSeconds(b.End) <= duration
}

// Sweep section boundaries on the same millisecond clock as the episode map.
// Combining all changes at each instant keeps adjacent sections contiguous,
// and a second or third layer of overlap never inflates the assigned time.
func measureSongSchedule(p ProjectDocument) songSchedule {
	track := object(p, "soundtrack")
	hash := shotText(track, "sha256")
	result := songSchedule{duration: roundSeconds(number(track, "duration_seconds"))}
	if hash == "" || result.duration <= 0 {
		return songSchedule{}
	}
	var sections []songBounds
	if raw := p["music_sections"]; len(raw) > 0 && jsonv2.Unmarshal(raw, &sections) != nil {
		sections = nil
		for _, s := range list(p, "music_sections") {
			sections = append(sections, songBounds{shotText(s, "track_sha256"), number(s, "start_seconds"), number(s, "end_seconds")})
		}
	}
	type boundary struct {
		at     float64
		change int
	}
	events := []boundary{{result.duration, 0}}
	for _, b := range sections {
		if b.Track != hash {
			result.earlier++
			continue
		}
		if !b.validFor(result.duration) {
			result.invalid++
			continue
		}
		result.valid++
		events = append(events, boundary{roundSeconds(b.Start), 1}, boundary{roundSeconds(b.End), -1})
	}
	slices.SortFunc(events, func(a, b boundary) int { return cmp.Compare(a.at, b.at) })
	cursor, layers := 0.0, 0
	record := func(intervals *[]songInterval, end float64) {
		if n := len(*intervals); n > 0 && (*intervals)[n-1].end == cursor {
			(*intervals)[n-1].end = end
		} else {
			*intervals = append(*intervals, songInterval{cursor, end})
		}
	}
	for _, event := range events {
		if event.at > cursor {
			switch {
			case layers == 0:
				record(&result.gaps, event.at)
				result.gap += event.at - cursor
			case layers > 1:
				record(&result.overlaps, event.at)
				result.overlap += event.at - cursor
			}
		}
		layers += event.change
		cursor = event.at
	}
	result.gap, result.overlap = roundSeconds(result.gap), roundSeconds(result.overlap)
	return result
}

func (s songSchedule) issues() string {
	if s.duration == 0 {
		return "Check song details"
	}
	var lines []string
	if s.valid == 0 {
		lines = append(lines, "No sections for current song")
	} else if s.gap > 0 {
		lines = append(lines, sectionSeconds(s.gap)+" outside sections")
	}
	if s.overlap > 0 {
		lines = append(lines, sectionSeconds(s.overlap)+" in overlapping sections")
	}
	if s.invalid > 0 {
		lines = append(lines, countLabel(s.invalid, "invalid section"))
	}
	return strings.Join(lines, " · ")
}

func (s songSchedule) summary(w workspacePage) gosx.Node {
	if s.duration == 0 {
		return cls("p", "needs-work", txt("Check the current song’s duration and fingerprint."))
	}
	items := []any{el("strong", txt(sectionSeconds(s.duration-s.gap)+" of "+sectionSeconds(s.duration)+" assigned to sections"))}
	if text := s.issues(); text != "" {
		items = append(items, cls("p", "needs-work", txt(text)))
	}
	for group, set := range []struct {
		label  string
		ranges []songInterval
	}{{"Outside sections", s.gaps}, {"Overlap", s.overlaps}} {
		for i, span := range set.ranges {
			parts := []any{el("span", txt(set.label)), el("strong", txt(timingNumber(span.start)+"–"+sectionSeconds(span.end))), el("span", txt(sectionSeconds(span.end-span.start)))}
			if group == 0 && w.labMode() && !w.inspection() && s.invalid == 0 {
				parts = append(parts, link("Plan sections", w.href("sections", "")+"&gap="+gapKey(w.project, i)+"#gap-plan", "ready-link"))
			}
			items = append(items, cls("div", "song-interval", parts...))
		}
	}
	if s.earlier > 0 {
		items = append(items, cls("p", "fine", txt("Excluded from this total · "+countLabel(s.earlier, "section")+" on earlier recordings.")))
	}
	return cls("div", "song-schedule", items...)
}
