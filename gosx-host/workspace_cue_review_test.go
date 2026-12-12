package main

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestReviewAndAddTimedCues(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	p, err := s.Load(id) // compare both saved documents in their on-disk formatting
	if err != nil {
		t.Fatal(err)
	}
	rev := documentRevision(p)
	track := object(p, "soundtrack")
	hash := shotText(track, "sha256")
	v := url.Values{"csrf": {"test"}, "project": {id}, "track": {hash}, "revision": {strconv.Itoa(rev)}}
	h := &workspaceHandler{store: s, csrf: "test"}
	before := storeHashes(t, s.path)
	check := func(path string, status int, want ...string) {
		t.Helper()
		r := workspacePost(h, path, v)
		if r.Code != status {
			t.Fatalf("%s got %d want %d", path, r.Code, status)
		}
		for _, text := range want {
			if !strings.Contains(r.Body.String(), text) {
				t.Errorf("missing %q", text)
			}
		}
		if status != 303 && !reflect.DeepEqual(before, storeHashes(t, s.path)) {
			t.Fatal("preview or failed attempt wrote files")
		}
	}
	const review, add = "/review-cues", "/add-cues"
	check(review, 404)
	check(add, 404)
	s.lab = true
	rows := "0 | Intro\r\n[00:03.125]Different text\r\n4.501 | New line 🎵\r\n6 | A new refrain\r\n9 | Second part\r\n20.999 | Coda"
	v.Set("timings", rows)
	plan, e := planCues(p, rev, hash, rows)
	if e != nil || plan.count != 3 {
		t.Fatal(plan, e)
	}
	check(review, 200, "3 new cues · 3 skipped", "Keep Cue · First refrain", "Keep Section · Part 02", "After picture", "New line 🎵", plan.key)
	check(add, 400, "Review new timings")
	v.Set("review", plan.key)
	check(add, 400, "Choose at least one new cue")
	v["include"] = []string{"4501", "3125"}
	check(add, 400, "Choose only new cues")
	v["include"] = []string{"4501", "6000", "20999"}
	v.Set("timings", strings.Replace(rows, "Coda", "Modified", 1))
	check(add, 400)
	for _, bad := range []string{"", "2 | a\n1 | b", "[00:21.00]Too late", "12 | " + strings.Repeat("雪", 101), "1 | bad\x00label"} {
		v.Set("timings", bad)
		check(review, 400)
		check(add, 400)
	}
	v.Set("timings", rows)
	v.Set("track", shotText(list(p, "soundtrack_history")[0], "sha256"))
	check(review, 400)
	check(add, 400)
	v.Set("track", hash)
	v.Set("revision", strconv.Itoa(rev-1))
	check(review, 409)
	check(add, 409)
	v.Set("revision", strconv.Itoa(rev))
	check(add, 303)
	after, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	if documentRevision(after) != rev+1 || len(list(after, "music_cues")) != len(list(p, "music_cues"))+3 {
		t.Fatal("not a single additive revision")
	}
	for _, name := range []string{"music_sections", "soundtrack", "soundtrack_history", "shots", "lyrics"} {
		if !reflect.DeepEqual(p[name], after[name]) {
			t.Fatal("changed", name)
		}
	}
	trackCues := list(after, "music_cues")
	for _, old := range list(p, "music_cues") {
		found := false
		for _, saved := range trackCues {
			if reflect.DeepEqual(old, saved) {
				found = true
			}
		}
		if !found {
			t.Fatal("old cue lost")
		}
	}
	last := -1.
	for _, c := range trackCues {
		if number(c, "seconds") < last {
			t.Fatal("unsorted")
		}
		last = number(c, "seconds")
	}
	before = storeHashes(t, s.path)
	check(add, 409)
	v.Set("revision", strconv.Itoa(rev+1))
	check(review, 200, "0 new cues · 6 skipped")
	check(add, 400)
}

func TestCueBatchChangedRecording(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	track := object(p, "soundtrack")
	rev := documentRevision(p)
	raw := "8.375 | Refrain"
	hash := shotText(track, "sha256")
	plan, e := planCues(p, rev, hash, raw)
	if e != nil {
		t.Fatal(e)
	}
	v := url.Values{"csrf": {"test"}, "project": {id}, "revision": {strconv.Itoa(rev)}, "timings": {raw}, "review": {plan.key}, "track": {hash}}
	v.Set("include", "8375")
	path := filepath.Join(s.path, id, shotText(track, "path"))
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	b[len(b)-1] ^= 1
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	r := workspacePost(&workspaceHandler{store: s, csrf: "test"}, "/add-cues", v)
	if r.Code != 400 || !strings.Contains(r.Body.String(), "Contents changed") || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("changed WAV was not protected", r.Code)
	}
}
