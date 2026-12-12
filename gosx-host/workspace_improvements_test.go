package main

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestInspectionNoLockNoWrites(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	before := storeHashes(t, root)
	reader, err := openInspection(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader, csrf: "token"}
	for _, view := range []string{"board", "readiness", "episode", "scene-audio", "review", "library", "sections", "music", "exports", "scouting", "references", "overview"} {
		body := labPage(t, h, pageURL(id, view, "", ""), 200)
		if strings.Contains(body, `method="post"`) || !strings.Contains(body, "Read-only inspection") {
			t.Fatalf("editing controls on inspection %s", view)
		}
	}
	for _, view := range []string{"generate", "planning", "audition"} {
		labPage(t, h, pageURL(id, view, "", ""), 403)
	}
	for _, route := range []string{
		"/room/start", "/room/stop", "/mcp", "/blocking/poster", "/sketch/save", "/cicada-render",
		"/create", "/upload", "/scene-audio-mode", "/scene-audio-cuts", "/scene-audio-lock", "/scene-voice-price",
		"/section-edit", "/coverage-edit", "/section-undo", "/section-save", "/section-export", "/project", "/export",
		"/preview/save", "/draw", "/planning-send", "/cloud-submit", "/release-save", "/release-link", "/release-package",
		"/create-song", "/song-fit", "/switch-song", "/undo-song", "/review-cues", "/add-cues", "/edit-cue", "/music-cue",
		"/recording-copy", "/keep-project", "/match-import", "/plan-sections", "/preview/plan", "/plan",
		"/adjust-cut", "/undo-cut", "/place", "/clip-range", "/select", "/review-clip", "/bin", "/undo-take",
	} {
		if r := workspacePost(h, route, url.Values{"csrf": {"token"}, "project": {id}}); r.Code != 403 {
			t.Errorf("inspection accepted %s: %d", route, r.Code)
		}
	}
	if _, err = reader.Create("Unexpected", "New", "9:16"); err == nil {
		t.Fatal("inspection allowed project creation")
	}
	if _, err = reader.UpdateProject(id, 1, ProjectDocument{"title": rawValue("Unexpected")}); err == nil {
		t.Fatal("inspection allowed edit")
	}
	if reader.drawing != nil || reader.planner != nil || reader.cloud != nil || reader.owner != nil || !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("inspection initialized a writer or modified data")
	}
	if _, err = os.Lstat(filepath.Join(root, storageLockName)); !os.IsNotExist(err) {
		t.Fatal("inspection created a lock")
	}
	writer, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	p, err := writer.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writer.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("Saved by writer")}); err != nil {
		t.Fatal(err)
	}
	if body := labPage(t, h, "/", 200); !strings.Contains(body, "Saved by writer") {
		t.Fatal("saved revision not visible")
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	another, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	another.Close()
}

func TestLabIsolationAndChangePreview(t *testing.T) {
	s := testStore(t)
	if _, err := seedLab(s, false); err == nil {
		t.Fatal("lab cannot seed normal stores")
	}
	s.lab = true
	s.settings = &AppSettings{DataDir: s.path}
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	h := &workspaceHandler{store: s, csrf: "token"}
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	v := url.Values{"csrf": {"token"}, "project": {id}, "shot": {sid}, "revision": {strconv.Itoa(documentRevision(p))}}
	before := storeHashes(t, s.path)
	for _, view := range []string{"planning", "library", "generate", "scene-audio", "compare"} {
		body := labPage(t, h, pageURL(id, view, sid, "")+"&drawing=1", 200)
		for _, action := range []string{"/planning-send", "/draw", "/cloud-connect", "/cloud-prepare", "/passage-review", "/scene-voice-price"} {
			if strings.Contains(body, `action="`+action+`"`) {
				t.Errorf("%s exposed %s", view, action)
			}
		}
	}
	body := labPage(t, h, pageURL(id, "library", sid, "")+"&type=keyframe", 200)
	if !strings.Contains(body, `value="keyframe" selected="selected"`) || s.drawing != nil {
		t.Fatal("keyframe view or lab drawing isolation")
	}
	for _, path := range []string{"/room/start", "/room/stop", "/mcp", "/cloud-connect", "/cloud-submit", "/fal-connect", "/scene-voice-price", "/draw", "/planning-send", "/planning-check", "/passage-review"} {
		if r := workspacePost(h, path, v); r.Code != 403 {
			t.Fatalf("lab did not block %s", path)
		}
	}
	v.Set("look", "Night street <test>")
	r := workspacePost(h, "/preview/project", v)
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Starters needing approval again (3)") || !strings.Contains(r.Body.String(), "Night street &lt;test&gt;") {
		t.Fatalf("project preview %d: %.130s", r.Code, r.Body.String())
	}
	v.Del("look")
	v.Set("composition", "Close-up")
	r = workspacePost(h, "/preview/save", v)
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Starters needing approval again (1)") {
		t.Fatalf("shot preview %d", r.Code)
	}
	v.Set("plan", `{"look":"Winter"}`)
	r = workspacePost(h, "/preview/plan", v)
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Starters needing approval again (3)") {
		t.Fatalf("plan preview %d", r.Code)
	}
	v.Set("revision", "0")
	r = workspacePost(h, "/preview/save", v)
	if r.Code != 409 || !strings.Contains(r.Body.String(), "Close-up") {
		t.Fatal("stale preview did not preserve draft")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview persisted edits")
	}
	v.Set("revision", strconv.Itoa(documentRevision(p)))
	v.Del("plan")
	if r = workspacePost(h, "/save", v); r.Code != 303 {
		t.Fatalf("explicit save failed %d", r.Code)
	}
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shots := list(p, "shots")
	if imageApproved(p, shots[0]) || !imageApproved(p, shots[1]) || !imageApproved(p, shots[2]) {
		t.Fatal("saved result did not match preview")
	}
}

