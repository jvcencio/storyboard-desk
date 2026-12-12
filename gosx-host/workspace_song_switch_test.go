package main

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func switchValues(p ProjectDocument, slot int) url.Values {
	return url.Values{"csrf": {"switch"}, "view": {"music"}, "project": {shotText(p, "id")}, "slot": {strconv.Itoa(slot)}, "revision": {strconv.Itoa(documentRevision(p))}, "switch_key": {songSwitchKey(p, slot)}}
}
func TestSwitchSoundtrack(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	wav := fixtureWAV(25)
	if _, e := s.ImportMedia(id, "", "soundtrack", "Experiment.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", ""); e != nil {
		t.Fatal(e)
	}
	p, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	h := &workspaceHandler{store: s, csrf: "switch"}
	initial := storeHashes(t, s.path)
	v := switchValues(p, 1)
	test := func(route string, values url.Values, want int) {
		t.Helper()
		if r := workspacePost(h, route, values); r.Code != want {
			t.Fatalf("%s got %d want %d", route, r.Code, want)
		}
	}
	v.Set("slot", "2")
	test("/switch-song", v, 400)
	v.Set("slot", "1")
	test("/undo-song", v, 400)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e := h.changeSong(ctx, id, documentRevision(p), v, false); e == nil {
		t.Fatal("canceled verification succeeded")
	}
	s.lab = false
	test("/switch-song", v, 404)
	s.lab = true
	if !reflect.DeepEqual(initial, storeHashes(t, s.path)) {
		t.Fatal("invalid switch changed the project")
	}
	test("/switch-song", v, 303)
	test("/switch-song", v, 409)
	next, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	versions := songVersions(next)
	if len(versions) != 3 || versions[0].title() != "Current · Dawn first.wav" || len(versions[0].sections) != 3 || len(versions[0].cues) != 1 || shotText(versions[1].track, "original_name") != "Experiment.wav" || shotText(versions[2].track, "original_name") != "Dawn final.wav" {
		t.Fatal("recordings or timings mixed after switch")
	}
	if h.previousSong(next) == nil {
		t.Fatal("undo unavailable")
	}
	for _, k := range []string{"shots", "music_cues", "music_sections", "section_history", "lyrics"} {
		if !bytes.Equal(p[k], next[k]) {
			t.Fatal("switch edited " + k)
		}
	}
	test("/undo-song", switchValues(next, 1), 303)
	reverted, e := s.Load(id)
	if e != nil || h.previousSong(reverted) != nil || documentRevision(reverted) != documentRevision(p)+2 {
		t.Fatal("undo failed", e)
	}
	for _, k := range []string{"soundtrack", "soundtrack_history", "shots", "music_sections", "music_cues", "section_history", "lyrics"} {
		if !bytes.Equal(p[k], reverted[k]) {
			t.Fatal("undo changed " + k)
		}
	}
	final := storeHashes(t, s.path)
	delete(initial, filepath.Join(id, "project.json"))
	delete(final, filepath.Join(id, "project.json"))
	if !reflect.DeepEqual(initial, final) {
		t.Fatal("switch added or changed media files")
	}
	test("/switch-song", switchValues(reverted, 2), 303)
	newer, _ := s.Load(id)
	changed, e := s.UpdateProject(id, documentRevision(newer), ProjectDocument{"title": rawValue("After switch")})
	if e != nil || h.previousSong(changed) != nil {
		t.Fatal("undo persisted after new edit")
	}
	test("/undo-song", switchValues(newer, 2), 409)
}
func TestSwitchUnreadableSong(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := versionFixture(t, s, createTestProject(t, s))
	h := &workspaceHandler{store: s, csrf: "switch"}
	v := switchValues(p, 1)
	id := shotText(p, "id")
	for _, track := range []ProjectDocument{object(p, "soundtrack"), list(p, "soundtrack_history")[0]} {
		name := filepath.Join(s.path, id, shotText(track, "path"))
		data, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		data[len(data)-1] ^= 1
		if e = os.WriteFile(name, data, 0600); e != nil {
			t.Fatal(e)
		}
		before := storeHashes(t, s.path)
		r := workspacePost(h, "/switch-song", v)
		if r.Code != 400 || !strings.Contains(r.Body.String(), "Contents changed") || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
			t.Fatalf("accepted changed WAV, status %d", r.Code)
		}
		data[len(data)-1] ^= 1
		if e = os.WriteFile(name, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	html := labPage(t, &workspaceHandler{store: reader}, pageURL(id, "music", "", "")+"&switch=1&revision="+v.Get("revision"), 200)
	if strings.Contains(html, "Preview as current WAV") || strings.Contains(html, "/switch-song") {
		t.Fatal("offered to switch during inspection")
	}
}
