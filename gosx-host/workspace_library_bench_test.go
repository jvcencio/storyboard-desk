package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func BenchmarkImageLibrary(b *testing.B) {
	s, pid := workspaceBoardFixture(b)
	p, err := s.Load(pid)
	if err != nil {
		b.Fatal(err)
	}
	shots := list(p, "shots")
	for _, shot := range shots {
		a := list(shot, "assets")
		for _, image := range a {
			image["kind"] = rawValue("keyframe")
			image["path"] = image["poster_path"]
			delete(image, "poster_path")
			delete(image, "duration_seconds")
		}
		delete(shot, "selected_clip")
		shot["assets"] = rawValue(a)
	}
	p["shots"] = rawValue(shots)
	dir, err := projectDirectory(s.root, pid)
	if err != nil {
		b.Fatal(err)
	}
	if err = writeProjectDocument(dir, p); err != nil {
		b.Fatal(err)
	}
	dir.Close()
	s.settings = &AppSettings{DataDir: s.path}
	h := &workspaceHandler{store: s, csrf: "test"}
	path := pageURL(pid, "library", shotText(shots[0], "id"), "")
	initial := labPage(b, h, path, 200)
	if strings.Count(initial, "class=\"paper take-card\"") != 12 {
		b.Fatal("expected twelve detailed cards")
	}
	b.ReportAllocs()
	req := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, req)
		if rw.Code != 200 {
			b.Fatal(rw.Code)
		}
	}
	b.ReportMetric(float64(len(initial)), "HTML-bytes")
	b.ReportMetric(float64(strings.Count(initial, "<option")), "options")
}
