package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"m31labs.dev/gosx/crdt"
)

func TestRoomCRDTTracksOrderBriefFieldsAndChangeGroups(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	id := shotText(project, "id")
	shots := list(project, "shots")
	firstID := shotText(shots[0], "id")

	mirror, err := newRoomBoardCRDT(project)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := mirror.Summary(0, true)
	if err != nil {
		t.Fatal(err)
	}
	if initial.ProjectID != id || initial.Revision != 1 || initial.ChangeCount != 1 {
		t.Fatalf("unexpected initial CRDT summary: %+v", initial)
	}
	if !slices.Equal(initial.ShotOrder, []string{firstID}) {
		t.Fatalf("initial shot order = %v, want [%s]", initial.ShotOrder, firstID)
	}
	if initial.SnapshotBytes == 0 || initial.SnapshotB64 == "" {
		t.Fatal("expected binary CRDT snapshot when snapshot=1")
	}
	rawSnap, err := base64.StdEncoding.DecodeString(initial.SnapshotB64)
	if err != nil {
		t.Fatalf("invalid snapshot base64: %v", err)
	}
	loadedDoc, err := crdt.Load(rawSnap)
	if err != nil {
		t.Fatalf("crdt.Load failed on room snapshot: %v", err)
	}
	if v, _, ok := loadedDoc.Lookup(crdt.Root, "project_id"); !ok || v.Str != id {
		t.Fatalf("loaded CRDT snapshot lost project_id: %+v ok=%v", v, ok)
	}

	// No-op sync produces no duplicate commit.
	if _, committed, err := mirror.SyncProject(project, "host", "noop"); err != nil || committed {
		t.Fatalf("no-op sync committed=%v err=%v", committed, err)
	}

	// Update all seven brief fields and verify ChangeGroupID + mirrored values.
	project, err = store.UpdateShot(id, firstID, 1, ProjectDocument{
		"title":       rawValue("Opening crane"),
		"purpose":     rawValue("Reveal the empty station"),
		"scene":       rawValue("01 · Arrival"),
		"duration":    rawValue(6.5),
		"composition": rawValue("Wide high-angle platform frame"),
		"action":      rawValue("Mara steps into the sodium light"),
		"camera":      rawValue("Slow 35mm crane descent"),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, committed, err := mirror.SyncProject(project, "host", "Host brief edit")
	if err != nil || !committed {
		t.Fatalf("SyncProject failed: committed=%v err=%v", committed, err)
	}
	if !strings.HasPrefix(rec.ChangeGroupID, "host:rev-2:") {
		t.Fatalf("unexpected ChangeGroupID %q", rec.ChangeGroupID)
	}
	if !slices.Equal(rec.ChangedShots, []string{firstID}) {
		t.Fatalf("changed shots = %v, want [%s]", rec.ChangedShots, firstID)
	}

	// Insert and reorder shots to verify shot_order list tracking.
	project, err = store.Insert(id, firstID, "after", 2)
	if err != nil {
		t.Fatal(err)
	}
	shots = list(project, "shots")
	secondID := shotText(shots[1], "id")
	project, err = store.Reorder(id, 3, []string{secondID, firstID})
	if err != nil {
		t.Fatal(err)
	}
	if _, committed, err := mirror.SyncProject(project, "peer-alpha", "Reorder shots"); err != nil || !committed {
		t.Fatalf("reorder sync failed: committed=%v err=%v", committed, err)
	}

	// Incremental summary with since=1 returns only changes after initial seed.
	inc, err := mirror.Summary(1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc.History) != 2 {
		t.Fatalf("incremental history len = %d, want 2", len(inc.History))
	}
	if inc.History[0].Author != "host" || inc.History[1].Author != "peer-alpha" {
		t.Fatalf("history authors = [%s, %s]", inc.History[0].Author, inc.History[1].Author)
	}
	if !slices.Equal(inc.ShotOrder, []string{secondID, firstID}) {
		t.Fatalf("reordered shot_order = %v, want [%s %s]", inc.ShotOrder, secondID, firstID)
	}
	got := inc.Shots[firstID]
	if got.Title != "Opening crane" || got.Purpose != "Reveal the empty station" ||
		got.Scene != "01 · Arrival" || got.Duration != 6.5 ||
		got.Composition != "Wide high-angle platform frame" ||
		got.Action != "Mara steps into the sodium light" ||
		got.Camera != "Slow 35mm crane descent" {
		t.Fatalf("mirrored brief fields mismatch: %+v", got)
	}
}

func TestRoomCRDTMultiPeerConflictFreeSync(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	shots := list(project, "shots")
	sid := shotText(shots[0], "id")

	mirror, err := newRoomBoardCRDT(project)
	if err != nil {
		t.Fatal(err)
	}
	peerDoc, err := mirror.Fork()
	if err != nil {
		t.Fatal(err)
	}

	// Host edits camera while peer concurrently edits action on the same shot.
	project, err = store.UpdateShot(shotText(project, "id"), sid, 1, ProjectDocument{
		"camera": rawValue("Locked 50mm tripod"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mirror.SyncProject(project, "host", "Host camera note"); err != nil {
		t.Fatal(err)
	}

	_, shotsMapObj, ok := peerDoc.Lookup(crdt.Root, "shots")
	if !ok {
		t.Fatal("peer fork missing shots map")
	}
	_, shotObj, ok := peerDoc.Lookup(shotsMapObj, crdt.Prop(sid))
	if !ok {
		t.Fatal("peer fork missing shot object")
	}
	if err := peerDoc.Put(shotObj, "action", crdt.StringValue("Character glances toward the exit")); err != nil {
		t.Fatal(err)
	}
	if _, err := peerDoc.CommitWithGroup("Peer action edit", "peer-remote:1"); err != nil {
		t.Fatal(err)
	}

	if err := mirror.SyncWith(peerDoc); err != nil {
		t.Fatalf("SyncWith failed: %v", err)
	}

	summary, err := mirror.Summary(0, false)
	if err != nil {
		t.Fatal(err)
	}
	row := summary.Shots[sid]
	if row.Camera != "Locked 50mm tripod" || row.Action != "Character glances toward the exit" {
		t.Fatalf("conflict-free sync lost concurrent field edit: %+v", row)
	}
	if len(summary.StateVector) < 2 {
		t.Fatalf("expected state vector with host and peer actors, got %+v", summary.StateVector)
	}
}

func TestRoomCRDTEndpointAuthAndIncrementalHistory(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	other := createTestProject(t, store)
	id := shotText(project, "id")
	first := list(project, "shots")[0]
	sid := shotText(first, "id")

	origin, err := parseShareOrigin("https://crdt.example.test")
	if err != nil {
		t.Fatal(err)
	}
	room, err := newStoryboardRoom(store, id, origin)
	if err != nil {
		t.Fatal(err)
	}

	req := func(method, path string, form url.Values, cookie *http.Cookie) *http.Request {
		r := httptest.NewRequest(method, origin.String()+path, strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:4321"
		r.Header.Set("Origin", origin.String())
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}

	// Anonymous request to /room/crdt must fail closed with 401.
	w := httptest.NewRecorder()
	room.ServeHTTP(w, req(http.MethodGet, "/room/crdt", nil, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /room/crdt returned %d, want 401", w.Code)
	}

	// Join as collaborator 1.
	joinRec := httptest.NewRecorder()
	room.ServeHTTP(joinRec, req(http.MethodPost, "/join", url.Values{"invite": {room.invite}}, nil))
	if joinRec.Code != http.StatusSeeOther {
		t.Fatalf("join returned %d", joinRec.Code)
	}
	cookie := joinRec.Result().Cookies()[0]

	// Foreign project query must be rejected with 404.
	w = httptest.NewRecorder()
	room.ServeHTTP(w, req(http.MethodGet, "/room/crdt?project="+shotText(other, "id"), nil, cookie))
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign project /room/crdt returned %d, want 404", w.Code)
	}

	// Invalid since must return 400.
	w = httptest.NewRecorder()
	room.ServeHTTP(w, req(http.MethodGet, "/room/crdt?since=nope", nil, cookie))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid since returned %d, want 400", w.Code)
	}

	// Collaborator saves a shot edit via POST /save.
	csrf := room.sessionToken(req(http.MethodGet, "/", nil, cookie))
	saveForm := url.Values{
		"csrf":      {csrf},
		"project":   {id},
		"shot":      {sid},
		"revision":  {strconv.Itoa(documentRevision(project))},
		"shot_base": {shotBriefVersion(first)},
		"title":     {"Collaborator title"},
		"camera":    {"Handheld push-in"},
	}
	saveRec := httptest.NewRecorder()
	room.ServeHTTP(saveRec, req(http.MethodPost, "/save", saveForm, cookie))
	if saveRec.Code != http.StatusSeeOther {
		t.Fatalf("collaborator /save returned %d: %s", saveRec.Code, saveRec.Body.String())
	}

	// Fetch incremental CRDT summary since seq 1 with snapshot=1.
	w = httptest.NewRecorder()
	room.ServeHTTP(w, req(http.MethodGet, "/room/crdt?since=1&snapshot=1", nil, cookie))
	if w.Code != http.StatusOK {
		t.Fatalf("/room/crdt returned %d: %s", w.Code, w.Body.String())
	}
	var summary roomCRDTSummary
	if err := json.Unmarshal(w.Body.Bytes(), &summary); err != nil {
		t.Fatalf("invalid /room/crdt JSON: %v", err)
	}
	if summary.Revision != 2 || len(summary.History) != 1 {
		t.Fatalf("unexpected incremental summary: rev=%d history=%+v", summary.Revision, summary.History)
	}
	if !strings.HasPrefix(summary.History[0].Author, "peer-") {
		t.Fatalf("expected peer author attribution, got %q", summary.History[0].Author)
	}
	if summary.Shots[sid].Title != "Collaborator title" || summary.Shots[sid].Camera != "Handheld push-in" {
		t.Fatalf("CRDT summary missing collaborator edit: %+v", summary.Shots[sid])
	}
	if summary.SnapshotBytes == 0 {
		t.Fatal("expected non-empty snapshot bytes")
	}
}

func TestRoomCRDTConcurrentRaceSafe(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	mirror, err := newRoomBoardCRDT(project)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 20 {
				if worker%2 == 0 {
					clone := cloneDocument(project)
					shots := list(clone, "shots")
					shots[0]["title"] = rawValue("Worker " + strconv.Itoa(worker) + " step " + strconv.Itoa(i))
					clone["shots"] = rawValue(shots)
					clone["revision"] = rawValue(i + 2)
					_, _, _ = mirror.SyncProject(clone, "worker-"+strconv.Itoa(worker), "concurrent update")
				} else {
					_, _ = mirror.Summary(0, i%5 == 0)
				}
			}
		}(g)
	}
	wg.Wait()
}
