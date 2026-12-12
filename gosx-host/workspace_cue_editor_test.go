package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func manySongCues(t testing.TB) (*workspaceHandler, string) {
	s, e := OpenProjectStore(t.TempDir(), false)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	s.lab = true
	p, e := s.Create("River song", "New song", "16:9")
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	_, e = s.mutate(id, documentRevision(p), func(p ProjectDocument) error {
		p["music_video"] = rawValue(true)
		p["soundtrack"] = rawValue(map[string]any{"sha256": "music", "duration_seconds": 600, "path": "media/song.wav", "original_name": "River song.wav"})
		var cues []ProjectDocument
		for i := range 500 {
			cues = append(cues, ProjectDocument{"id": rawValue(fmt.Sprintf("cue%09d", i)), "track_sha256": rawValue("music"), "seconds": rawValue(float64(i) + .025), "label": rawValue(fmt.Sprintf("The crossing %03d", i))})
		}
		p["music_cues"] = rawValue(cues)
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return &workspaceHandler{store: s, csrf: "test"}, id
}

func BenchmarkSongCues(b *testing.B) {
	h, id := manySongCues(b)
	url := pageURL(id, "music", "", "")
	html := labPage(b, h, url, 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		labPage(b, h, url, 200)
	}
	b.ReportMetric(float64(len(html)), "HTML-bytes")
	b.ReportMetric(float64(strings.Count(html, "<form")), "forms")
}

func TestCueEditorBounded(t *testing.T) {
	h, id := manySongCues(t)
	before := storeHashes(t, h.store.path)
	text := labPage(t, h, pageURL(id, "music", "", ""), 200)
	if n := strings.Count(text, "<form"); n > 8 || !strings.Contains(text, "The crossing 499") || !strings.Contains(text, "500 cues") {
		t.Fatal("large cue list", n)
	}
	if !reflect.DeepEqual(before, storeHashes(t, h.store.path)) {
		t.Fatal("GET changed the project")
	}
}

func TestCueEditorOnlyChangesOneLabCue(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	track := object(p, "soundtrack")
	hash := shotText(track, "sha256")
	var cue, old string
	p, e := s.mutate(id, documentRevision(p), func(doc ProjectDocument) error {
		cues := list(doc, "music_cues")
		for _, c := range cues {
			if shotText(c, "label") == "First refrain" {
				cue = shotText(c, "id")
				c["legacy_note"] = rawValue("Keep this")
			}
			if shotText(c, "track_sha256") != hash {
				old = shotText(c, "id")
			}
		}
		doc["music_cues"] = rawValue(cues)
		return nil
	})
	if e != nil || cue == "" || old == "" {
		t.Fatal(e)
	}
	h := &workspaceHandler{store: s, csrf: "test"}
	rev := documentRevision(p)
	v := url.Values{"csrf": {"test"}, "project": {id}, "revision": {strconv.Itoa(rev)}, "track": {hash}, "view": {"music"}, "label": {"Over the crossing"}, "cue": {cue}, "start_seconds": {"8.375"}, "end_seconds": {"9.502"}}
	before := storeHashes(t, s.path)
	post := func(status int, want string) {
		t.Helper()
		r := workspacePost(h, "/edit-cue", v)
		if r.Code != status || !strings.Contains(r.Body.String(), want) {
			t.Fatalf("cue response %d (wanted %d %q)", r.Code, status, want)
		}
		if status != 303 && !reflect.DeepEqual(before, storeHashes(t, s.path)) {
			t.Fatal("failed edit wrote files")
		}
	}
	post(404, "")
	s.lab = true
	v.Set("cue", old)
	post(400, "unavailable on the current recording")
	v.Set("cue", cue)
	v.Set("end_seconds", "7")
	post(400, `value="Over the crossing"`)
	v.Set("end_seconds", "8.3751")
	post(400, "at least one millisecond")
	v.Set("end_seconds", "9.502")
	post(303, "")
	fresh, e := s.Load(id)
	if e != nil || documentRevision(fresh) != rev+1 {
		t.Fatal(e)
	}
	cues := list(fresh, "music_cues")
	got := currentCue(cues, hash, cue)
	if len(cues) != 4 || shotText(got, "legacy_note") != "Keep this" || shotText(got, "label") != "Over the crossing" || number(got, "seconds") != 8.375 || number(got, "end_seconds") != 9.502 || shotText(cues[2], "id") != cue {
		t.Fatal("cue lost identity, order or timing")
	}
	before = storeHashes(t, s.path)
	post(409, `data-rejected-draft="true"`)
	v.Set("revision", strconv.Itoa(rev+1))
	v.Set("end_seconds", "")
	post(303, "")
	fresh, e = s.Load(id)
	if e != nil || currentCue(list(fresh, "music_cues"), hash, cue)["end_seconds"] != nil {
		t.Fatal("failed to clear end", e)
	}
	path := filepath.Join(s.path, id, shotText(track, "path"))
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	b[120] ^= 1
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	before = storeHashes(t, s.path)
	v.Set("revision", strconv.Itoa(rev+2))
	post(400, "could not verify the current WAV")
}
