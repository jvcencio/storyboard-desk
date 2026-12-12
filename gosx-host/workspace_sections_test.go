package main

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func sectionBoard(t testing.TB) (*workspaceHandler, string) {
	t.Helper()
	store, pid := workspaceBoardFixture(t)
	p, e := store.Load(pid)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")[:30]
	p["shots"] = rawValue(shots)
	p["music_video"] = rawValue(true)
	p["soundtrack"] = rawValue(map[string]any{"sha256": "music", "duration_seconds": 120, "path": "media/song.wav"})
	var sections []ProjectDocument
	for i := range 12 {
		var ranges []ProjectDocument
		shot := shots[i]
		for j, clip := range list(shot, "assets")[:6] {
			ranges = append(ranges, ProjectDocument{"source_shot": shot["id"], "source_asset": clip["id"], "in_seconds": rawValue(0), "out_seconds": rawValue(1.5), "source_duration_seconds": rawValue(8), "id": rawValue(fmt.Sprintf("%012x", j+1))})
		}
		sections = append(sections, ProjectDocument{"id": rawValue(fmt.Sprintf("s%02d", i+1)), "label": rawValue(fmt.Sprintf("Part %02d", i+1)), "track_sha256": rawValue("music"), "start_seconds": rawValue(10 * i), "end_seconds": rawValue(10*i + 10), "clips": rawValue(ranges), "coverage": rawValue(ranges)})
	}
	p["music_sections"] = rawValue(sections)
	dir, e := projectDirectory(store.root, pid)
	if e != nil {
		t.Fatal(e)
	}
	if e = writeProjectDocument(dir, p); e != nil {
		t.Fatal(e)
	}
	dir.Close()
	store.settings = &AppSettings{DataDir: store.path}
	return &workspaceHandler{store: store, csrf: "token"}, pid
}

func BenchmarkSongSections(b *testing.B) {
	h, id := sectionBoard(b)
	url := pageURL(id, "sections", "", "")
	html := labPage(b, h, url, 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		labPage(b, h, url, 200)
	}
	b.ReportMetric(float64(len(html)), "HTML-bytes")
	b.ReportMetric(float64(strings.Count(html, "<video")), "videos")
}

