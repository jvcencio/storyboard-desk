package main

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func referenceFixture(t *testing.T, s *ProjectStore) ProjectDocument {
	t.Helper()
	s.lab = true
	p, err := seedLab(s, true)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	p, err = s.ReferenceNote(id, documentRevision(p), 0, "add", "Colour notes", "https://example.com/river", "Use the cooler palette after the crossing.")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReferenceGalleryReadOnly(t *testing.T) {
	s := testStore(t)
	p := referenceFixture(t, s)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[2], "id")
	path := pageURL(id, "references", sid, "")
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	h := &workspaceHandler{store: r}
	before := storeHashes(t, s.path)
	html := labPage(t, h, path+"&manage=1", 200)
	for _, blocked := range []string{`method="post"`, "Remove note", "Add or edit", `<textarea`, `src="https://`} {
		if strings.Contains(html, blocked) {
			t.Fatal("unsafe inspection control", blocked)
		}
	}
	if strings.Count(html, "?preview=grid") != 3 || !strings.Contains(html, "noopener noreferrer") || strings.Count(html, "<img") != 3 {
		t.Fatal("reference previews or source links")
	}
	pair := path + "&q=COOL+02&compare=" + referenceKey(p, 1)
	html = labPage(t, h, pair, 200)
	if strings.Count(html, "<img") != 3 || strings.Count(html, "?preview=grid") != 1 || !strings.Contains(html, "030 · A glint of water") || strings.Contains(html, "Ridge at sunrise") {
		t.Fatal("wrong reference comparison")
	}
	if body := labPage(t, h, path+"&type=Notes&q=example.com+palette", 200); strings.Contains(body, "<img") || !strings.Contains(body, "Colour notes") {
		t.Fatal("bad note search")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("comparison changed inspected project")
	}
	if body := labPage(t, &workspaceHandler{store: s, csrf: "test"}, path+"&manage=1", 200); !strings.Contains(body, "Save reference note") || strings.Contains(body, "<img") {
		t.Fatal("management controls or unwanted originals")
	}
	_, e = s.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("The next morning")})
	if e != nil {
		t.Fatal(e)
	}
	if body := labPage(t, h, pair, 200); strings.Contains(body, "data-still-pair") || !strings.Contains(body, "Choose it again") {
		t.Fatal("followed stale target")
	}
}

func TestReferenceGalleryBounded(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	_, e := s.mutate(id, documentRevision(p), func(p ProjectDocument) error {
		var refs []ProjectDocument
		for i := range 600 {
			refs = append(refs, ProjectDocument{"title": rawValue(fmt.Sprintf("Plate %03d", i)), "path": rawValue(fmt.Sprintf("media/%d.jpg", i))})
		}
		refs[0]["path"] = rawValue("media/../../outside.jpg")
		p["visual_references"] = rawValue(refs)
		p["references"] = rawValue([]ProjectDocument{{"url": rawValue("javascript:alert(1)")}, {"url": rawValue("https://me:password@example.com/")}})
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	path := pageURL(id, "references", "", "")
	h := &workspaceHandler{store: r}
	for _, test := range []struct {
		q, want string
		count   int
	}{
		{"", "1–12 of 602", 11}, {"&page=2", "13–24 of 602", 12}, {"&page=999999999999999999999", "601–602 of 602", 0},
		{"&q=" + url.QueryEscape("PLATE 59"), "1–12 of 16", 12},
	} {
		html := labPage(t, h, path+test.q, 200)
		if !strings.Contains(html, test.want) || strings.Count(html, "<img") != test.count || strings.Contains(html, "outside.jpg") || strings.Contains(html, "password") || strings.Contains(html, "javascript:alert") {
			t.Fatalf("invalid gallery %s: %d images", test.q, strings.Count(html, "<img"))
		}
	}
}
