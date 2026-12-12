package main

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
)

// Saved project comparisons operate only on the two supplied snapshots.
// Both the ZIP report and the lab use the same timing and approval rules.
type boardChange struct {
	label              string
	details            []string
	shot, section, cue string
}

type boardMeasure struct {
	runtime         float64
	ready, approved int
	rows            []shotProgress
	locks           map[string]string
}

func measureBoard(p projectSnapshot) boardMeasure {
	batch := newDirectionBatch(p.document, p.shots)
	w := workspacePage{project: p.document, shots: p.shots}
	m := boardMeasure{rows: w.progressRows(batch), locks: make(map[string]string)}
	for _, r := range m.rows {
		m.runtime += number(r.shot, "duration")
		if r.selected && !r.short && !r.unmeasured {
			m.ready++
		}
		if r.approved {
			m.approved++
		}
		if take := batch.playback[shotText(r.shot, "id")].take; take != nil {
			m.locks[shotText(r.shot, "scene")] = shotText(take, "id")
		}
	}
	m.runtime = roundSeconds(m.runtime)
	return m
}

type boardComparison struct {
	before, after                  boardMeasure
	project, shots, sections, cues []boardChange
}

func compareStoredBoards(old, next projectSnapshot) boardComparison {
	a, b := old.document, next.document
	c := boardComparison{before: measureBoard(old), after: measureBoard(next)}
	if fields := changedFields(a, b, "shots", "title"); len(fields) > 0 {
		c.project = append(c.project, boardChange{label: "Project", details: fields})
	}
	c.compareLocks()
	c.compareSong(a, b)
	index := make(map[string]int, len(old.shots))
	for i, s := range old.shots {
		index[shotText(s, "id")] = i
	}
	for i, r := range c.after.rows {
		s := r.shot
		id := shotText(s, "id")
		name := fmt.Sprintf("%03d · %q", (i+1)*10, shotText(s, "title"))
		j, exists := index[id]
		if !exists {
			c.shots = append(c.shots, boardChange{label: "Added shot " + name, details: []string{sectionSeconds(number(s, "duration"))}, shot: id})
			continue
		}
		delete(index, id)
		prior := c.before.rows[j]
		prev := prior.shot
		var details []string
		if i != j {
			details = append(details, fmt.Sprintf("was %03d", (j+1)*10))
		}
		if shotText(prev, "title") != shotText(s, "title") {
			details = append(details, "renamed from "+strconv.Quote(shotText(prev, "title")))
		}
		if number(prev, "duration") != number(s, "duration") {
			details = append(details, timingNumber(number(prev, "duration"))+" → "+sectionSeconds(number(s, "duration")))
		}
		for _, kind := range []string{"sketch", "keyframe", "clip"} {
			key := "selected_" + kind
			if shotText(prev, key) != shotText(s, key) {
				details = append(details, kind+" "+selectionLabel(prev, kind)+" → "+selectionLabel(s, kind))
			}
		}
		if prior.approved != r.approved {
			text := "starter approval lost"
			if r.approved {
				text = "starter approved"
			}
			details = append(details, text)
		}
		if prior.stale != r.stale {
			text := "direction review outdated"
			if !r.stale {
				text = "direction review current"
				if object(s, "direction_review") == nil {
					text = "direction review removed"
				}
			}
			details = append(details, text)
		}
		if prior.clip != r.clip {
			details = append(details, prior.clip+" → "+r.clip)
		}
		if !bytes.Equal(prev["assets"], s["assets"]) {
			details = append(details, compareTakes(prev, s)...)
		}
		details = append(details, changedFields(prev, s, "selected_sketch", "selected_keyframe", "selected_clip", "duration", "title", "assets")...)
		if len(details) > 0 {
			c.shots = append(c.shots, boardChange{label: name, details: details, shot: id})
		}
	}
	for _, row := range old.shots {
		if i, ok := index[shotText(row, "id")]; ok {
			c.shots = append(c.shots, boardChange{label: fmt.Sprintf("Removed shot %03d · %q", (i+1)*10, shotText(row, "title")), details: []string{sectionSeconds(number(row, "duration"))}})
		}
	}
	c.sections = compareSections(old, next)
	return c
}

