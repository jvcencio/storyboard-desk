package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/url"
	"strconv"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
)

// Produce the same subset as the open page without writing into exports/.
// Refuse a stale download so it cannot silently include a new cut.
func (s *ProjectStore) shotList(id string, values url.Values) (ProjectDocument, []shotProgress, *directionBatch, error) {
	project, e := s.snapshot(id)
	if e != nil {
		return nil, nil, nil, fmt.Errorf("project unavailable")
	}
	p := project.document
	rev := strconv.Itoa(documentRevision(p))
	if values.Get("revision") != rev {
		return nil, nil, nil, ErrRevision
	}
	filter := values.Get("show")
	if !containsField([]string{"", "starter", "short", "missing", "unknown", "direction", "selected"}, filter) {
		return nil, nil, nil, fmt.Errorf("choose a readiness filter")
	}
	w := workspacePage{project: p, shots: project.shots, scene: values.Get("scene")}
	batch := newDirectionBatch(p, project.shots)
	rows := w.progressRows(batch)
	out := rows[:0]
	for _, r := range rows {
		if r.matches(filter) {
			out = append(out, r)
		}
	}
	return p, out, batch, nil
}

func (s *ProjectStore) shotListCSV(id string, values url.Values) (string, []byte, error) {
	p, rows, batch, err := s.shotList(id, values)
	if err != nil {
		return "", nil, err
	}
	rev := strconv.Itoa(documentRevision(p))
	var data bytes.Buffer
	writer := csv.NewWriter(&data)
	writer.UseCRLF = true
	writer.Write([]string{"Project", "Revision", "Shot", "Shot ID", "Scene", "Title", "Sequence start (s)", "Target (s)", "Starter status", "Starter file", "Footage", "Clip file", "Source in (s)", "Source out (s)", "Direction review", "Scene audio"})
	seconds := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	for _, r := range rows {
		shot := r.shot
		sid := shotText(shot, "id")
		start, end := "", ""
		if r.selected {
			start = seconds(r.in)
			if r.end > 0 {
				end = seconds(r.end)
			}
		}
		direction := shotText(object(shot, "direction_review"), "verdict")
		if r.stale {
			direction = "Outdated"
		}
		audio := ""
		if audioFirst(p) {
			audio = "Needs lock"
			if batch.playback[sid].take != nil {
				audio = "Locked"
			}
		}
		writer.Write([]string{
			sheet.Text(shotText(p, "title")), rev, fmt.Sprintf("%03d", r.number), sheet.Text(sid), sheet.Text(shotText(shot, "scene")), sheet.Text(shotText(shot, "title")),
			seconds(r.start), seconds(number(shot, "duration")), r.starter, sheet.Text(r.stillName), r.clip, sheet.Text(r.clipName), start, end, sheet.Text(direction), audio,
		})
	}
	writer.Flush()
	return "storyboard-shots-r" + rev + ".csv", data.Bytes(), writer.Error()
}
