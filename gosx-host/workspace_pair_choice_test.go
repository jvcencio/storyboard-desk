package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestPairChoiceScope(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	first, second := shots[0], shots[1]
	a := libraryTake{first, list(first, "assets")[0]}
	b := libraryTake{first, list(first, "assets")[1]}
	c := libraryTake{second, list(second, "assets")[0]}
	original := storeHashes(t, s.path)
	path := func(other libraryTake) string {
		q := url.Values{"pin": {a.key()}, "pair": {other.key()}, "layout": {"sheet"}}
		return pageURL(id, "library", shotText(second, "id"), "") + "&" + q.Encode()
	}
	h := &workspaceHandler{store: s, csrf: "test"}
	if body := labPage(t, h, path(b), 200); !strings.Contains(body, "Select &amp; approve B") || !strings.Contains(body, "clears starter approval") {
		t.Fatal("missing same-shot choice")
	}
	if body := labPage(t, h, path(c), 200); strings.Contains(body, "pair-decision") {
		t.Fatal("compared shots have different destinations")
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	body := labPage(t, &workspaceHandler{store: reader}, path(b), 200)
	if !strings.Contains(body, "Compare takes") || strings.Contains(body, "pair-decision") || strings.Contains(body, `method="post"`) {
		t.Fatal("expected read-only comparison")
	}
	if !reflect.DeepEqual(original, storeHashes(t, s.path)) {
		t.Fatal("comparison changed project")
	}
}

func TestPairChoiceRange(t *testing.T) {
	clip := ProjectDocument{"kind": rawValue("clip"), "in_seconds": rawValue(.5), "out_seconds": rawValue(2.5), "duration_seconds": rawValue(9), "editorial_review": rawValue(map[string]string{"status": "avoid"})}
	take := libraryTake{ProjectDocument{"duration": rawValue(3)}, clip}
	if note := pairTakeNote(nil, take, false); !strings.Contains(note, "short") || !strings.Contains(note, "avoid") {
		t.Fatal(note)
	}
	delete(clip, "out_seconds")
	if note := pairTakeNote(nil, take, false); !strings.Contains(note, "Covers this shot") {
		t.Fatal(note)
	}
	delete(clip, "duration_seconds")
	if note := pairTakeNote(nil, take, false); !strings.Contains(note, "unknown") {
		t.Fatal(note)
	}
}
