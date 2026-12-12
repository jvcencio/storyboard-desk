package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func takesWithPrompts(b *testing.B) (ProjectDocument, []ProjectDocument) {
	s, id := workspaceBoardFixture(b)
	p, err := s.Load(id)
	if err != nil {
		b.Fatal(err)
	}
	shots := list(p, "shots")
	prompt := rawValue(ProjectDocument{"prompt": rawValue(strings.Repeat("light on the water ", 100))})
	for _, shot := range shots {
		takes := list(shot, "assets")
		for _, a := range takes {
			a["prompt_snapshot"] = prompt
		}
		shot["assets"] = rawValue(takes)
	}
	return p, shots
}

func BenchmarkSongSources(b *testing.B) {
	_, shots := takesWithPrompts(b)
	for _, test := range []struct {
		name string
		n    int
	}{{"NoRanges", 0}, {"TwelveShots", 12}, {"EveryShot", len(shots)}} {
		var rows []ProjectDocument
		for _, shot := range shots[:test.n] {
			a := list(shot, "assets")[11]
			rows = append(rows, ProjectDocument{"source_shot": shot["id"], "source_asset": a["id"], "in_seconds": rawValue(1), "out_seconds": rawValue(2)})
		}
		section := ProjectDocument{"end_seconds": rawValue(len(rows)), "coverage": rawValue(rows), "clips": rawValue(rows)}
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				assets := indexSectionMedia(shots).assets
				seconds, n := preferredSeconds(section, assets)
				if m := measureAssembly(section, assets); m.gap != 0 || m.invalid != 0 || m.covered != seconds || int(seconds) != test.n || n != 0 {
					b.Fatal("incorrect source lookup", m, n, seconds)
				}
			}
		})
	}
}

func BenchmarkLibraryFilter(b *testing.B) {
	p, shots := takesWithPrompts(b)
	for _, tc := range []struct{ label, term string }{{"All", ""}, {"Search", "shot 199"}, {"Number", "#1990"}} {
		label, term := tc.label, tc.term
		b.Run(label, func(b *testing.B) {
			w := workspacePage{project: p, shots: shots, shot: shots[0], library: readLibraryQuery(nil)}
			w.library.scope, w.library.search = "Whole project", term
			b.ReportAllocs()
			for b.Loop() {
				rows, page, _ := w.libraryRows()
				if len(rows) < 12 || page != 1 || len(rows[0].asset["prompt_snapshot"]) == 0 {
					b.Fatal("wrong library page")
				}
			}
		})
	}
}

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
