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
