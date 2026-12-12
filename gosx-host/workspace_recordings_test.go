package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func versionFixture(t *testing.T, s *ProjectStore, p ProjectDocument) ProjectDocument {
	t.Helper()
	id := shotText(p, "id")
	var e error
	importWAV := func(seconds int, name string) {
		t.Helper()
		wav := fixtureWAV(seconds)
		p, e = s.ImportMedia(id, "", "soundtrack", name, int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
		if e != nil {
			t.Fatal(e)
		}
	}
	importWAV(18, "Dawn first.wav")
	p, e = s.SplitSections(id, documentRevision(p), 0, 18, 6, "Verse", "verse")
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.MusicCue(id, documentRevision(p), "Over the ridge", 6, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	importWAV(21, "Dawn final.wav")
	p, e = s.MusicCue(id, documentRevision(p), "Crossing", 4.5, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func episodeFixture(t *testing.T, s *ProjectStore) ProjectDocument {
	t.Helper()
	p, e := s.CreateTemplate(ProjectDocument{"title": rawValue("Morning on the river"), "shots": rawValue([]ProjectDocument{
		{"title": rawValue("First light"), "scene": rawValue("Ridge"), "duration": rawValue(3.125), "purpose": rawValue("Establish the route at sunrise.")},
		{"title": rawValue("At the crossing"), "scene": rawValue("River"), "duration": rawValue(5.875), "narration": rawValue("A new route opens below us.")},
		{"title": rawValue("The far shore"), "scene": rawValue("Ridge"), "duration": rawValue(9), "sound": rawValue("Footsteps on gravel.")},
	})})
	if e != nil {
		t.Fatal(e)
	}
	p = versionFixture(t, s, p)
	id := shotText(p, "id")
	p, e = s.MusicCue(id, documentRevision(p), "First refrain", 3.125, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.MusicCue(id, documentRevision(p), "Last chord", 18, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.SplitSections(id, documentRevision(p), 0, 18, 9, "Part", "verse")
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestEpisodeMapPrecision(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "test"}
	page := labPage(t, h, pageURL(id, "episode", "", "River"), 200)
	for _, v := range []string{"010 · Ridge", "020 · River", "030 · Ridge", "3.125–9.00 s", "First refrain", "Last chord", "Part 02", "3.000 s of song after picture", "A new route opens", "Footsteps on gravel."} {
		if !strings.Contains(page, v) {
			t.Errorf("missing %q", v)
		}
	}
	if strings.Contains(page, "Over the ridge") || strings.Contains(page, "Dawn first.wav") || strings.Count(page, "<audio") != 1 {
		t.Fatal("mixed past and current song timings")
	}
	edited := cloneDocument(p)
	shots := list(p, "shots")
	shots[0]["duration"] = rawValue(3.126)
	edited["shots"] = rawValue(shots)
	if timingDelta(compareImpact(p, edited).Delta) != "+0.001 s" || timingDelta(compareImpact(edited, p).Delta) != "-0.001 s" {
		t.Fatal("lost millisecond difference")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("episode map changed files")
	}
}

func TestRecordingVersions(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := versionFixture(t, s, createTestProject(t, s))
	versions := songVersions(p)
	id := shotText(p, "id")
	if len(versions) != 2 || !versions[0].current || versions[1].current || versions[0].markers() != "4.500 | Crossing" || versions[1].markers() != "0.000 | Verse 01\n6.000 | Verse 02 / Over the ridge\n12.000 | Verse 03" {
		t.Fatal(versions)
	}
	before := storeHashes(t, s.path)
	path := pageURL(id, "music", "", "")
	html := labPage(t, &workspaceHandler{store: s, csrf: "test"}, path, 200)
	for _, part := range []string{"Before changing the song", "Current · Dawn final.wav · 1 cue · 0 sections", "Make this WAV the current song", "Earlier 1 · Dawn first.wav", "1 cue · 3 sections", "Over the ridge", "Compare recordings in Song auditions"} {
		if !strings.Contains(html, part) {
			t.Errorf("missing %q", part)
		}
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader, csrf: "inspect"}
	html = labPage(t, h, path, 200)
	if strings.Contains(html, "<form") || strings.Contains(html, "<textarea") || strings.Contains(html, "data-use-recording") || strings.Count(html, "preload=\"none\"") != 2 || !strings.Contains(html, "Verse 02") {
		t.Fatal("inspector offered editing or missed a recording")
	}
	labPage(t, h, pageURL(id, "audition", "", ""), 403)
	w := workspacePage{store: reader, project: p}
	if report := w.checkFiles(context.Background(), true); report.checked != 2 || report.matched != 2 {
		t.Fatal(report)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("view changed project files")
	}
	old := filepath.Join(s.path, id, shotText(versions[1].track, "path"))
	if e = os.WriteFile(old, []byte("damaged test file"), 0600); e != nil {
		t.Fatal(e)
	}
	if report := w.checkFiles(context.Background(), false); len(report.problems) != 1 || !strings.Contains(report.problems[0].name, "Earlier soundtrack 1 · Dawn first.wav") || report.problems[0].reason != "Size changed" {
		t.Fatal(report)
	}
}
