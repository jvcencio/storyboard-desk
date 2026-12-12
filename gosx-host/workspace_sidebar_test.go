package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func checkSidebar(t *testing.T, data []byte, id string) {
	t.Helper()
	original := bytes.Clone(data)
	full, want := decodeProjectSnapshot(data, id)
	got, err := decodeSidebar(data, id)
	if fmt.Sprint(err) != fmt.Sprint(want) {
		t.Fatalf("sidebar validation %v, normal reader %v", err, want)
	}
	if want == nil && !reflect.DeepEqual(got, sidebarSummary(full.document)) {
		t.Fatalf("sidebar %q, normal reader %q", got, sidebarSummary(full.document))
	}
	if !bytes.Equal(data, original) {
		t.Fatal("sidebar reader altered input bytes")
	}
}
func TestSidebarLegacyAndCurrent(t *testing.T) {
	id := legacyFixtureID(t)
	data, e := os.ReadFile(filepath.Join("testdata", "legacy", "projects", id, "project.json"))
	if e != nil {
		t.Fatal(e)
	}
	checkSidebar(t, data, id)
	s := testStore(t)
	p := createTestProject(t, s)
	id = shotText(p, "id")
	data, e = os.ReadFile(filepath.Join(s.path, id, "project.json"))
	if e != nil {
		t.Fatal(e)
	}
	fields, shots := sidebarRows(data)
	if shotText(fields, "id") != id || len(shots) != 1 || fields["shots"] != nil {
		t.Fatal("current board did not decode shots directly")
	}
	checkSidebar(t, data, id)
	b := workspaceIndex{}
	projects, e := s.workspaceProjects(&b)
	if e != nil || len(projects) != 1 || len(projects[0]) != 3 || len(b.selected.shots) != 1 || b.selected.document["shots"] == nil {
		t.Fatal("sidebar held a full board or selected a partial board", e)
	}
}

func FuzzSidebarMatchesReader(f *testing.F) {
	for _, data := range []string{
		`{"id":"p","revision":1,"title":"A","shots":[{"id":"s","assets":[]}]}`,
		`{"id":"p","revision":1,"title":"Legacy \ud800 雪","shots":[{"id":"a","id":"s"}]}`,
		`{"id":"x","id":"p","revision":1,"title":"Legacy","shots":[{"id":"s","duration":1,"duration":2}]}`,
		`{"id":"p","revision":0,"title":"A","shots":null,"shots":[{"id":"x"}]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a","assets":{}}]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a","duration":0}]}`,
		`{"id":"p","revision":1,"audio_first":true,"music_video":"true","shots":[{"id":"a"}]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a"},{"id":"a"}]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a","purpose":null}]}`,
		`{"id":"p","revision":1,"ShOtS":[{"id":"a"}]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a"}]}{}`,
		`{"id":"p","revision":1,"shots":[]}`,
		`{"id":"p","revision":1,"shots":[{"id":"a","assets":[{"n":900719925474099312345}]}],"unknown":[1,2,null]}`,
		"{", "null", "", "\xff",
	} {
		f.Add([]byte(data))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		checkSidebar(t, data, "p")
	})
}
