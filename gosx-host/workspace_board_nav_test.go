package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestBoardNavigationRevisitedScene(t *testing.T) {
	s := testStore(t)
	p, e := s.CreateTemplate(ProjectDocument{"title": rawValue("Repeated scene"), "shots": rawValue([]ProjectDocument{
		{"title": rawValue("First"), "scene": rawValue("A"), "duration": rawValue(3.125)},
		{"title": rawValue("Break"), "scene": rawValue("B"), "duration": rawValue(4)},
		{"title": rawValue("Return"), "scene": rawValue("A"), "duration": rawValue(2)},
	})})
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	a, b, c := shotText(shots[0], "id"), shotText(shots[1], "id"), shotText(shots[2], "id")
	h := &workspaceHandler{store: s, csrf: "test"}
	before := storeHashes(t, s.path)
	check := func(sid, scene string, expected ...string) {
		t.Helper()
		body := labPage(t, h, pageURL(id, "board", sid, scene), 200)
		for _, part := range expected {
			if !strings.Contains(body, part) {
				t.Errorf("missing %q", part)
			}
		}
	}
	check(a, "A", "Next 030", "Show card", "start=here#sequence")
	check(c, "A", "Shot 030 · 7.125 s into sequence", "Previous 010", "Takes")
	check(b, "A", "This shot is outside the scene filter.", "Show in whole episode")
	check("", "Unknown", "No shots in this scene.", "Show whole episode")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("navigation changed board")
	}
}
