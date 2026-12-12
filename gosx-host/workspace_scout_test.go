package main

import (
	"bytes"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func scoutShelfFixture() workspacePage {
	w := workspacePage{store: &ProjectStore{lab: true}, view: "scouting", project: ProjectDocument{"id": rawValue("010203040506"), "title": rawValue("Test project")}}
	for i := 1; i <= 100; i++ {
		w.shots = append(w.shots, ProjectDocument{"id": rawValue(fmt.Sprintf("%012x", i)), "title": rawValue(fmt.Sprintf("Cut %d", i))})
	}
	w.shot = w.shots[4]
	for i := 1; i <= 600; i++ {
		id := fmt.Sprintf("%012x", i+1000)
		w.scouts = append(w.scouts, ProjectDocument{"title": rawValue(fmt.Sprintf("Found moment %d", i)), "source": rawValue("Camera roll"), "notes": rawValue("Study the silhouette"), "kind": rawValue("clip"), "fps_num": rawValue(24), "fps_den": rawValue(1), "in_frame": rawValue(12), "out_frame": rawValue(48), "id": rawValue(id), "path": rawValue("media/scouting/" + id + ".mp4"), "original_name": rawValue(fmt.Sprintf("footage-%d.mp4", i))})
	}
	return w
}

func TestScoutShelfSize(t *testing.T) {
	w := scoutShelfFixture()
	html := gosx.RenderHTML(w.scoutShelf())
	if strings.Count(html, "<video") != 12 || strings.Count(html, "<option") > 115 || strings.Count(html, "name=\"target_shot\"") != 1 || len(html) > 25000 {
		t.Fatal("scouting page grew with the library")
	}
	if !strings.Contains(html, "Found moment 600") || strings.Contains(html, "Found moment 588<") || !strings.Contains(html, "#t=0.500000000,2.000000000") {
		t.Fatal("unexpected order or clip range")
	}
	t.Logf("600 moments, 100 shots: %d bytes, %d videos, %d options", len(html), strings.Count(html, "<video"), strings.Count(html, "<option"))
}

func BenchmarkScoutShelf(b *testing.B) {
	w := scoutShelfFixture()
	b.ReportAllocs()
	for b.Loop() {
		gosx.RenderHTML(w.scoutShelf())
	}
}

func addScoutStills(t *testing.T, s *ProjectStore) []ProjectDocument {
	t.Helper()
	for i, title := range []string{"Climb to the pass", "Blue ridgeline", "A bend in the river", "Sun above the trees"} {
		data, e := labArtwork(i + 1)
		if e != nil {
			t.Fatal(e)
		}
		v := url.Values{"title": {title}, "source": {"Valley studies"}, "notes": {[]string{"Check the path against the skyline.", "Try a quieter opening.", "Hold the reflection for two beats.", "Match the warmth of the last shot."}[i]}}
		if e = s.saveScout(v, fmt.Sprintf("valley-%d.png", i+1), int64(len(data)), bytes.NewReader(data)); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := s.scoutRows()
	if e != nil || len(rows) != 4 {
		t.Fatal(len(rows), e)
	}
	return rows
}

func TestScoutInspection(t *testing.T) {
	s := testStore(t)
	rows := addScoutStills(t, s)
	id := shotText(rows[0], "id")
	before := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader, csrf: "token"}
	body := labPage(t, h, "/?view=scouting&q=Valley-1.PNG", 200)
	if !strings.Contains(body, "Climb to the pass") || strings.Contains(body, "Blue ridgeline") || strings.Contains(body, `method="post"`) {
		t.Fatal("read-only scouting before first project")
	}
	if data := labPage(t, h, "/scouted-media?id="+id+"&preview=grid", 200); len(data) < 10 {
		t.Fatal("no preview")
	}
	labPage(t, h, "/scouted-media?id=unknown", 404)
	if r := workspacePost(h, "/scout-promote", url.Values{"csrf": {"token"}, "moment": {id}}); r.Code != 403 {
		t.Fatal("inspection promotion", r.Code)
	}
	content, e := labArtwork(0)
	if e != nil {
		t.Fatal(e)
	}
	if e = reader.saveScout(url.Values{"source": {"Real"}, "title": {"No"}, "notes": {"Check"}}, "hold.png", int64(len(content)), bytes.NewReader(content)); e == nil {
		t.Fatal("direct save allowed")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) || reader.owner != nil {
		t.Fatal("inspection wrote data or locked folder")
	}
	for _, bad := range []string{"index.json", id + ".txt", id + ".png/secret.png", id + ".png?other", id + ".mp4"} {
		row := rows[0]
		row["path"] = rawValue("media/scouting/" + bad)
		if _, ok := scoutPath(row); ok {
			t.Fatalf("accepted invalid scout path %q", bad)
		}
	}
	if err := atomicStoredBytes(s.root, scoutIndex, rawValue(rows)); err != nil {
		t.Fatal(err)
	}
	labPage(t, h, "/scouted-media?id="+id, 404)
}

func TestScoutFiltersAndPlacementLinks(t *testing.T) {
	s := testStore(t)
	rows := addScoutStills(t, s)
	p := createTestProject(t, s)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	moment := shotText(rows[0], "id")
	p, e := s.promoteScout(pid, sid, moment, documentRevision(p))
	if e != nil {
		t.Fatal(e)
	}
	aid := shotText(list(list(p, "shots")[0], "assets")[0], "id")
	other, e := s.Create("Another", "Other", "16:9")
	if e != nil {
		t.Fatal(e)
	}
	h := &workspaceHandler{store: s, csrf: "test"}
	query := func(id, state string) string {
		return labPage(t, h, pageURL(id, "scouting", "", "")+"&state="+url.QueryEscape(state)+"&page=9999999&type=Images", 200)
	}
	appears := func(id, state string) bool { return strings.Contains(query(id, state), "Climb to the pass") }
	if !appears(pid, "Used in this project") || appears(shotText(other, "id"), "Used in this project") || !appears(shotText(other, "id"), "Used anywhere") || appears(pid, "No active placements") || appears(pid, "Binned copies") {
		t.Fatal("wrong active placement filters")
	}
	if _, e = s.Bin(pid, sid, aid, "hold", false, documentRevision(p)); e != nil {
		t.Fatal(e)
	}
	if !appears(pid, "No active placements") || appears(pid, "Used anywhere") || !appears(pid, "Binned copies") {
		t.Fatal("wrong bin placement filters")
	}
	html := query(pid, "Binned copies")
	if !strings.Contains(html, "#take-"+sid+":"+aid) || !strings.Contains(html, "state=Binned&amp;") {
		t.Fatal("missing source link to exact binned copy")
	}
}
