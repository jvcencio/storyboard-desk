package main

import (
	"net/http"
	"testing"

	"m31labs.dev/gosx/action"
)

func TestShotRecoveryIdentityAndScope(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := createTestProject(t, s)
	shot := list(p, "shots")[0]
	id, sid := shotText(p, "id"), shotText(shot, "id")
	p["revision"] = rawValue(4)
	v := map[string]string{"revision": "3", "project": id, "shot": sid}
	w := workspacePage{store: s, project: p, shot: shot, view: "board", submission: formFailure("/save", v, ErrRevision)}
	if !w.canReviewShot() {
		t.Fatal("missed a valid conflict")
	}
	for _, mutate := range []func(*workspacePage){
		func(w *workspacePage) { w.submission.Name = "/insert" },
		func(w *workspacePage) { w.submission.Status = http.StatusBadRequest },
		func(w *workspacePage) { w.submission = action.View{} },
		func(w *workspacePage) { w.shared = true },
		func(w *workspacePage) { w.store = nil },
		func(w *workspacePage) { w.shot = nil },
		func(w *workspacePage) { w.shot = ProjectDocument{"id": rawValue("fallback")} },
		func(w *workspacePage) { w.project = ProjectDocument{"id": rawValue("other"), "revision": rawValue(5)} },
	} {
		other := w
		mutate(&other)
		if other.canReviewShot() {
			t.Fatal("offered recovery for unrelated form, entity, mode, or status")
		}
	}
	for _, rev := range []string{"", "-1", "0", "4", "5", "bad"} {
		w.submission.Result.Values["revision"] = rev
		if w.canReviewShot() {
			t.Fatalf("allowed revision %q", rev)
		}
	}
}
