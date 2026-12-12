package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadinessSourceFiles(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	pid := shotText(p, "id")
	shots := list(p, "shots")
	original := list(shots[0], "assets")
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader, csrf: "test"}
	base := pageURL(pid, "readiness", "", "")
	require := func(mode string, want ...string) {
		t.Helper()
		html := labPage(t, h, base+mode, 200)
		for _, part := range want {
			if !strings.Contains(html, part) {
				t.Errorf("missing %q for %q", part, mode)
			}
		}
	}
	require("&check=hashes", "6 checked", "6 verified", "0 issues", "open=\"open\"")
	dupes := []ProjectDocument{shots[0], shots[0]}
	checker := workspacePage{store: reader, project: p, shots: dupes}
	if report := checker.checkFiles(context.Background(), true); report.checked != 3 || report.matched != 3 {
		t.Fatal("read identical source files twice")
	}
	dupes[1] = cloneDocument(shots[0])
	other := cloneDocument(original[0])
	other["sha256"] = rawValue("invalid")
	dupes[1]["assets"] = rawValue([]ProjectDocument{other})
	if report := checker.checkFiles(context.Background(), true); report.checked != 4 || report.matched != 3 || len(report.problems) != 1 {
		t.Fatal("missed conflicting checksums")
	}
	file := func(i int) string { return filepath.Join(s.path, pid, shotText(original[i], "path")) }
	originalBytes, e := os.ReadFile(file(0))
	if e != nil {
		t.Fatal(e)
	}
	originalBytes[0] ^= 1
	if e = os.WriteFile(file(0), originalBytes, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file(1), originalBytes[:16], 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(file(2), file(2)+".away"); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	require("&check=files", "6 checked", "2 issues", "Size changed", "Missing file", "4 files passed")
	require("&check=hashes", "6 checked", "3 issues", "3 verified", "Starter · Contents changed", "Size changed", "Missing file", "First light", "focus=", "Selected media affected on 1 shot.")
	if strings.Contains(labPage(t, h, base, 200), "Missing file") {
		t.Fatal("browsing triggered checks")
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:4444"+base+"&check=hashes", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	if strings.Contains(response.Body.String(), "3 verified") {
		t.Fatal("cross-site check")
	}
	w := workspacePage{store: reader, project: p, shots: shots}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if w.checkFiles(ctx, true).checked > 0 {
		t.Fatal("canceled check read media")
	}
	legacy := cloneDocument(original[0])
	delete(legacy, "sha256")
	if got := reader.checkSource(context.Background(), pid, legacy, make([]byte, 1024)); got != "No saved checksum" {
		t.Fatalf("legacy file %q", got)
	}
	legacy["path"] = rawValue("media/../project.json")
	if got := reader.checkSource(context.Background(), pid, legacy, nil); got != "Invalid source path" {
		t.Fatalf("unsafe path %q", got)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("source checks changed project files")
	}
}
