package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

var noteStates = []string{"Open", "Fixed", "Accepted as intentional", "Deferred"}

func parsePassageMarkers(input string, start, end int) ([]comparisonMarker, error) {
	var markers []comparisonMarker
	for _, line := range strings.Split(input, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		frame, label, ok := strings.Cut(line, "|")
		n, e := strconv.Atoi(strings.TrimSpace(frame))
		label = strings.TrimSpace(label)
		if !ok || e != nil || n < start || n >= end || label == "" {
			return nil, fmt.Errorf("write each cue as a master frame in the passage followed by | and a label")
		}
		if e = validateText(rawValue(label)); e != nil {
			return nil, e
		}
		markers = append(markers, comparisonMarker{Label: label, Frame: n})
	}
	return markers, nil
}

func carryNotes(p ProjectDocument, previous *cutComparison) []priorReviewNote {
	var open []priorReviewNote
	for _, n := range list(p, "cut_notes") {
		if shotText(n, "basis") == previous.basis() && shotText(n, "state") == "Open" {
			open = append(open, priorReviewNote{shotText(n, "reviewer"), fmt.Sprintf("Master frame %.0f at %d fps", number(n, "frame"), previous.FPS), shotText(n, "note")})
		}
	}
	return open
}

func (s *ProjectStore) saveCutNote(id string, rev int, v url.Values) (ProjectDocument, error) {
	cut, err := s.loadCutComparison(id)
	if err != nil {
		return nil, err
	}
	if cut == nil || v.Get("basis") != cut.basis() {
		return nil, fmt.Errorf("reopen the current comparison before saving a finding")
	}
	state := v.Get("state")
	if !containsField(noteStates, state) {
		return nil, fmt.Errorf("choose a finding status")
	}
	return s.mutate(id, rev, func(p ProjectDocument) error {
		rows := list(p, "cut_notes")
		if nid := v.Get("note_id"); nid != "" {
			for _, n := range rows {
				if shotText(n, "id") == nid && shotText(n, "basis") == cut.basis() {
					n["state"], n["updated_at"] = rawValue(state), rawValue(stamp())
					p["cut_notes"] = rawValue(rows)
					return nil
				}
			}
			return fmt.Errorf("finding does not belong to this comparison")
		}
		frame, err := intField(v, "frame", cut.StartFrame, cut.EndFrame-1)
		if err != nil {
			return err
		}
		note, reviewer := strings.TrimSpace(v.Get("note")), strings.TrimSpace(v.Get("reviewer"))
		if note == "" || !containsField([]string{"Director", "Claude", "Neon"}, reviewer) {
			return fmt.Errorf("supply the observation and its source")
		}
		if err := validateText(rawValue(note)); err != nil {
			return err
		}
		nid, err := newStorageID()
		if err != nil {
			return err
		}
		n := ProjectDocument{"id": rawValue(nid), "basis": rawValue(cut.basis()), "frame": rawValue(frame), "reviewer": rawValue(reviewer), "note": rawValue(note), "state": rawValue(state), "updated_at": rawValue(stamp())}
		p["cut_notes"] = rawValue(append(rows, n))
		return nil
	})
}

func (w workspacePage) cutNotes() gosx.Node {
	c := w.comparison
	f := w.form("/comparison-note")
	rows := []any{el("h3", txt("Findings to track"))}
	for _, n := range list(w.project, "cut_notes") {
		if shotText(n, "basis") != c.basis() {
			continue
		}
		fields := append(f.controls(), hidden("basis", c.basis()), hidden("note_id", shotText(n, "id")), f.selectField("Status", "state", shotText(n, "state"), noteStates), button("Update finding"))
		rows = append(rows, el("article", el("b", txt(shotText(n, "reviewer")+" · "+comparisonTime(int(number(n, "frame")), c.FPS))), el("p", txt(shotText(n, "note"))), el("form", fields...)))
	}
	fields := append(f.controls(), hidden("basis", c.basis()), f.selectField("Source", "reviewer", "Director", []string{"Director", "Claude", "Neon"}), f.field("Master frame", "frame", strconv.Itoa(c.StartFrame), "number"), f.field("What did you see or hear?", "note", "", "textarea"), f.selectField("Status", "state", "Open", noteStates), button("Save finding"))
	return cls("section", "paper", append(rows, el("details", el("summary", txt("Add a finding")), el("form", fields...)))...)
}