func (c *boardComparison) compareLocks() {
	var scenes []string
	a, b := c.before.locks, c.after.locks
	for s, id := range a {
		if b[s] != id {
			scenes = append(scenes, s)
		}
	}
	for s := range b {
		if _, ok := a[s]; !ok {
			scenes = append(scenes, s)
		}
	}
	sort.Strings(scenes)
	for _, s := range scenes {
		change := "locked performance changed"
		if a[s] == "" {
			change = "audio locked"
		} else if b[s] == "" {
			change = "audio lock lost"
		}
		c.project = append(c.project, boardChange{label: "Scene " + strconv.Quote(s), details: []string{change}})
	}
}

func compareTakes(a, b ProjectDocument) []string {
	old := map[string]ProjectDocument{}
	for _, item := range list(a, "assets") {
		old[shotText(item, "id")] = item
	}
	var changes []string
	for _, item := range list(b, "assets") {
		id := shotText(item, "id")
		prev := old[id]
		delete(old, id)
		name := fmt.Sprintf("%s take %g", shotText(item, "kind"), number(item, "take"))
		if prev == nil {
			changes = append(changes, "added "+name)
			continue
		}
		if (shotText(item, "binned_at") == "") != (shotText(prev, "binned_at") == "") {
			action := "binned"
			if shotText(item, "binned_at") == "" {
				action = "restored"
			}
			changes = append(changes, action+" "+name)
		}
		if shotText(item, "kind") == "clip" && (number(prev, "in_seconds") != number(item, "in_seconds") || rangeEnd(prev) != rangeEnd(item)) {
			changes = append(changes, fmt.Sprintf("%s range %.3f–%.3f → %.3f–%.3f s", name, number(prev, "in_seconds"), rangeEnd(prev), number(item, "in_seconds"), rangeEnd(item)))
		}
		if status := shotText(object(item, "editorial_review"), "status"); status != "" && status != shotText(object(prev, "editorial_review"), "status") {
			changes = append(changes, name+" marked "+strconv.Quote(status))
		}
	}
	if len(old) > 0 {
		changes = append(changes, "removed "+countLabel(len(old), "take"))
	}
	if len(changes) == 0 {
		return changedFields(ProjectDocument{"assets": a["assets"]}, ProjectDocument{"assets": b["assets"]})
	}
	return changes
}

type sectionMeasure struct {
	section ProjectDocument
	summary string
}

func sectionMeasures(p projectSnapshot) []sectionMeasure {
	if len(list(p.document, "music_sections")) == 0 {
		return nil
	}
	view := ProjectDocument{"music_sections": p.document["music_sections"]}
	prepareCoverage(view)
	assets := indexSectionMedia(p.shots).assets
	var result []sectionMeasure
	for _, section := range list(view, "music_sections") {
		seconds, invalid := preferredSeconds(section, assets)
		text := sectionSeconds(seconds) + " preferred · " + measureAssembly(section, assets).description()
		if invalid != 0 {
			text += " · " + countLabel(invalid, "invalid option")
		}
		if _, err := soundtrack(p.document, section); err != nil {
			text += " · earlier soundtrack"
		}
		result = append(result, sectionMeasure{section, text})
	}
	return result
}

func compareSections(a, b projectSnapshot) []boardChange {
	old, cur := sectionMeasures(a), sectionMeasures(b)
	prev := map[string]sectionMeasure{}
	for _, v := range old {
		prev[shotText(v.section, "id")] = v
	}
	var changes []boardChange
	for _, v := range cur {
		s := v.section
		id := shotText(s, "id")
		label := "Section " + strconv.Quote(shotText(s, "label"))
		p, ok := prev[id]
		delete(prev, id)
		if !ok {
			changes = append(changes, boardChange{label: "Added section " + strconv.Quote(shotText(s, "label")), details: []string{sectionTime(s), v.summary}, section: id})
			continue
		}
		var details []string
		if shotText(p.section, "label") != shotText(s, "label") {
			details = append(details, "renamed from "+strconv.Quote(shotText(p.section, "label")))
		}
		if sectionTime(p.section) != sectionTime(s) {
			details = append(details, sectionTime(p.section)+" → "+sectionTime(s))
		}
		if p.summary != v.summary {
			details = append(details, p.summary+" → "+v.summary)
		}
		details = append(details, changedFields(p.section, s, "label", "start_seconds", "end_seconds", "kind")...)
		if len(details) > 0 {
			changes = append(changes, boardChange{label: label, details: details, section: id})
		}
	}
	for _, v := range old {
		if _, ok := prev[shotText(v.section, "id")]; ok {
			changes = append(changes, boardChange{label: "Removed section " + strconv.Quote(shotText(v.section, "label")), details: []string{sectionTime(v.section)}})
		}
	}
	return changes
}
