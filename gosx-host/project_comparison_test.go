package main

import (
	"bytes"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCompareStoredBoardsMusicAndSound(t *testing.T) {
	take := ProjectDocument{"id": rawValue("a"), "kind": rawValue("clip"), "duration_seconds": rawValue(5), "in_seconds": rawValue(0), "out_seconds": rawValue(4), "take": rawValue(1)}
	shot := ProjectDocument{"id": rawValue("s"), "title": rawValue("The pass"), "duration": rawValue(4), "scene": rawValue("South"), "selected_clip": take["id"], "assets": rawValue([]ProjectDocument{take})}
	entry := ProjectDocument{"id": rawValue("one"), "source_shot": shot["id"], "source_asset": take["id"], "out_seconds": rawValue(4), "source_duration_seconds": rawValue(5)}
	section := ProjectDocument{"id": rawValue("sec"), "track_sha256": rawValue("music"), "label": rawValue("Bridge"), "start_seconds": rawValue(0), "end_seconds": rawValue(4), "clips": rawValue([]ProjectDocument{entry})}
	orig := ProjectDocument{"music_video": rawValue(true), "soundtrack": rawValue(map[string]string{"sha256": "music"}), "shots": rawValue([]ProjectDocument{shot}), "music_sections": rawValue([]ProjectDocument{section})}
	snap := func(d ProjectDocument) projectSnapshot { return projectSnapshot{d, list(d, "shots")} }
	before := rawValue(orig)
	var out bytes.Buffer
	b := cloneDocument(orig)
	entry["out_seconds"] = rawValue(2)
	section["clips"] = rawValue([]ProjectDocument{entry})
	b["music_sections"] = rawValue([]ProjectDocument{section})
	take["in_seconds"], take["out_seconds"] = rawValue(1), rawValue(3)
	shot["assets"] = rawValue([]ProjectDocument{take})
	b["shots"] = rawValue([]ProjectDocument{shot})
	reportBoardChanges(&out, snap(orig), snap(b))
	for _, want := range []string{"clip take 1 range 0.000–4.000 → 1.000–3.000 s", "4.00 s available → 2.00 s short", "Section \"Bridge\"", "2.00 s gap", "5.00 s preferred"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q from %s", want, out.String())
		}
	}
	if !reflect.DeepEqual(before, rawValue(orig)) {
		t.Fatal("report changed baseline")
	}
	audio := ProjectDocument{"shots": orig["shots"], "audio_first": rawValue(true), "scene_audio_takes": rawValue([]map[string]string{{"id": "master", "scene": "South"}})}
	timing := timingForScene(audio, shot)
	audio["scene_audio_locks"] = rawValue(map[string]any{"South": map[string]string{"basis": timing.basis, "take": "master"}})
	updated := cloneDocument(audio)
	shot["dialogue"] = rawValue("New line")
	updated["shots"] = rawValue([]ProjectDocument{shot})
	out.Reset()
	reportBoardChanges(&out, snap(audio), snap(updated))
	if !strings.Contains(out.String(), "Scene \"South\" · audio lock lost") {
		t.Fatal(out.String())
	}
}

func TestTrialChangesOnlyUseBaseline(t *testing.T) {
	s := testStore(t)
	s.lab = true
	s.settings = &AppSettings{DataDir: s.path}
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	path := pageURL(id, "trial", "", "")
	labPage(t, &workspaceHandler{store: s}, path, 404)
	origin, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	trial, e := projectLab(origin, id, t.TempDir(), io.Discard)
	origin.Close()
	if e != nil {
		t.Fatal(e)
	}
	defer trial.Close()
	h := &workspaceHandler{store: trial, csrf: "token"}
	if body := labPage(t, h, path, 200); !strings.Contains(body, "No editorial changes") {
		t.Fatal("untouched trial has changes")
	}
	if _, e = s.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Later edit in original")}); e != nil {
		t.Fatal(e)
	}
	p, e = trial.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Trial <western>"), "duration": rawValue(5), "composition": rawValue("Closer")})
	if e != nil {
		t.Fatal(e)
	}
	other := createTestProject(t, trial)
	labPage(t, h, pageURL(shotText(other, "id"), "trial", "", ""), 404)
	if strings.Contains(labPage(t, h, pageURL(shotText(other, "id"), "board", "", ""), 200), "Review trial changes") {
		t.Fatal("baseline visible on wrong board")
	}
	sourceBefore, copyBefore := storeHashes(t, s.path), storeHashes(t, trial.path)
	brief := labPage(t, h, pageURL(id, "board", sid, ""), 200)
	if !strings.Contains(brief, "Compare opening brief · 3 fields") || !strings.Contains(brief, "Preview selected fields") || strings.Contains(brief, "Later edit in original") {
		t.Fatal("opening brief did not stay isolated")
	}
	for _, target := range []string{pageURL(id, "board", shotText(list(p, "shots")[1], "id"), ""), pageURL(shotText(other, "id"), "board", "", "")} {
		if strings.Contains(labPage(t, h, target, 200), "Compare opening brief") {
			t.Fatal("wrong shot or project saw opening brief")
		}
	}
	html := labPage(t, h, path, 200)
	download := "/download/trial?project=" + id + "&revision="
	report := labPage(t, h, download+strconv.Itoa(documentRevision(p)), 200)
	if !strings.Contains(html, "Download report") || !strings.Contains(report, "Runtime change · +2.00 s") || !strings.Contains(report, "starter approval lost") || strings.Contains(report, "Later edit in original") {
		t.Fatal("wrong trial report")
	}
	labPage(t, h, download+"0", 409)
	labPage(t, h, "/download/trial?project="+shotText(other, "id"), 404)
	labPage(t, &workspaceHandler{store: s}, download+"0", 404)
	for _, want := range []string{"Trial &lt;western&gt;", "3.00 → 5.00 s", "starter approval lost", "First light", "18.00 s", "20.00 s", "shot=" + sid, "#takes"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, "Later edit in original") || !reflect.DeepEqual(sourceBefore, storeHashes(t, s.path)) || !reflect.DeepEqual(copyBefore, storeHashes(t, trial.path)) {
		t.Fatal("trial compared against a live copy or wrote changes")
	}
}
