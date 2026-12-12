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
func (s *ProjectStore) shotListCSV(id string, values url.Values) (string, []byte, error) {
	project, e := s.snapshot(id)
	if e != nil {
		return "", nil, fmt.Errorf("project unavailable")
	}
	p := project.document
	rev := strconv.Itoa(documentRevision(p))
	if values.Get("revision") != rev {
		return "", nil, ErrRevision
	}
	filter := values.Get("show")
	if !containsField([]string{"", "starter", "short", "missing", "unknown", "direction", "selected"}, filter) {
		return "", nil, fmt.Errorf("choose a readiness filter")
	}
	w := workspacePage{project: p, shots: project.shots, scene: values.Get("scene")}
	batch := newDirectionBatch(p, project.shots)
	var data bytes.Buffer
	writer := csv.NewWriter(&data)
	writer.UseCRLF = true
	writer.Write([]string{"Project", "Revision", "Shot", "Shot ID", "Scene", "Title", "Sequence start (s)", "Target (s)", "Starter status", "Starter file", "Footage", "Clip file", "Source in (s)", "Source out (s)", "Direction review", "Scene audio"})
	seconds := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	for _, r := range w.progressRows(batch) {
		if !r.matches(filter) {
			continue
		}
		shot := r.shot
		sid := shotText(shot, "id")
		still := selectedAsset(shot, "keyframe")
		clip := selectedAsset(shot, "clip")
		start, end := "", ""
		if clip != nil {
			start = seconds(number(clip, "in_seconds"))
			if t := rangeEnd(clip); t > 0 {
				end = seconds(t)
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
			seconds(r.start), seconds(number(shot, "duration")), r.starter, sheet.Text(shotText(still, "original_name")), r.clip, sheet.Text(shotText(clip, "original_name")), start, end, sheet.Text(direction), audio,
		})
	}
	writer.Flush()
	return "storyboard-shots-r" + rev + ".csv", data.Bytes(), writer.Error()
}
