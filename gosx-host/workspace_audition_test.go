package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestSongAuditionsLabOnly(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "fixture"}
	path := pageURL(id, "audition", "", "")
	if strings.Contains(labPage(t, h, pageURL(id, "board", "", ""), 200), "Song auditions") {
		t.Fatal("audition tab outside lab")
	}
	labPage(t, h, path, 404)
	s.lab = true
	html := labPage(t, h, path, 200)
	if strings.Count(html, "data-local-track") != 2 || !strings.Contains(html, "suno-timing-request") || strings.Contains(html, "api.suno.com") || strings.Contains(sunoTimingRequest, id) || strings.Contains(sunoTimingRequest, shotText(p, "title")) {
		t.Fatal("audition should be a local lab with a generic copy-only request")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("audition changed a saved file")
	}
}
