package main

import (
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func BenchmarkProjectHandoff(b *testing.B) {
	s, pid := workspaceBoardFixture(b)
	p, e := s.Load(pid)
	if e != nil {
		b.Fatal(e)
	}
	p["audio_first"] = rawValue(true)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e := claudeHandoff(p, "", ""); e != nil {
			b.Fatal(e)
		}
	}
}

func TestDirectionBatchImpact(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	var reviews []ProjectDocument
	for _, shot := range shots[:3] {
		reviews = append(reviews, ProjectDocument{"id": shot["id"], "basis": rawValue(directionBasis(p, shot)), "image_inspected": rawValue(true), "verdict": rawValue("ready_for_review"), "grok_prompt": rawValue("Move slowly toward the river.")})
	}
	p, e = s.ApplyPlan(shotText(p, "id"), documentRevision(p), ProjectDocument{"shots": rawValue(reviews)})
	if e != nil {
		t.Fatal(e)
	}
	shots = list(p, "shots")
	for _, shot := range shots[:3] {
		if !optimizedDirectionReady(p, shot) {
			t.Fatal("review did not bind to original shot")
		}
	}
	before := storeHashes(t, s.path)
	after := cloneDocument(p)
	if e = editShot(shotText(shots[0], "id"), ProjectDocument{"action": rawValue("Move uphill")})(after); e != nil {
		t.Fatal(e)
	}
	impact := compareImpact(p, after)
	if len(impact.Directions) != 3 || len(impact.Starters) != 0 {
		t.Fatalf("sequence-wide direction change: %+v", impact)
	}
	if stale := compareImpact(after, after); len(stale.Directions) != 0 {
		t.Fatal("reported a review that was already stale")
	}
	after = cloneDocument(p)
	if e = editShot(shotText(shots[0], "id"), ProjectDocument{"composition": rawValue("A different frame")})(after); e != nil {
		t.Fatal(e)
	}
	if impact = compareImpact(p, after); len(impact.Directions) != 1 || len(impact.Starters) != 1 {
		t.Fatalf("one shot review: %+v", impact)
	}
	page := workspacePage{project: after, shots: list(after, "shots"), readinessFilter: "direction"}
	view := gosx.RenderHTML(page.readiness())
	if !strings.Contains(view, "1 outdated direction review") || !strings.Contains(view, "First light") || strings.Contains(view, "The pass") {
		t.Fatal("direction review filter did not isolate the stale shot")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("draft affected saved reviews")
	}
}

func TestBatchedDirectionFingerprints(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	shots[0]["action"] = rawValue("Cross the river  雪 🦆\nBefore the mist lifts.")
	shots[2]["scene"] = shots[0]["scene"]
	p["shots"] = rawValue(shots)
	p["references"] = rawValue([]map[string]any{{"sequence": []int{1, 2}, "title": "\"sequence\": null"}})
	p["episode_notes"] = rawValue("Count breaths")
	p["visual_references"] = rawValue([]map[string]any{{"sha256": "test", "title": "sunset"}})
	for _, mode := range []string{"standard", "music_video", "audio_first"} {
		p["music_video"] = rawValue(mode == "music_video")
		p["audio_first"] = rawValue(mode == "audio_first")
		p["scene_audio_takes"] = rawValue([]map[string]any{{"id": "one", "scene": "Ridge", "sha256": "some-take"}})
		p["scene_audio_locks"] = rawValue(map[string]any{"Ridge": map[string]any{"take": "one", "basis": timingForScene(p, shots[0]).basis}})
		batch := newDirectionBatch(p, shots)
		for i, shot := range shots {
			if got, want := batch.basis(shot), directionBasis(p, shot); got != want {
				t.Errorf("%s shot %d got %q want %q", mode, i, got, want)
			}
			for _, verdict := range []string{"ready_for_review", "needs_image_fix", "stale"} {
				basis := directionBasis(p, shot)
				if verdict == "stale" {
					basis = "older"
				}
				shot["direction_review"] = rawValue(ProjectDocument{"image_inspected": rawValue(true), "image_id": rawOr(shot, "selected_keyframe", nil), "current_basis": rawValue(basis), "verdict": rawValue(verdict), "grok_prompt": rawValue("Dawn")})
				got := batch.prompt(i, "grok")
				if !reflect.DeepEqual(got, promptPackage(p, shot, "grok")) || boolean(got, "optimized_direction_ready") != optimizedDirectionReady(p, shot) {
					t.Fatalf("batch export prompt differs at %s shot %d %s", mode, i, verdict)
				}
			}
			delete(shot, "direction_review")
		}
	}
}