func TestScenePreviewPreservesLock(t *testing.T) {
	s := testStore(t)
	p := sceneAudioFixture(t, s)
	pid := shotText(p, "id")
	shots := list(p, "shots")
	sid := shotText(shots[0], "id")
	audio := fixtureWAV(6)
	p, err := s.importPerformance(pid, sid, "read.wav", int64(len(audio)), bytes.NewReader(audio), documentRevision(p), performanceImport{source: performanceSources[0]})
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.lockSceneAudio(pid, sid, shotText(list(p, "scene_audio_takes")[0], "id"), documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	h := &workspaceHandler{store: s, csrf: "token"}
	before := storeHashes(t, s.path)
	v := url.Values{"project": {pid}, "shot": {sid}, "csrf": {"token"}, "revision": {strconv.Itoa(documentRevision(p))}, "end_" + sid: {"3"}, "end_" + shotText(shots[1], "id"): {"5"}}
	r := workspacePost(h, "/preview/scene-audio-cuts", v)
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Scenes needing an audio lock again (1)") || !strings.Contains(r.Body.String(), "+1.00 s") {
		t.Fatalf("missing lock warning: %d", r.Code)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("scene lock or media changed")
	}
}

func TestPlaybackTimelineRevisitedScenes(t *testing.T) {
	var rows []ProjectDocument
	for i, name := range []string{"First", "Last", "First", "", "Last", "First", ""} {
		rows = append(rows, ProjectDocument{"scene": rawValue(name), "id": rawValue(strconv.Itoa(i)), "duration": rawValue(float64(i) + 1.25), "dialogue": rawValue("cue " + strconv.Itoa(i))})
	}
	p := ProjectDocument{"audio_first": rawValue(true), "shots": rawValue(rows)}
	locks := ProjectDocument{}
	var takes []ProjectDocument
	for _, r := range rows[:4] {
		scene := shotText(r, "scene")
		id := shotText(r, "id")
		takes = append(takes, ProjectDocument{"scene": r["scene"], "id": r["id"]})
		locks[scene] = rawValue(ProjectDocument{"take": rawValue(id), "basis": rawValue(timingForScene(p, r).basis)})
	}
	p["scene_audio_takes"], p["scene_audio_locks"] = rawValue(takes), rawValue(locks)
	for i := range 3 {
		if i == 1 {
			rows[2]["narration"] = rawValue("new dialogue")
			p["shots"] = rawValue(rows)
		}
		if i == 2 {
			p["scene_audio_takes"] = rawValue(takes[:1])
		}
		timeline := playbackForShots(p, rows)
		for _, r := range rows {
			expected := timingForScene(p, r)
			got := timeline[shotText(r, "id")]
			if got.start != expected.start || got.basis != expected.basis || !reflect.DeepEqual(got.take, lockedPerformance(p, r, expected)) {
				t.Fatalf("inconsistent timeline at shot %s, case %d", shotText(r, "id"), i)
			}
		}
	}
	p["music_video"] = rawValue(true)
	if playbackForShots(p, rows) != nil {
		t.Fatal("scene audio enabled for a music project")
	}
}

