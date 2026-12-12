package main

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

func activityFixture(t *testing.T, s *ProjectStore) ProjectDocument {
	t.Helper()
	p, err := s.CreateTemplate(ProjectDocument{"title": rawValue("River sequence"), "shots": rawValue([]ProjectDocument{
		{"title": rawValue("Morning reflections"), "duration": rawValue(4), "scene": rawValue("River")},
		{"title": rawValue("Distant hills"), "duration": rawValue(3), "scene": rawValue("Bridge")},
	})})
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[1], "id")
	cut := cutComparison{Title: "Final bridge", ShotID: sid, FPS: 24, StartFrame: 10, EndFrame: 150}
	p, err = s.mutate(id, documentRevision(p), func(p ProjectDocument) error {
		p["cut_passages"] = rawValue([]cutComparison{cut})
		p["cut_notes"] = rawValue([]ProjectDocument{
			{"basis": rawValue(cut.basis()), "state": rawValue("Open"), "frame": rawValue(36), "note": rawValue("Hold the reflection for one more beat."), "reviewer": rawValue("Director")},
			{"state": rawValue("Resolved"), "note": rawValue("Closed issue")},
		})
		p["song_planning"] = rawValue(songPlanning{Version: 1, Jobs: []planningJob{
			{ID: "aabbcc112233", Project: id, Provider: "Claude", Kind: "Outline", Status: "unknown", Prompt: "Private draft prompt"},
			{ID: "aabbcc112234", Project: id, Provider: "OpenAI", Kind: "Finished outline", Status: "done"},
		}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range []struct{ id, project, status, model string }{
		{"abcd12341234", id, "in_progress", "Motion study"},
		{"abcd12341235", id, "done", "Completed job"},
		{"abcd12341236", "other", "unknown", "Other project job"},
	} {
		if err = s.writeAuxJSON("", "cloud/jobs/"+job.id+".json", ProjectDocument{
			"id": rawValue(job.id), "project_id": rawValue(job.project), "shot_id": rawValue(sid), "reserved_usd": rawValue(.2), "model": rawValue(job.model), "status": rawValue(job.status), "prompt": rawValue("Private generation prompt"), "created_at": rawValue("2026-12-10 14:00"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestActivityScopeAndTrial(t *testing.T) {
	s := testStore(t)
	p := activityFixture(t, s)
	id := shotText(p, "id")
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	path := pageURL(id, "readiness", "", "River")
	before := storeHashes(t, s.path)
	for _, store := range []*ProjectStore{reader, s} {
		body := labPage(t, &workspaceHandler{store: store, csrf: "test"}, path, 200)
		for _, v := range []string{"Review 3 open items", "1 unfinished generation request", "1 unsettled planning task", "1 open finding", "Generation · in progress", "Motion study", "Planning · unknown", "Final bridge", "020 · Distant hills", "0:01.500", "Hold the reflection"} {
			if !strings.Contains(body, v) {
				t.Errorf("missing %s", v)
			}
		}
		for _, v := range []string{"Other project job", "Completed job", "Private generation prompt", "Private draft prompt", "Closed issue", "Finished outline"} {
			if strings.Contains(body, v) {
				t.Errorf("unrelated activity %s", v)
			}
		}
	}
	if reader.cloud != nil || reader.planner != nil {
		t.Fatal("inspector started a service")
	}
	trial, e := projectLab(reader, id, t.TempDir(), io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	defer trial.Close()
	for _, view := range []string{"readiness", "generate"} {
		body := labPage(t, &workspaceHandler{store: trial, csrf: "test"}, pageURL(id, view, "", ""), 200)
		if !strings.Contains(body, "Generation receipts stayed in the original workspace") || strings.Contains(body, "0 unfinished generation") || strings.Contains(body, "Motion study") {
			t.Errorf("misleading trial activity for %s", view)
		}
	}
	if trial.cloud != nil || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("activity started a trial cloud service or changed the project")
	}
}
