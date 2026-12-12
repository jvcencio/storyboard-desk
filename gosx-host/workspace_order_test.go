package main

import (
	"bytes"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestMovePreview(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	// Compare the same serialized form before and after the edit. New
	// section rows have not yet been indented in the fixture's return value.
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shots := list(p, "shots")
	sid, target := shotText(shots[2], "id"), shotText(shots[0], "id")
	rev := documentRevision(p)
	h := &workspaceHandler{store: s, csrf: "test"}
	path := pageURL(id, "order", sid, "Ridge") + "&target=" + target + "&side=before"
	values := url.Values{"csrf": {"test"}, "project": {id}, "shot": {sid}, "target": {target}, "side": {"before"}, "revision": {strconv.Itoa(rev)}, "view": {"board"}}
	before := storeHashes(t, s.path)
	impact, e := previewEdit(p, "/save", map[string]string{"project": id, "revision": strconv.Itoa(rev), "shot": target, "duration": "4"})
	if e != nil || len(impact.Markers) != 3 || !strings.Contains(impact.Markers[0], "First refrain · 020 At the crossing → 010 First light") || !strings.Contains(impact.Markers[2], "Last chord · After picture → 030 The far shore") {
		t.Fatal(e, impact.Markers)
	}
	labPage(t, h, path, 404)
	if res := workspacePost(h, "/move-to", values); res.Code != 404 {
		t.Fatal(res.Code)
	}
	s.lab = true
	page := labPage(t, h, pageURL(id, "board", sid, "Ridge"), 200)
	if strings.Contains(page, "board-move") || !strings.Contains(page, "Move shot…") {
		t.Fatal("arrows can swap with a hidden neighbor")
	}
	page = labPage(t, h, path, 200)
	for _, want := range []string{"030 → 010", "9.00 s → 0.00 s", "Song markers that land on a different shot", "First refrain", "Apply move", "At the crossing"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, q := range []string{"&target=" + sid + "&side=before", "&target=missing&side=before", "&target=" + target + "&side=invalid", "&target=" + shotText(shots[1], "id") + "&side=after"} {
		if strings.Contains(labPage(t, h, pageURL(id, "order", sid, "")+q, 200), "Apply move") {
			t.Errorf("allowed invalid move %s", q)
		}
	}
	labPage(t, h, pageURL(id, "order", "fallback", ""), 404)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview changed the project")
	}
	if _, err := s.UpdateProject(id, rev, ProjectDocument{"title": rawValue("New save")}); err != nil {
		t.Fatal(err)
	}
	before = storeHashes(t, s.path)
	if res := workspacePost(h, "/move-to", values); res.Code != 409 || !strings.Contains(res.Body.String(), "No shots moved") || strings.Contains(res.Body.String(), "Apply move") || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatalf("stale move: %d", res.Code)
	}
	values.Set("revision", strconv.Itoa(rev+1))
	if res := workspacePost(h, "/move-to", values); res.Code != 303 || !strings.HasSuffix(res.Header().Get("Location"), "#active-shot") {
		t.Fatalf("bad move %d", res.Code)
	}
	updated, err := s.Load(id)
	if err != nil || documentRevision(updated) != rev+2 || shotText(updated, "title") != "New save" {
		t.Fatal(err)
	}
	moved := list(updated, "shots")
	for i, j := range []int{2, 0, 1} {
		if !reflect.DeepEqual(moved[i], shots[j]) {
			t.Fatalf("shot %d changed", j)
		}
	}
	for _, k := range []string{"soundtrack", "music_cues", "music_sections"} {
		if !bytes.Equal(updated[k], p[k]) {
			t.Fatal("changed " + k)
		}
	}
}

func TestRelocateShot(t *testing.T) {
	p := ProjectDocument{"shots": rawValue([]ProjectDocument{{"id": rawValue("a")}, {"id": rawValue("b")}, {"id": rawValue("c")}, {"id": rawValue("d")}})}
	for _, tc := range []struct{ src, target, side, want string }{
		{"a", "d", "before", "bcad"}, {"a", "d", "after", "bcda"}, {"d", "b", "after", "abdc"}, {"c", "a", "before", "cabd"},
	} {
		after := cloneDocument(p)
		if e := relocateShot(tc.src, tc.target, tc.side)(after); e != nil {
			t.Fatal(e)
		}
		got := ""
		for _, s := range list(after, "shots") {
			got += shotText(s, "id")
		}
		if got != tc.want {
			t.Fatalf("%+v got %s", tc, got)
		}
	}
}