func TestReadinessSelectedMedia(t *testing.T) {
	for _, tc := range []struct{ assets, want string }{
		{`[{"kind":"clip","duration_seconds":8}]`, "No clip"},
		{`[{"id":"a","kind":"keyframe","duration_seconds":8}]`, "No clip"},
		{`[{"id":"a","kind":"clip","duration_seconds":8,"out_seconds":null}]`, "Check duration"},
		{`[{"id":"a","kind":"clip","duration_seconds":8,"out_seconds":9}]`, "Check range"},
		{`[{"id":"a","kind":"clip","duration_seconds":8,"in_seconds":-1}]`, "Check range"},
		{`[{"id":"a","kind":"clip","duration_seconds":8,"in_seconds":3.001}]`, "0.001 s short"},
		{`[{"id":"a","kind":"clip","duration_seconds":8,"out_seconds":4.99}]`, "0.01 s short"},
		{`[null,{"id":"a","kind":"clip","duration_seconds":8}]`, "8.00 s available"},
		{`[{"id":"b","id":"a","binned_at":false,"duration_seconds":6}]`, "6.00 s available"},
	} {
		s := ProjectDocument{"assets": []byte(tc.assets), "selected_clip": rawValue("a"), "duration": rawValue(5)}
		q := measureShot(s, nil, 0)
		if q.clip != tc.want || q.starter != "No starter" {
			t.Errorf("%s: got %s / %s", tc.assets, q.clip, q.starter)
		}
	}
}

func TestReadinessClipWithoutStarter(t *testing.T) {
	clip := ProjectDocument{"id": rawValue("v"), "kind": rawValue("clip"), "duration_seconds": rawValue(158.0 / 24)}
	shot := ProjectDocument{"selected_clip": clip["id"], "duration": rawValue(6.584), "assets": rawValue([]ProjectDocument{clip})}
	r := measureShot(shot, nil, 0)
	if r.short || r.rounding <= 0 || r.rounding >= .001 || !r.selected || r.approved || r.matches("starter") || r.starter != "No starter" {
		t.Fatalf("clip-only shot: %+v", r)
	}
	if !strings.Contains(pairTakeNote(nil, libraryTake{shot: shot, asset: clip}, true), "Covers this shot") {
		t.Fatal("take comparison disagrees with readiness")
	}
	shot["selected_keyframe"] = rawValue("k")
	if !measureShot(shot, nil, 0).matches("starter") {
		t.Fatal("broken starter selection hidden by a clip")
	}
	still := ProjectDocument{"id": rawValue("k"), "kind": rawValue("keyframe")}
	shot["assets"] = rawValue([]ProjectDocument{clip, still})
	if !measureShot(shot, nil, 0).matches("starter") {
		t.Fatal("pending starter approval hidden by a clip")
	}
	delete(shot, "selected_keyframe")
	delete(shot, "selected_clip")
	if !measureShot(shot, nil, 0).matches("starter") {
		t.Fatal("empty shot omitted")
	}
}

func TestReadinessMusicAndClipDurations(t *testing.T) {
	s := ProjectDocument{"title": rawValue("Clip"), "selected_clip": rawValue("a"), "duration": rawValue(5)}
	clip := ProjectDocument{"id": rawValue("a"), "kind": rawValue("clip"), "sha256": rawValue("v1"), "in_seconds": rawValue(2)}
	s["assets"] = rawValue([]ProjectDocument{clip})
	if q := measureShot(s, nil, 0); !q.unmeasured || q.short || !q.selected {
		t.Fatal("unknown duration misclassified")
	}
	clip["duration_seconds"] = rawValue(7)
	clip["out_seconds"] = rawValue(6)
	s["assets"] = rawValue([]ProjectDocument{clip})
	if q := measureShot(s, nil, 0); !q.short || q.clip != "1.00 s short" {
		t.Fatalf("trimmed footage: %+v", q)
	}
	rows := []ProjectDocument{{"source_shot": rawValue("1"), "source_asset": rawValue("a"), "source_sha256": rawValue("v1"), "in_seconds": rawValue(2), "out_seconds": rawValue(6)}, {"source_shot": rawValue("1"), "source_asset": rawValue("missing")}, {"include_in_handoff": rawValue(false)}}
	section := ProjectDocument{"coverage": rawValue(rows)}
	takes := map[[2]string]ProjectDocument{{"1", "a"}: clip}
	assets := func(key [2]string) ProjectDocument { return takes[key] }
	if seconds, excluded := preferredSeconds(section, assets); seconds != 4 || excluded != 1 {
		t.Fatalf("wrong coverage: %v, %d", seconds, excluded)
	}
	clip["sha256"] = rawValue("v2")
	if seconds, excluded := preferredSeconds(section, assets); seconds != 0 || excluded != 2 {
		t.Fatal("counted stale sources")
	}
	clip["binned_at"] = rawValue("today")
	s["assets"] = rawValue([]ProjectDocument{clip})
	if q := measureShot(s, nil, 0); q.selected || q.short {
		t.Fatal("binned take counted as available")
	}
}