func TestSectionsSelectedOnlyAndDraftRecovery(t *testing.T) {
	h, id := sectionBoard(t)
	before := storeHashes(t, h.store.path)
	html := labPage(t, h, pageURL(id, "sections", "", "")+"&section=s10", 200)
	for _, want := range []string{`id="section-s10"`, "Storyboard shot 010", "9.00 s in cut · 1.00 s gap", "View source take", "Part 12"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(html, "<video") != 13 || strings.Count(html, `preload="none"`) != 13 || strings.Count(html, `data-review-video=`) != 1 || strings.Contains(html, `id="section-s11"`) {
		t.Fatal("rendered other sections")
	}
	p, e := h.store.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	v := url.Values{"csrf": {"token"}, "project": {id}, "revision": {"0"}, "view": {"sections"}, "operation": {"update"}, "coverage": {"000000000001"}, "section": {"s10"}, "in_seconds": {"0.2"}, "out_seconds": {"1"}, "angle": {"Unique angle"}}
	res := workspacePost(h, "/coverage-edit", v)
	draft := res.Body.String()
	if res.Code != 409 || strings.Count(draft, "Unique angle") != 1 || strings.Count(draft, "data-rejected-draft=") != 1 || !strings.Contains(draft, `id="section-s10"`) {
		t.Fatalf("lost range draft, status %d fields %d forms %d", res.Code, strings.Count(draft, "Unique angle"), strings.Count(draft, "data-rejected-draft="))
	}
	html = labPage(t, h, pageURL(id, "readiness", "", ""), 200)
	if !strings.Contains(html, "section=s10#section-s10") || !strings.Contains(html, "Rough assembly · 9.00 s in cut · 1.00 s gap") {
		t.Fatal("missing action or timing in overview")
	}
	if !reflect.DeepEqual(before, storeHashes(t, h.store.path)) {
		t.Fatal("browsing or conflict changed a file")
	}
	v.Set("operation", "remove")
	v.Set("entry", "000000000001")
	v.Set("revision", strconv.Itoa(documentRevision(p)))
	res = workspacePost(h, "/section-edit", v)
	if res.Code != 303 || !strings.Contains(res.Header().Get("Location"), "section=s10#section-s10") {
		t.Fatalf("did not return to edited section %d %s", res.Code, res.Header().Get("Location"))
	}
	updated, e := h.store.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	for i, section := range list(updated, "music_sections") {
		n := 6
		if i == 9 {
			n = 5
		}
		if len(list(section, "clips")) != n || len(list(section, "coverage")) != 6 {
			t.Fatalf("edit affected wrong range %d", i)
		}
	}
}

func TestAssemblyGapInMiddle(t *testing.T) {
	good := ProjectDocument{"kind": rawValue("clip"), "duration_seconds": rawValue(6), "sha256": rawValue("v1")}
	linked := ProjectDocument{"kind": rawValue("clip"), "source_ref": rawValue(map[string]string{"shot_id": "s", "asset_id": "one"})}
	takes := map[[2]string]ProjectDocument{{"s", "one"}: good, {"s", "placement"}: linked}
	assets := func(key [2]string) ProjectDocument { return takes[key] }
	entry := func(id string, n float64) ProjectDocument {
		return ProjectDocument{"source_shot": rawValue("s"), "source_asset": rawValue(id), "source_sha256": rawValue("v1"), "out_seconds": rawValue(n)}
	}
	section := ProjectDocument{"start_seconds": rawValue(10), "end_seconds": rawValue(18), "clips": rawValue([]ProjectDocument{entry("placement", 3), entry("missing", 2), entry("one", 5)})}
	m := measureAssembly(section, assets)
	if m.covered != 6 || m.gap != 2 || m.over != 2 || m.invalid != 1 {
		t.Fatalf("lost original slot %+v", m)
	}
	good["sha256"] = rawValue("v2")
	if m = measureAssembly(section, assets); m.covered != 0 || m.gap != 8 || m.invalid != 3 {
		t.Fatalf("counted stale bytes %+v", m)
	}
	linked["source_ref"] = rawValue(map[string]string{"shot_id": "s", "asset_id": "placement"})
	if _, reason := rangeSource(entry("placement", 3), assets); reason != "Circular source link" {
		t.Fatal("missed source cycle")
	}
}

func TestSongTrackIsolation(t *testing.T) {
	stale := ProjectDocument{"id": rawValue("before"), "track_sha256": rawValue("old"), "label": rawValue("First master"), "end_seconds": rawValue(2)}
	current := ProjectDocument{"id": rawValue("now"), "track_sha256": rawValue("new"), "label": rawValue("New master"), "start_seconds": rawValue(1), "end_seconds": rawValue(1.003), "kind": rawValue("none")}
	w := workspacePage{view: "sections", sectionID: "before", project: ProjectDocument{"id": rawValue("music"), "music_video": rawValue(true), "soundtrack": rawValue(map[string]any{"sha256": "new", "duration_seconds": 5}), "music_sections": rawValue([]ProjectDocument{stale, current})}}
	if html := gosx.RenderHTML(w.sections()); !strings.Contains(html, "earlier soundtrack") || strings.Contains(html, "data-review-play") || strings.Contains(html, "/section-export") || strings.Contains(html, "/section-reel") {
		t.Fatal("earlier section offered preview or export")
	}
	if html := gosx.RenderHTML(w.collectForm(ProjectDocument{"id": rawValue("clip")})); strings.Contains(html, "First master") || strings.Count(html, "New master · 1.000–1.003 s") != 2 || strings.Contains(html, "· none") {
		t.Fatal("wrong options in collect form")
	}
	if html := gosx.RenderHTML(w.sectionProgress()); !strings.Contains(html, "Need 0.003 s") || !strings.Contains(html, "0.003 s gap") || !strings.Contains(html, "Review soundtrack") {
		t.Fatal("missing timing warning or gap smaller than 10 ms")
	}
}

func TestReviewLoadsOneSourceForLargeBoard(t *testing.T) {
	s, id := workspaceBoardFixture(t)
	s.settings = &AppSettings{DataDir: s.path}
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shot := shotText(list(p, "shots")[120], "id")
	h := &workspaceHandler{store: s, csrf: "test"}
	path := pageURL(id, "review", shot, "")
	before := storeHashes(t, s.path)
	html := labPage(t, h, path+"&start=here", 200)
	for what, want := range map[string]int{"<video": 1, "data-review-shot=": 240, "data-review-src=": 120, "data-review-poster=": 120, ` src="/media/`: 0, ` poster="/media/`: 0, `value="120" selected="selected"`: 1} {
		if got := strings.Count(html, what); got != want {
			t.Errorf("%s got %d, want %d", what, got, want)
		}
	}
	for _, u := range []string{path, pageURL(id, "review", "removed", "") + "&start=here"} {
		if !strings.Contains(labPage(t, h, u, 200), `value="0" selected="selected"`) {
			t.Fatal("default or stale link did not start at first shot")
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("review changed project files")
	}
}
