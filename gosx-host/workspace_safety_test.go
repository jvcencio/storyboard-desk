package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func labPage(t testing.TB, h *workspaceHandler, path string, code int) string {
	t.Helper()
	r := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s: got %d, want %d: %.180s", path, w.Code, code, w.Body.String())
	}
	return w.Body.String()
}

func storeHashes(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() == storageLockName || filepath.ToSlash(path) == filepath.ToSlash(filepath.Join(root, "cloud", "worker.lock")) {
			return nil
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		key, e := filepath.Rel(root, path)
		files[key] = sha256.Sum256(b)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestWorkspaceBrowseDoesNotRecoverOtherProjects(t *testing.T) {
	s := testStore(t)
	s.settings = &AppSettings{DataDir: s.path}
	h := &workspaceHandler{store: s, csrf: "token"}
	a := shotText(createTestProject(t, s), "id")
	b := shotText(createTestProject(t, s), "id")
	planningMust(t, s.editPlanning(b, false, func(_ ProjectDocument, l *songPlanning) error {
		l.Allowance = 5000000
		l.Jobs = []planningJob{{ID: "abcabc123123", Project: b, Status: "running", Reserved: 320000}}
		return nil
	}))
	for _, j := range []struct{ pid, path, status string }{{b, "jobs/aaabbbccc111.json", "running"}, {"", "cloud/jobs/aaabbbccc111.json", "submitting"}} {
		planningMust(t, s.writeAuxJSON(j.pid, j.path, ProjectDocument{"id": rawValue("aaabbbccc111"), "project_id": rawValue(b), "status": rawValue(j.status), "reserved_usd": rawValue(.8)}))
	}
	before := storeHashes(t, s.path)
	for _, id := range []string{a, b} {
		for _, view := range []string{"board", "planning", "library", "generate", "scene-audio", "compare", "review", "exports", "readiness"} {
			labPage(t, h, pageURL(id, view, "", ""), 200)
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("GET changed saved files")
	}
	if !s.cloud.pendingRecovery["aaabbbccc111"] || shotText(s.cloud.jobs["aaabbbccc111"], "status") != "unknown" || s.cloud.spent(b) != .8 {
		t.Fatal("interrupted request no longer held for reconciliation")
	}
	planningMust(t, s.planner.recoverProject(a))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("recovery for A modified another project")
	}
	planningMust(t, s.cloud.Allowance(a, 2))
	key := filepath.FromSlash("cloud/jobs/aaabbbccc111.json")
	if before[key] != storeHashes(t, s.path)[key] {
		t.Fatal("editing allowance A modified the receipt of B")
	}
	planningMust(t, s.cloud.Allowance(b, 2))
	if before[key] == storeHashes(t, s.path)[key] || s.cloud.pendingRecovery["aaabbbccc111"] {
		t.Fatal("explicit recovery for B did not persist")
	}
}

func TestWorkspaceSkipsBrokenSiblingAndRefreshesSidebar(t *testing.T) {
	s := testStore(t)
	s.settings = &AppSettings{DataDir: s.path}
	h := &workspaceHandler{store: s, csrf: "token"}
	a := shotText(createTestProject(t, s), "id")
	b := shotText(createTestProject(t, s), "id")
	path := pageURL(a, "board", "", "")
	labPage(t, h, path, 200)
	if _, err := s.UpdateProject(b, 1, ProjectDocument{"title": rawValue("Renamed sibling")}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(labPage(t, h, path, 200), "Renamed sibling") {
		t.Fatal("stale sidebar after edit")
	}
	file := filepath.Join(s.path, b, "project.json")
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"board", "library", "planning", "scouting"} {
		html := labPage(t, h, pageURL(a, view, "", ""), 200)
		if !strings.Contains(html, "Unavailable projects (1)") || strings.Contains(html, "Renamed sibling") {
			t.Fatalf("missing warning or cached broken sibling on %s", view)
		}
	}
	labPage(t, h, pageURL(b, "board", "", ""), 404)
	if _, err = s.List(); err == nil {
		t.Fatal("strict store accepted bad data")
	}
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(labPage(t, h, path, 200), "Renamed sibling") {
		t.Fatal("restored sibling still missing")
	}
}

func TestLibraryBoundedAndReadOnly(t *testing.T) {
	s, id := workspaceBoardFixture(t)
	s.settings = &AppSettings{DataDir: s.path}
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shots := list(p, "shots")[:100]
	for _, shot := range shots {
		shot["assets"] = rawValue(list(shot, "assets")[2:])
	}
	p["shots"] = rawValue(shots)
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = writeProjectDocument(dir, p); err != nil {
		t.Fatal(err)
	}
	dir.Close()
	h := &workspaceHandler{store: s, csrf: "benchmark"}
	shot := shotText(shots[0], "id")
	path := pageURL(id, "library", shot, "")
	before := storeHashes(t, s.path)
	html := labPage(t, h, path, 200)
	t.Logf("100 shots × 10 clips: %d bytes, %d videos, %d options, %d forms", len(html), strings.Count(html, "<video"), strings.Count(html, "<option"), strings.Count(html, "<form"))
	if strings.Count(html, "<video") != 10 || strings.Count(html, "preload=\"none\"") != 10 || len(html) > 400000 {
		t.Fatal("import destination no longer scopes the library")
	}
	if strings.Contains(html, `name="input_image"`) || !strings.Contains(html, "drawing=1") {
		t.Fatal("loaded drawing options on the initial library page")
	}
	if !strings.Contains(labPage(t, h, path+"&drawing=1", 200), `name="input_image"`) {
		t.Fatal("missing optional drawing controls")
	}
	html = labPage(t, h, path+"&scope=Whole+project&layout=sheet&type=clip", 200)
	if strings.Contains(html, "<video") || strings.Count(html, "class=\"open-take\"") != contactSheetSize {
		t.Fatal("sheet should only load thumbnails")
	}
	html = labPage(t, h, path+"&scope=Whole+project&focus="+url.QueryEscape(shotText(shots[99], "id")+":000000000003"), 200)
	if !strings.Contains(html, "997–1000 of 1000 takes") {
		t.Fatal("could not jump directly to a take on the final page")
	}
	html = labPage(t, h, path+"&scope=Whole+project&page=999999999999999999999", 200)
	if !strings.Contains(html, "997–1000 of 1000 takes") || strings.Count(html, "<video") != 4 {
		t.Fatal("invalid last page")
	}
	html = labPage(t, h, path+"&scope=This+scene&state=Selected", 200)
	if strings.Count(html, "<video") != 10 {
		t.Fatal("expected 10 selected clips in scene")
	}
	first := shot + ":00000000000c"
	second := shotText(shots[5], "id") + ":00000000000c"
	html = labPage(t, h, path+"&scope=Whole+project&q=SHOT+006&pin="+url.QueryEscape(first)+"&pair="+url.QueryEscape(second), 200)
	if !strings.Contains(html, "Compare takes") || strings.Count(html, "<video") != 12 {
		t.Fatal("comparison or search did not respect shot identity")
	}
	last := shotText(shots[99], "id")
	q := url.Values{"scope": {"Whole project"}, "pin": {first}, "type": {"clip"}, "project": {"ignore-this"}, "page": {"84"}}
	v := url.Values{"csrf": {"benchmark"}, "project": {id}, "shot": {last}, "asset": {"000000000003"}, "target": {shot}, "view": {"library"}, "library_query": {q.Encode()}, "browse_shot": {shot}, "browse_provider": {"flow"}, "revision": {"0"}, "start": {"0.75"}, "end": {"1.8"}, "measured": {"8"}}
	checkRejected := func(endpoint, field string) {
		t.Helper()
		r := workspacePost(h, endpoint, v)
		html := r.Body.String()
		if r.Code != 409 || !strings.Contains(html, "997–1000 of 1000 takes") || !strings.Contains(html, "Pinned ·") || !strings.Contains(html, "<details open=\"open\">") || strings.Count(html, "data-rejected-draft=") != 1 || strings.Count(html, field) != 1 {
			t.Fatalf("%s status %d lastPage %v pin %v disclosure %v drafts %d values %d", endpoint, r.Code, strings.Contains(html, "997–1000 of 1000 takes"), strings.Contains(html, "Pinned ·"), strings.Contains(html, "<details open=\"open\">"), strings.Count(html, "data-rejected-draft="), strings.Count(html, field))
		}
	}
	checkRejected("/place", `name="start" value="0.75"`)
	v.Set("note", "Draft for this shot only")
	v.Set("status", "candidate")
	checkRejected("/review-clip", "Draft for this shot only")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("browsing or stale edits changed media or selections")
	}
	v.Set("revision", strconv.Itoa(documentRevision(p)))
	res := workspacePost(h, "/review-clip", v)
	target, err := res.Result().Location()
	if err != nil || res.Code != 303 || target.Query().Get("project") != id || target.Query().Get("pin") != first || target.Query().Get("shot") != shot || target.Query().Get("provider") != "flow" || target.Query().Get("page") != "84" {
		t.Fatalf("lost library state %v %d %v", target, res.Code, err)
	}
	after, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	rows := list(after, "shots")
	if shotText(object(list(rows[99], "assets")[0], "editorial_review"), "note") != "Draft for this shot only" || object(list(rows[0], "assets")[0], "editorial_review") != nil {
		t.Fatal("the edit did not stay on the requested shot")
	}
}

func BenchmarkWorkspaceTenBoards(b *testing.B) {
	benchmarkWorkspaceTenBoards(b, false, "board")
}

func BenchmarkWorkspaceTenBoardsCold(b *testing.B) {
	benchmarkWorkspaceTenBoards(b, true, "board")
}

func BenchmarkOverviewTenBoards(b *testing.B) {
	benchmarkWorkspaceTenBoards(b, false, "overview")
}

func benchmarkWorkspaceTenBoards(b *testing.B, cold bool, view string) {
	s, id := workspaceBoardFixture(b)
	other, err := s.Load(id)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 9; i++ {
		newID := fmt.Sprintf("%012x", i+1)
		if err = s.root.Mkdir(newID, 0700); err != nil {
			b.Fatal(err)
		}
		other["id"] = rawValue(newID)
		dir, e := projectDirectory(s.root, newID)
		if e != nil {
			b.Fatal(e)
		}
		e = writeProjectDocument(dir, other)
		dir.Close()
		if e != nil {
			b.Fatal(e)
		}
	}
	h := &workspaceHandler{store: s, csrf: "benchmark"}
	s.lab = view == "overview"
	path := pageURL(id, view, "", "")
	r := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
	labPage(b, h, path, 200)
	w := benchmarkResponseWriter{header: httptest.NewRecorder().Header()}
	b.ReportAllocs()
	for b.Loop() {
		if cold {
			s.sidebar = nil
		}
		clear(w.header)
		h.ServeHTTP(w, r)
	}
}
