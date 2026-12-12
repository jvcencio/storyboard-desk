package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestReadinessRejectsFileReplacedDuringVerification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file may prevent a rename on Windows")
	}
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	a := list(list(p, "shots")[0], "assets")[0]
	file := filepath.Join(s.path, id, shotText(a, "path"))
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	swapped := false
	reason := s.checkSourceProgress(context.Background(), id, a, make([]byte, 256), func(n, total int64) {
		if swapped || n == 0 {
			return
		}
		if total != int64(len(data)) || n >= total {
			t.Fatal(n, total)
		}
		if e := os.Rename(file, file+".old"); e != nil {
			t.Fatal(e)
		}
		data[10] ^= 1
		if e := os.WriteFile(file, data, 0600); e != nil {
			t.Fatal(e)
		}
		swapped = true
	})
	if !swapped || reason != "File changed during verification" {
		t.Fatal(reason)
	}
}

func TestReadinessEvents(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	rev := documentRevision(p)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	stream := func(store *ProjectStore, site, mode string, code int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "http://127.0.0.1:4444/file-events?project="+id+"&revision="+strconv.Itoa(rev)+"&check="+mode, nil)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Sec-Fetch-Site", site)
		recorder := httptest.NewRecorder()
		(&workspaceHandler{store: store}).ServeHTTP(recorder, req)
		if recorder.Code != code {
			t.Fatal(recorder.Code, recorder.Body.String())
		}
		return recorder.Body.String()
	}
	before := storeHashes(t, s.path)
	html := labPage(t, &workspaceHandler{store: r}, pageURL(id, "readiness", "", ""), 200)
	if !strings.Contains(html, `data-dismiss-check="" hidden=""`) {
		t.Fatal("missing dismiss control")
	}
	for _, store := range []*ProjectStore{s, r} {
		got := stream(store, "same-origin", "hashes", 200)
		for _, part := range []string{"event: checking", "event: complete", "6 verified", "0 issues"} {
			if !strings.Contains(got, part) {
				t.Fatal(got)
			}
		}
		if strings.Contains(got, s.path) {
			t.Fatal("included absolute path")
		}
		stream(store, "cross-site", "hashes", 403)
		stream(store, "same-origin", "invalid", 403)
	}
	s.lab = false
	stream(s, "same-origin", "files", 404)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("checks changed files")
	}
	w := workspacePage{store: r, project: p, shots: list(p, "shots")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	report := w.scanFiles(ctx, true, func(i, total int, fraction float64, name string) {
		if fraction > 0 {
			cancel()
		}
	})
	if report.interrupted == "" || report.checked != 0 || report.matched != 0 {
		t.Fatal("published a canceled check", report)
	}
	changed := false
	report = w.scanFiles(context.Background(), true, func(i, total int, fraction float64, name string) {
		if changed || i < 1 {
			return
		}
		changed = true
		if _, e := s.UpdateProject(id, rev, ProjectDocument{"title": rawValue("A new revision")}); e != nil {
			t.Fatal(e)
		}
	})
	if !changed || report.interrupted == "" || report.matched != 0 {
		t.Fatal("published stale results", report)
	}
	got := stream(r, "same-origin", "files", 200)
	if strings.Contains(got, "event: complete") || !strings.Contains(got, "event: stopped") {
		t.Fatal("published a mixed revision", got)
	}
}

func TestReadinessAllAffectedSelections(t *testing.T) {
	a := ProjectDocument{"id": rawValue("x"), "path": rawValue("media/shot/a.png")}
	b := ProjectDocument{"id": rawValue("y"), "path": rawValue("media/shot/b.mp4")}
	c := ProjectDocument{"id": rawValue("z"), "path": rawValue("media/shot/z.mp4")}
	shots := []ProjectDocument{
		{"id": rawValue("one"), "assets": rawValue([]ProjectDocument{a, b, c}), "selected_keyframe": a["id"], "selected_clip": b["id"]},
		{"id": rawValue("two"), "assets": rawValue([]ProjectDocument{b, c}), "selected_clip": b["id"]},
		{"id": rawValue("three"), "assets": rawValue([]ProjectDocument{b, c}), "selected_clip": c["id"]},
	}
	got := selectedWarnings(shots, map[sourceID]string{sourceKey(a): "Contents changed", sourceKey(b): "Missing file"})
	if len(got) != 2 || got["one"] != "Starter · Contents changed · Clip · Missing file" || got["two"] != "Clip · Missing file" {
		t.Fatal(got)
	}
}
