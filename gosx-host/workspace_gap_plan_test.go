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

func gapFixture(t *testing.T, s *ProjectStore) ProjectDocument {
	t.Helper()
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	for i, label := range []string{"Last chord", "Strings fade"} {
		var err error
		p, err = s.MusicCue(id, documentRevision(p), label, 19.125+float64(i), nil, "", false)
		if err != nil {
			t.Fatal(err)
		}
	}
	p, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestLabSongGapPlan(t *testing.T) {
	s := testStore(t)
	p := gapFixture(t, s)
	id, rev := shotText(p, "id"), documentRevision(p)
	key := gapKey(p, 0)
	plan, e := planSongGap(p, key, []string{"19125"})
	if e != nil || len(plan.selected) != 2 || len(plan.options) != 2 || plan.selected[1].Label != "Last chord 2" || plan.end(0) != 19.125 || plan.end(1) != 21 {
		t.Fatalf("unexpected sections %+v %v", plan.selected, e)
	}
	for _, marks := range [][]string{{"3125"}, {"18000"}, {"19125", "19125"}, {"21000"}, {"19200"}} {
		if _, err := planSongGap(p, key, marks); err == nil {
			t.Errorf("accepted invalid marks %v", marks)
		}
	}
	before := storeHashes(t, s.path)
	v := url.Values{"csrf": {"test"}, "project": {id}, "revision": {strconv.Itoa(rev)}, "view": {"sections"}, "gap": {key}, "marks": {"19125"}, "review": {plan.fingerprint}, "label0": {"Last chord"}, "label1": {"Hold the strings"}, "kind0": {"outro"}, "kind1": {"instrumental"}}
	h := &workspaceHandler{store: s, csrf: "test"}
	post := func(status int, want string) {
		t.Helper()
		r := workspacePost(h, "/plan-sections", v)
		if r.Code != status || !strings.Contains(r.Body.String(), want) {
			t.Fatalf("plan returned %d, wanted %d %s", r.Code, status, want)
		}
		if status != 303 && !reflect.DeepEqual(before, storeHashes(t, s.path)) {
			t.Fatal("rejected preview changed files")
		}
		if status == 303 && !strings.Contains(r.Header().Get("Location"), "#section-") {
			t.Fatal("missing destination")
		}
	}
	post(404, "")
	s.lab = true
	path := pageURL(id, "sections", "", "") + "&gap=" + key
	for _, entry := range []struct{ extra, want string }{{"", "Choose section starts"}, {"&preview=1", "Preview 1 new section"}, {"&preview=1&split=19125", "Preview 2 new sections"}} {
		html := labPage(t, h, path+entry.extra, 200)
		if !strings.Contains(html, entry.want) || strings.Contains(html, "First refrain") {
			t.Fatal("wrong preview", entry.want)
		}
	}
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if html := labPage(t, &workspaceHandler{store: r}, path, 200); strings.Contains(html, "gap-plan") || strings.Contains(html, "Plan sections") {
		t.Fatal("inspector offered edits")
	}
	v.Set("marks", "20125")
	post(400, "Preview these sections again")
	v.Set("marks", "19125")
	v.Set("label0", "part 01")
	post(400, `value="Hold the strings"`)
	v.Set("label0", "Last chord")
	v.Set("kind0", "not-a-tag")
	post(400, "valid tag")
	v.Set("kind0", "outro")
	f := filepath.Join(s.path, id, shotText(plan.track, "path"))
	wav, e := os.ReadFile(f)
	if e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		wav[100] ^= 1
		if e = os.WriteFile(f, wav, 0600); e != nil {
			t.Fatal(e)
		}
		before = storeHashes(t, s.path)
		if i == 0 {
			post(400, "Could not verify")
		}
	}
	post(303, "")
	fresh, e := s.Load(id)
	if e != nil || documentRevision(fresh) != rev+1 || measureSongSchedule(fresh).issues() != "" {
		t.Fatal("did not fill gap in one revision", e)
	}
	sections := list(fresh, "music_sections")
	if len(sections) != 7 || shotText(sections[6], "kind") != "instrumental" || number(sections[5], "end_seconds") != 19.125 || number(sections[6], "start_seconds") != 19.125 {
		t.Fatal("wrong section positions or tags")
	}
	for _, field := range []string{"shots", "music_cues", "soundtrack"} {
		if !reflect.DeepEqual(p[field], fresh[field]) {
			t.Fatal("modified", field)
		}
	}
	before = storeHashes(t, s.path)
	post(409, "No sections added")
	if _, e = s.UndoSection(id, rev+1); e != nil {
		t.Fatal(e)
	}
	fresh, e = s.Load(id)
	if e != nil || !reflect.DeepEqual(list(fresh, "music_sections"), list(p, "music_sections")) {
		t.Fatal("group undo did not restore sections", e)
	}
}

func TestPlanRetainsSubmillisecondBoundaries(t *testing.T) {
	s := testStore(t)
	p := gapFixture(t, s)
	hash := shotText(object(p, "soundtrack"), "sha256")
	for _, offset := range []float64{.0004, -.0004} {
		p["music_sections"] = rawValue([]songBounds{{hash, 0, 9 + offset}, {hash, 12 + offset, 21}})
		plan, e := planSongGap(p, gapKey(p, 0), nil)
		if e != nil || plan.selected[0].At != 9+offset || plan.end(0) != 12+offset {
			t.Fatal("rounded into or away from a saved section", e)
		}
	}
}
