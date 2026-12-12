package main

import (
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestLabUndoTake(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	p, err = s.mutate(id, documentRevision(p), func(p ProjectDocument) error {
		return editShotDocument(p, sid, func(shot ProjectDocument) error {
			clip := ProjectDocument{"id": rawValue("abc000000001"), "kind": rawValue("clip"), "take": rawValue(1), "opaque": rawValue(map[string]int{"retained": 1})}
			shot["assets"] = rawValue(append(list(shot, "assets"), clip))
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &workspaceHandler{store: s, csrf: "lab"}
	media := storeHashes(t, filepath.Join(s.path, id, "media"))
	revision := func() int { return documentRevision(p) }
	refresh := func() {
		t.Helper()
		p, err = s.Load(id)
		if err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	shot := func() ProjectDocument { return list(p, "shots")[0] }
	take := func(i int) ProjectDocument { return list(shot(), "assets")[i] }
	post := func(action string, values url.Values, code int) {
		t.Helper()
		values.Set("project", id)
		values.Set("shot", sid)
		values.Set("csrf", "lab")
		values.Set("view", "library")
		values.Set("library_query", "scope=Whole+project&q=Study")
		if !values.Has("revision") {
			values.Set("revision", strconv.Itoa(revision()))
		}
		w := workspacePost(h, action, values)
		if w.Code != code {
			t.Fatalf("%s: got %d want %d, %.100s", action, w.Code, code, w.Body.String())
		}
		if code == 303 && !strings.Contains(w.Header().Get("Location"), "q=Study") {
			t.Fatal("lost filters")
		}
		refresh()
	}
	undo := func() {
		t.Helper()
		rev := revision()
		e := h.lastTake(id, rev)
		if e == nil {
			t.Fatal("no undo record")
		}
		post("/undo-take", url.Values{"edit": {e.key}}, 303)
		if revision() != rev+1 || h.lastTake(id, revision()) != nil {
			t.Fatal("undo failed to expire")
		}
	}
	prior := shot()
	first := shotText(take(0), "id")
	alternate := shotText(take(1), "id")
	post("/select", url.Values{"asset": {alternate}, "kind": {"keyframe"}, "approve": {"true"}}, 303)
	if !imageApproved(p, shot()) || shotText(shot(), "selected_keyframe") != alternate {
		t.Fatal("alternate selection")
	}
	if !strings.Contains(labPage(t, h, pageURL(id, "library", sid, ""), 200), "Undo selection") {
		t.Fatal("no undo in library")
	}
	undo()
	if !reflect.DeepEqual(shot(), prior) || !imageApproved(p, shot()) {
		t.Fatal("selection or approval not restored")
	}
	post("/bin", url.Values{"asset": {first}, "reason": {"Original reason"}}, 303)
	if imageApproved(p, shot()) || shotText(shot(), "selected_keyframe") != "" {
		t.Fatal("still selected")
	}
	undo()
	if !imageApproved(p, shot()) || len(list(take(0), "bin_history")) != 2 || shotText(take(0), "binned_at") != "" {
		t.Fatal("bin rollback did not preserve history")
	}
	post("/bin", url.Values{"asset": {alternate}, "reason": {"Extra"}}, 303)
	binned := shotText(take(1), "binned_at")
	post("/bin", url.Values{"asset": {alternate}, "restore": {"true"}}, 303)
	undo()
	if binned == "" || shotText(take(1), "binned_at") != binned || shotText(take(1), "bin_reason") != "Extra" || len(list(take(1), "bin_history")) != 3 {
		t.Fatal("undo restore")
	}
	clip := take(3)
	trim := func() url.Values {
		return url.Values{"asset": {"abc000000001"}, "measured": {"10"}, "start": {"0.375"}, "end": {"1.125"}}
	}
	post("/clip-range", trim(), 303)
	if number(take(3), "duration_seconds") != 10 || number(take(3), "in_seconds") != .375 {
		t.Fatal("trim")
	}
	undo()
	if !reflect.DeepEqual(clip, take(3)) {
		t.Fatal("added optional timing fields")
	}
	post("/review-clip", url.Values{"asset": {"abc000000001"}, "status": {"candidate"}, "note": {"Keep this idea"}}, 303)
	undo()
	if !reflect.DeepEqual(clip, take(3)) {
		t.Fatal("review not removed")
	}
	post("/clip-range", trim(), 303)
	pending := h.lastTake(id, revision())
	if pending == nil {
		t.Fatal("missing pending edit")
	}
	// Even at the same creative revision, refuse a different shot document.
	_, err = s.changeDocument(id, false, nil, func(p ProjectDocument) error {
		return editShotDocument(p, sid, func(s ProjectDocument) error { s["feedback"] = rawValue("A newer note"); return nil })
	})
	if err != nil {
		t.Fatal(err)
	}
	refresh()
	stable := storeHashes(t, s.path)
	post("/undo-take", url.Values{"edit": {pending.key}}, 409)
	post("/undo-take", url.Values{"edit": {"wrong"}}, 409)
	if !reflect.DeepEqual(stable, storeHashes(t, s.path)) {
		t.Fatal("stale undo changed files")
	}
	p, err = s.UpdateProject(id, revision(), ProjectDocument{"title": rawValue("Newer draft")})
	if err != nil {
		t.Fatal(err)
	}
	stable = storeHashes(t, s.path)
	post("/undo-take", url.Values{"edit": {pending.key}, "revision": {strconv.Itoa(pending.revision)}}, 409)
	if h.lastTake(id, revision()) != nil || shotText(p, "title") != "Newer draft" || !reflect.DeepEqual(stable, storeHashes(t, s.path)) || !reflect.DeepEqual(media, storeHashes(t, filepath.Join(s.path, id, "media"))) {
		t.Fatal("overwrote other work")
	}
	s.lab = false
	post("/undo-take", url.Values{"edit": {pending.key}}, 404)
}
