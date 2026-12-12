package main

import (
	"fmt"
	"path"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func recordingSummary(p, track ProjectDocument) string {
	if track == nil {
		return "No master"
	}
	name := path.Base(strings.ReplaceAll(shotText(track, "original_name"), "\\", "/"))
	if name == "." || name == "/" {
		name = "Unnamed recording"
	}
	cues := 0
	for _, c := range list(p, "music_cues") {
		if hash := shotText(track, "sha256"); hash != "" && hash == shotText(c, "track_sha256") {
			cues++
		}
	}
	return fmt.Sprintf("%q · %s · %s", name, sectionSeconds(number(track, "duration_seconds")), countLabel(cues, "cue"))
}

func scheduleSummary(s songSchedule) string {
	if s.duration == 0 {
		return "Timing unavailable"
	}
	text := sectionSeconds(s.duration-s.gap) + " assigned"
	if s.gap > 0 {
		text += " · " + sectionSeconds(s.gap) + " outside sections"
	}
	if s.overlap > 0 {
		text += " · " + sectionSeconds(s.overlap) + " in overlaps"
	}
	if s.invalid != 0 {
		text += " · " + countLabel(s.invalid, "invalid section")
	}
	return text
}

func (c *boardComparison) compareSong(a, b ProjectDocument) {
	old, next := object(a, "soundtrack"), object(b, "soundtrack")
	if old == nil && next == nil {
		return
	}
	oldHash, hash := shotText(old, "sha256"), shotText(next, "sha256")
	if oldHash != hash || (old == nil) != (next == nil) {
		details := []string{recordingSummary(a, old) + " → " + recordingSummary(b, next)}
		if oldHash != "" && hash != "" {
			details = append(details, "recording changed")
			for _, track := range list(b, "soundtrack_history") {
				if shotText(track, "sha256") == oldHash {
					details = append(details, "previous master in soundtrack history")
					break
				}
			}
		}
		c.project = append(c.project, boardChange{label: "Master recording", details: details})
		// Two different recordings have independent clocks and cue sets.
		// A new master can make an old cue inactive without deleting it.
		return
	}
	if hash == "" {
		return
	}
	if shotText(old, "path") != shotText(next, "path") || shotText(old, "original_name") != shotText(next, "original_name") {
		c.project = append(c.project, boardChange{label: "Master recording", details: []string{recordingSummary(a, old) + " → " + recordingSummary(b, next), "same audio checksum"}})
	}
	if left, right := scheduleSummary(measureSongSchedule(a)), scheduleSummary(measureSongSchedule(b)); left != right {
		c.project = append(c.project, boardChange{label: "Song coverage", details: []string{left + " → " + right}})
	}
	// The report can travel outside the lab. Describe lyric and note edits
	// by time and shot position, without embedding the cue text.
	before, after := cuePositions(a, hash, c.before.rows), cuePositions(b, hash, c.after.rows)
	prior := map[string]cuePosition{}
	for _, v := range before {
		prior[v.id] = v
	}
	for _, v := range after {
		prev, ok := prior[v.id]
		if !ok {
			c.cues = append(c.cues, boardChange{label: "Added cue · " + v.time, details: []string{v.position}, cue: v.id})
			continue
		}
		delete(prior, v.id)
		var details []string
		if prev.time != v.time {
			details = append(details, "was "+prev.time)
		}
		if prev.label != v.label {
			details = append(details, "label changed")
		}
		switch {
		case prev.position != v.position:
			details = append(details, prev.position+" → "+v.position)
		case prev.shot != v.shot:
			details = append(details, "different shot at "+v.position)
		case len(details) > 0:
			details = append(details, v.position)
		}
		if len(details) > 0 {
			c.cues = append(c.cues, boardChange{label: "Cue · " + v.time, details: details, cue: v.id})
		}
	}
	for _, v := range before {
		if _, ok := prior[v.id]; ok {
			c.cues = append(c.cues, boardChange{label: "Removed cue · " + v.time, details: []string{v.position}})
		}
	}
}

type cuePosition struct {
	id, label, time, shot, position string
}

// Match only unique saved cue identities from the active recording. Legacy
// rows without stable IDs still appear in the general changed-fields list.
func cuePositions(p ProjectDocument, hash string, rows []shotProgress) []cuePosition {
	cues := list(p, "music_cues")
	if len(cues) == 0 {
		return nil
	}
	seen := map[string]int{}
	for _, cue := range cues {
		if shotText(cue, "track_sha256") == hash {
			seen[shotText(cue, "id")]++
		}
	}
	shots := make([]audition.Shot, len(rows))
	for i, r := range rows {
		shots[i] = audition.Shot{Start: audition.Millis(r.start), End: audition.Millis(r.start + number(r.shot, "duration"))}
	}
	var result []cuePosition
	for _, cue := range cues {
		id := shotText(cue, "id")
		if id == "" || seen[id] != 1 || shotText(cue, "track_sha256") != hash {
			continue
		}
		at := audition.Millis(number(cue, "seconds"))
		v := cuePosition{id: id, label: shotText(cue, "label"), time: cueTimeText(cue), position: "After picture"}
		if i := audition.Locate(shots, at); i < 0 {
			v.position = "Before picture"
		} else if i < len(rows) {
			v.shot = shotText(rows[i].shot, "id")
			v.position = fmt.Sprintf("Shot %03d +%s s", rows[i].number, audition.Seconds(at-shots[i].Start))
		}
		result = append(result, v)
	}
	return result
}
