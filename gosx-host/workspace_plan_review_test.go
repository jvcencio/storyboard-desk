package main

import (
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func labPlanFixture(t *testing.T, s *ProjectStore) (ProjectDocument, url.Values) {
	t.Helper()
	s.lab = true
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shots := list(p, "shots")
	plan := ProjectDocument{"title": rawValue("Dawn at the pass"), "brief": rawValue("A slower descent to the river."), "shots": rawValue([]ProjectDocument{
		{"id": shots[1]["id"], "duration": rawValue(2), "purpose": rawValue("Follow the far ridge.")},
		{"id": shots[0]["id"], "duration": rawValue(4), "camera": rawValue("Pan from the ridge to the river.")},
		{"id": shots[2]["id"], "title": shots[2]["title"]},
	})}
	return p, url.Values{"csrf": {"plan"}, "project": {id}, "shot": {shotText(shots[0], "id")}, "view": {"handoff"}, "revision": {strconv.Itoa(documentRevision(p))}, "plan": {jsonText(plan)}}
}

func TestLabPlanReviewSelection(t *testing.T) {
	s := testStore(t)
	p, v := labPlanFixture(t, s)
	h := &workspaceHandler{store: s, csrf: "plan"}
	initial := storeHashes(t, s.path)
	data := v.Get("plan")
	review := func() *planReview {
		t.Helper()
		impact, _, err := previewLabPlan(p, formValues(v), false)
		if err != nil {
			t.Fatal(err)
		}
		return impact.Plan
	}
	r := review()
	if len(r.Groups) != 4 || r.Shots != 2 || r.Projects != 2 || r.ShiftedStarts != 1 || r.Groups[2].Key != "shot-0" {
		t.Fatalf("wrong review %+v", r)
	}
	body := workspacePost(h, "/preview/plan", v)
	if body.Code != 200 || !strings.Contains(body.Body.String(), "total runtime stays the same") || strings.Count(body.Body.String(), `name="plan"`) != 1 {
		t.Fatalf("preview %d", body.Code)
	}
	reject := func(code int) {
		t.Helper()
		if resp := workspacePost(h, "/plan", v); resp.Code != code {
			t.Fatalf("apply returned %d, expected %d", resp.Code, code)
		}
	}
	reject(400)
	v.Set("scope", "checked")
	v.Set("source", r.Source)
	v.Set("selection", r.Selection)
	v.Set("project-title", "yes")
	v.Set("shot-1", "yes")
	reject(400)
	r = review()
	if r.Shots != 1 || r.Projects != 1 || r.ShiftedStarts != 4 || r.Groups[2].Included || !r.Groups[3].Included {
		t.Fatal("changed selection not reflected")
	}
	v.Set("selection", r.Selection)
	v.Set("plan", strings.Replace(data, "Dawn at the pass", "Another title", 1))
	reject(400)
	if got := workspacePost(h, "/preview/plan", v); got.Code != 400 {
		t.Fatal("reused selection for new data")
	}
	v.Set("plan", strings.ReplaceAll(data, "\n", "\r\n"))
	if !reflect.DeepEqual(initial, storeHashes(t, s.path)) {
		t.Fatal("preview wrote to disk")
	}
	reject(303)
	reject(409)
	after, err := s.Load(v.Get("project"))
	old, next := list(p, "shots"), list(after, "shots")
	if err != nil || documentRevision(after) != documentRevision(p)+1 || shotText(after, "title") != "Dawn at the pass" || shotText(after, "brief") != shotText(p, "brief") || number(next[1], "duration") != 2 || shotText(next[1], "purpose") != "Follow the far ridge." {
		t.Fatal("wrong values applied", err)
	}
	for i := range old {
		if i == 1 {
			continue
		}
		if !reflect.DeepEqual(old[i], next[i]) {
			t.Errorf("unselected shot %d changed", i)
		}
	}
}

func TestLabPlanReviewIgnoredAndUnchanged(t *testing.T) {
	s := testStore(t)
	p, v := labPlanFixture(t, s)
	h := &workspaceHandler{store: s, csrf: "plan"}
	plan := projectPlan(p)
	plan["music_video"] = rawValue(true)
	shots := list(plan, "shots")
	shots[0]["assets"] = rawValue([]string{"ignore this"})
	shots[1]["<custom>"] = rawValue("value")
	plan["shots"] = rawValue(shots)
	v.Set("plan", jsonText(plan))
	body := workspacePost(h, "/preview/plan", v)
	html := body.Body.String()
	for _, want := range []string{"No changes to import", "Shot · assets", "Project · music_video", "Shot · &lt;custom&gt;"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if body.Code != 200 || strings.Contains(html, "Apply checked changes") {
		t.Fatal("empty review offered a save")
	}
	diff := changedText("Notes", strings.Repeat("山", 1500)+"East", strings.Repeat("山", 1500)+"West")
	if !strings.Contains(diff.Before, "East") || !strings.Contains(diff.After, "West") || len([]rune(diff.Before)) > 362 {
		t.Fatal("lost late edit in a long Unicode field")
	}
	shots[0]["id"] = shots[1]["id"]
	plan["shots"] = rawValue(shots)
	v.Set("plan", jsonText(plan))
	if got := workspacePost(h, "/preview/plan", v); got.Code != 400 {
		t.Fatal("duplicate ID allowed")
	}
}

func TestLabPlanReviewDirection(t *testing.T) {
	s := testStore(t)
	p, v := labPlanFixture(t, s)
	shots := list(p, "shots")
	first := shots[0]
	patch := ProjectDocument{"id": first["id"], "grok_prompt": rawValue("Pan down to water."), "image_inspected": rawValue(true), "verdict": rawValue("ready_for_review"), "basis": rawValue(newDirectionBatch(p, shots).basis(first))}
	plan := ProjectDocument{"shots": rawValue([]ProjectDocument{patch})}
	v.Set("plan", jsonText(plan))
	impact, _, err := previewLabPlan(p, formValues(v), false)
	if err != nil || impact.Plan.Shots != 1 || len(impact.Plan.Ignored) != 0 || len(impact.Plan.Groups[0].Changes) < 2 {
		t.Fatal("direction patch not grouped", err)
	}
	v.Set("source", impact.Plan.Source)
	v.Set("selection", impact.Plan.Selection)
	v.Set("shot-0", "yes")
	after, err := s.applyLabPlan(formValues(v))
	if err != nil || shotText(object(list(after, "shots")[0], "direction_review"), "grok_prompt") != "Pan down to water." {
		t.Fatal("review not applied", err)
	}
}
