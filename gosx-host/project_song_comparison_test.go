package main

import (
	"bytes"
	"io"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func songTrialFixture(t *testing.T, s *ProjectStore) (*ProjectStore, ProjectDocument) {
	t.Helper()
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	trial, e := projectLab(reader, id, t.TempDir(), io.Discard)
	reader.Close()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { trial.Close() })
	p, e = trial.UpdateShot(id, shotText(list(p, "shots")[0], "id"), documentRevision(p), ProjectDocument{"duration": rawValue(4)})
	if e != nil {
		t.Fatal(e)
	}
	p, e = trial.MusicCue(id, documentRevision(p), "A private lyric", 9.5, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	p, e = trial.SplitSections(id, documentRevision(p), 18, 21, 3, "Ending", "outro")
	if e != nil {
		t.Fatal(e)
	}
	return trial, p
}

func TestTrialSongChanges(t *testing.T) {
	s := testStore(t)
	trial, p := songTrialFixture(t, s)
	id := shotText(p, "id")
	h := &workspaceHandler{store: trial, csrf: "test"}
	before, copyBefore := storeHashes(t, s.path), storeHashes(t, trial.path)
	report := func() string {
		return labPage(t, h, "/download/trial?project="+id+"&revision="+strconv.Itoa(documentRevision(p)), 200)
	}
	html := labPage(t, h, pageURL(id, "trial", "", ""), 200)
	if !strings.Contains(html, "Song cue changes · 4") || strings.Count(html, "#song-cues") != 4 {
		t.Fatal("expected four cue destinations")
	}
	text := report()
	for _, v := range []string{"Cue · 3.125 s · Shot 020 +0.000 s → Shot 010 +3.125 s", "Added cue · 9.50 s · Shot 020 +5.500 s", "After picture → Shot 030 +8.125 s", "18.00 s assigned · 3.00 s outside sections → 21.00 s assigned"} {
		if !strings.Contains(text, v) {
			t.Errorf("missing %q from %s", v, text)
		}
	}
	for _, v := range []string{"A private lyric", "First refrain", "Last chord", "Over the ridge"} {
		if strings.Contains(text, v) || strings.Contains(html, v) {
			t.Fatal("cue text exposed", v)
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) || !reflect.DeepEqual(copyBefore, storeHashes(t, trial.path)) {
		t.Fatal("comparison wrote to a store")
	}
	hash := shotText(object(p, "soundtrack"), "sha256")
	var edit, remove string
	for _, c := range list(p, "music_cues") {
		switch shotText(c, "label") {
		case "First refrain":
			edit = shotText(c, "id")
		case "Last chord":
			remove = shotText(c, "id")
		}
	}
	p, e := trial.editCue(t.Context(), id, documentRevision(p), url.Values{"track": {hash}, "cue": {edit}, "label": {"Edited lyric"}, "start_seconds": {"4"}, "end_seconds": {"4.125"}})
	if e != nil {
		t.Fatal(e)
	}
	p, e = trial.MusicCue(id, documentRevision(p), "", 0, nil, remove, true)
	if e != nil {
		t.Fatal(e)
	}
	text = report()
	if !strings.Contains(text, "Cue · 4.00 s – 4.125 s · was 3.125 s, label changed") || !strings.Contains(text, "Removed cue · 18.00 s · After picture") || strings.Contains(text, "Edited lyric") {
		t.Fatal(text)
	}
	wav := fixtureWAV(21)
	wav[97] ^= 1
	p, e = trial.ImportMedia(id, "", "soundtrack", "Dawn final.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if e != nil {
		t.Fatal(e)
	}
	text = report()
	if !strings.Contains(text, "recording changed, previous master in soundtrack history") || !strings.Contains(text, `"Dawn final.wav" · 21.00 s · 3 cues → "Dawn final.wav" · 21.00 s · 0 cues`) || strings.Contains(text, "Removed cue") || strings.Contains(text, "Added cue") {
		t.Fatal(text)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("changes escaped the trial")
	}
}
