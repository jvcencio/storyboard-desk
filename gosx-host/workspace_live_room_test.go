package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestWorkspaceLiveRoomStartEditSyncAndStop(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	id := shotText(project, "id")
	first := list(project, "shots")[0]
	sid := shotText(first, "id")

	rt, err := openDesktopRuntime(store.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	h := &workspaceHandler{store: store, csrf: "room-csrf", runtime: rt}
	t.Cleanup(h.Close)

	// CSRF and Origin guards must fail closed on /room/start and /room/stop.
	badCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/room/start", strings.NewReader(url.Values{"csrf": {"wrong"}, "project": {id}}.Encode()))
	badCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badCSRF.Header.Set("Origin", "http://127.0.0.1:4444")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, badCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad CSRF /room/start returned %d, want 403", rec.Code)
	}

	badOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/room/start", strings.NewReader(url.Values{"csrf": {"room-csrf"}, "project": {id}}.Encode()))
	badOrigin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badOrigin.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badOrigin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad Origin /room/start returned %d, want 403", rec.Code)
	}

	// Before starting, workspace renders the inactive Live Room card.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "board", "", ""), nil))
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), `data-live-room="inactive"`) || !strings.Contains(pageRec.Body.String(), `action="/room/start"`) {
		t.Fatalf("expected inactive Live Room card, code=%d", pageRec.Code)
	}

	// Start the in-process Live Room on an ephemeral loopback port (port=0).
	startForm := url.Values{"csrf": {"room-csrf"}, "project": {id}, "view": {"board"}, "room_port": {"0"}}
	startReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/room/start", strings.NewReader(startForm.Encode()))
	startReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	startReq.Header.Set("Origin", "http://127.0.0.1:4444")
	startReq.Header.Set("Accept", "application/json")
	startRec := httptest.NewRecorder()
	h.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusOK {
		t.Fatalf("/room/start returned %d: %s", startRec.Code, startRec.Body.String())
	}
	var started liveRoomSnapshot
	if err := json.Unmarshal(startRec.Body.Bytes(), &started); err != nil {
		t.Fatalf("invalid /room/start JSON: %v", err)
	}
	if !started.Active || started.URL == "" || started.Invite == "" || started.ProjectID != id {
		t.Fatalf("unexpected liveRoomSnapshot: %+v", started)
	}
	if snap := rt.MetricsSnapshot(); snap.ActiveRooms != 1 {
		t.Fatalf("active_rooms metric = %v, want 1", snap.ActiveRooms)
	}

	// Workspace now renders the active Live Room card with copyable URL, invite code, and Stop form.
	pageRec = httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "board", "", ""), nil))
	body := pageRec.Body.String()
	for _, want := range []string{
		`data-live-room="active"`,
		`data-copy="live-room-invite"`,
		`data-copy="live-room-url"`,
		started.Invite,
		started.URL,
		`action="/room/stop"`,
		"0 collaborators online",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("active Live Room card missing %q", want)
		}
	}

	// Real collaborator joins the in-process room over loopback HTTP.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	roomOrigin := strings.TrimSuffix(started.URL, "/")
	joinReq, err := http.NewRequest(http.MethodPost, roomOrigin+"/join", strings.NewReader(url.Values{"invite": {started.Invite}}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	joinReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	joinReq.Header.Set("Origin", roomOrigin)
	joinResp, err := client.Do(joinReq)
	if err != nil {
		t.Fatalf("live room /join failed: %v", err)
	}
	joinResp.Body.Close()
	if joinResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("live room /join status = %d, want 303", joinResp.StatusCode)
	}

	// Host saves an edit on workspaceHandler -> active room revision & CRDT mirror update live!
	hostSave := url.Values{
		"csrf":     {"room-csrf"},
		"project":  {id},
		"shot":     {sid},
		"revision": {strconv.Itoa(documentRevision(project))},
		"view":     {"board"},
		"title":    {"Host live edit"},
		"camera":   {"Dolly left"},
	}
	if r := workspacePost(h, "/save", hostSave); r.Code != http.StatusSeeOther {
		t.Fatalf("host /save returned %d: %s", r.Code, r.Body.String())
	}

	crdtResp, err := client.Get(roomOrigin + "/room/crdt")
	if err != nil {
		t.Fatalf("GET /room/crdt failed: %v", err)
	}
	crdtBytes, _ := io.ReadAll(crdtResp.Body)
	crdtResp.Body.Close()
	if crdtResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /room/crdt status = %d: %s", crdtResp.StatusCode, string(crdtBytes))
	}
	var crdtSummary roomCRDTSummary
	if err := json.Unmarshal(crdtBytes, &crdtSummary); err != nil {
		t.Fatal(err)
	}
	if crdtSummary.Revision != 2 || crdtSummary.Shots[sid].Title != "Host live edit" || crdtSummary.Shots[sid].Camera != "Dolly left" {
		t.Fatalf("host edit did not propagate to live room CRDT mirror: %+v", crdtSummary)
	}
	if status := h.roomStatus(id); status.Revision != 2 || status.CRDTChanges < 2 {
		t.Fatalf("live room status did not reflect host edit: %+v", status)
	}

	// Stop the live room via POST /room/stop and verify listener closes cleanly.
	stopForm := url.Values{"csrf": {"room-csrf"}, "project": {id}, "view": {"board"}}
	stopReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/room/stop", strings.NewReader(stopForm.Encode()))
	stopReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	stopReq.Header.Set("Origin", "http://127.0.0.1:4444")
	stopRec := httptest.NewRecorder()
	h.ServeHTTP(stopRec, stopReq)
	if stopRec.Code != http.StatusSeeOther {
		t.Fatalf("/room/stop returned %d", stopRec.Code)
	}
	if h.roomStatus(id).Active {
		t.Fatal("live room still active after /room/stop")
	}
	if snap := rt.MetricsSnapshot(); snap.ActiveRooms != 0 {
		t.Fatalf("active_rooms metric after stop = %v, want 0", snap.ActiveRooms)
	}
	if resp, err := client.Get(roomOrigin + "/room/board"); err == nil {
		resp.Body.Close()
		t.Fatal("stopped live room listener still accepted HTTP requests")
	}
}

func TestLiveRoomManagerConcurrentStartNotifyStop(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	id := shotText(project, "id")
	mgr := newLiveRoomManager()
	t.Cleanup(mgr.StopAll)

	// Concurrent Start calls for the same project must coalesce onto one room.
	var wg sync.WaitGroup
	urls := make([]string, 4)
	errs := make([]error, 4)
	for i := range 4 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			snap, err := mgr.Start(store, id, 0, nil)
			urls[idx] = snap.URL
			errs[idx] = err
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Start[%d] failed: %v", i, err)
		}
		if urls[i] != urls[0] || urls[i] == "" {
			t.Fatalf("concurrent Start created divergent rooms: %v", urls)
		}
	}
	if mgr.ActiveCount() != 1 {
		t.Fatalf("ActiveCount = %d, want 1", mgr.ActiveCount())
	}

	// Concurrent NotifySave and Status while stopping must stay race-free.
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 10 {
			mgr.NotifySave(id, i+1, "host save")
			_ = mgr.Status(id)
		}
	}()
	go func() {
		defer wg.Done()
		mgr.Stop(id)
	}()
	wg.Wait()
}
