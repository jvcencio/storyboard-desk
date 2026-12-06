package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestLiveRoomEndedAndFullStates(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	store, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	var room *storyboardRoom
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		room.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	origin, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	room, err = newStoryboardRoom(store, id, origin)
	if err != nil {
		t.Fatal(err)
	}
	room.hub.MaxClients = 1

	// Join to obtain a valid session cookie.
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	joinReq, err := http.NewRequest(http.MethodPost, srv.URL+"/join", strings.NewReader(url.Values{"invite": {room.invite}}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	joinReq.Header.Set("Origin", origin.String())
	joinReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	joinResp, err := client.Do(joinReq)
	if err != nil {
		t.Fatal(err)
	}
	joinResp.Body.Close()
	if joinResp.StatusCode != http.StatusSeeOther || len(joinResp.Cookies()) == 0 {
		t.Fatalf("join failed: status=%d cookies=%d", joinResp.StatusCode, len(joinResp.Cookies()))
	}
	cookie := joinResp.Cookies()[0]

	// Connect first collaborator over WebSocket (fills MaxClients=1).
	wsURL := "ws://" + origin.Host + roomEvents
	cfg, err := websocket.NewConfig(wsURL, origin.String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Header.Add("Cookie", cookie.Name+"="+cookie.Value)
	ws1, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatalf("first websocket dial failed: %v", err)
	}
	defer ws1.Close()

	// Wait until the hub registers the first client (skip __welcome and wait for board).
	_ = ws1.SetReadDeadline(time.Now().Add(3 * time.Second))
	gotBoard := false
	for i := 0; i < 4; i++ {
		var msg string
		if err := websocket.Message.Receive(ws1, &msg); err != nil {
			t.Fatalf("expected initial board event: %v", err)
		}
		if strings.Contains(msg, `"board"`) {
			gotBoard = true
			break
		}
	}
	if !gotBoard {
		t.Fatal("did not receive board event after joining room")
	}

	// Second collaborator probe / upgrade attempt must receive 429 room-full.
	fullReq, err := http.NewRequest(http.MethodGet, srv.URL+roomEvents, nil)
	if err != nil {
		t.Fatal(err)
	}
	fullReq.Header.Set("Origin", origin.String())
	fullReq.AddCookie(cookie)
	fullResp, err := client.Do(fullReq)
	if err != nil {
		t.Fatal(err)
	}
	var fullBody bytes.Buffer
	_, _ = fullBody.ReadFrom(fullResp.Body)
	fullResp.Body.Close()
	if fullResp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("full room status = %d, want 429", fullResp.StatusCode)
	}
	if got := fullResp.Header.Get("X-Room-State"); got != "full" {
		t.Fatalf("X-Room-State = %q, want %q", got, "full")
	}
	if !strings.Contains(fullBody.String(), roomReasonFull) {
		t.Fatalf("full room body = %q, want %q", fullBody.String(), roomReasonFull)
	}

	// End the room and verify connected client is disconnected and subsequent calls return 410 Gone.
	endCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := room.End(endCtx); err != nil {
		t.Fatalf("room.End failed: %v", err)
	}

	_ = ws1.SetReadDeadline(time.Now().Add(2 * time.Second))
	closed := false
	for i := 0; i < 4; i++ {
		var afterEnd string
		if err := websocket.Message.Receive(ws1, &afterEnd); err != nil {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("expected connected websocket to close after room.End")
	}

	for _, path := range []string{roomEvents, "/room/board", "/room/crdt"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Origin", origin.String())
		req.AddCookie(cookie)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s after end failed: %v", path, err)
		}
		var body bytes.Buffer
		_, _ = body.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusGone {
			t.Fatalf("GET %s after end status = %d, want 410", path, resp.StatusCode)
		}
		if got := resp.Header.Get("X-Room-State"); got != "ended" {
			t.Fatalf("GET %s X-Room-State = %q, want ended", path, got)
		}
		if !strings.Contains(body.String(), roomReasonEnded) {
			t.Fatalf("GET %s body = %q, want %q", path, body.String(), roomReasonEnded)
		}
	}

	// GET / after end returns 410 Gone HTML with explicit ended state and zero inline style.
	rootReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	rootReq.AddCookie(cookie)
	rootResp, err := client.Do(rootReq)
	if err != nil {
		t.Fatal(err)
	}
	var rootBody bytes.Buffer
	_, _ = rootBody.ReadFrom(rootResp.Body)
	rootResp.Body.Close()
	if rootResp.StatusCode != http.StatusGone {
		t.Fatalf("GET / after end status = %d, want 410", rootResp.StatusCode)
	}
	html := rootBody.String()
	if !strings.Contains(html, `data-room-state="ended"`) || !strings.Contains(html, "This live room has ended.") {
		t.Fatalf("ended room page missing terminal state copy: %s", html)
	}
	if strings.Contains(html, ` style="`) {
		t.Fatalf("ended room page contains inline style attribute")
	}
}

func TestSongSectionsBinnedClipGuardsAndWarnings(t *testing.T) {
	store := testStore(t)
	p := createTestProject(t, store)
	id := shotText(p, "id")

	// Attach soundtrack.
	wav := fixtureWAV(12)
	p, err := store.ImportMedia(id, "", "soundtrack", "song.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}

	// Create a shot with a real clip file on disk, add it to a song section, then bin the clip.
	shots := list(p, "shots")
	if len(shots) == 0 {
		t.Fatal("expected initial shot in test project")
	}
	shotID := shotText(shots[0], "id")
	clipBytes := []byte("fake-mp4-bytes-for-lifecycle-guard-test")
	sum := sha256.Sum256(clipBytes)
	clipSHA := hex.EncodeToString(sum[:])
	clipRel := "media/hero-take.mp4"
	mediaDir := filepath.Join(store.root.Name(), id, "media")
	if err := os.MkdirAll(mediaDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.root.Name(), id, clipRel), clipBytes, 0600); err != nil {
		t.Fatal(err)
	}

	p, err = store.mutate(id, documentRevision(p), func(doc ProjectDocument) error {
		docShots := list(doc, "shots")
		docShots[0]["title"] = rawValue("Chorus Hero Shot")
		asset := ProjectDocument{
			"id":               rawValue("clip-hero-1"),
			"kind":             rawValue("clip"),
			"take":             rawValue(2),
			"path":             rawValue(clipRel),
			"sha256":           rawValue(clipSHA),
			"duration_seconds": rawValue(6.0),
		}
		docShots[0]["assets"] = rawValue([]ProjectDocument{asset})
		doc["shots"] = rawValue(docShots)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create song section "Chorus 1".
	p, err = store.SaveSection(id, documentRevision(p), ProjectDocument{
		"label":         rawValue("Chorus 1"),
		"kind":          rawValue("chorus"),
		"start_seconds": rawValue(0.0),
		"end_seconds":   rawValue(8.0),
		"note":          rawValue("Main chorus"),
	})
	if err != nil {
		t.Fatal(err)
	}
	secID := shotText(list(p, "music_sections")[0], "id")

	// Add clip to coverage and rough assembly.
	p, err = store.SectionEdit(id, secID, documentRevision(p), ProjectDocument{
		"operation":        rawValue("add"),
		"source_shot":      rawValue(shotID),
		"source_asset":     rawValue("clip-hero-1"),
		"in_seconds":       rawValue(0.0),
		"out_seconds":      rawValue(4.0),
		"duration_seconds": rawValue(6.0),
		"angle":            rawValue("Wide Crane"),
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.SectionEdit(id, secID, documentRevision(p), ProjectDocument{
		"operation":        rawValue("add"),
		"source_shot":      rawValue(shotID),
		"source_asset":     rawValue("clip-hero-1"),
		"in_seconds":       rawValue(0.0),
		"out_seconds":      rawValue(4.0),
		"duration_seconds": rawValue(6.0),
		"position":         rawValue("end"),
	}, false)
	if err != nil {
		t.Fatal(err)
	}

	// Bin the referenced clip (simulating a user binning a clip or loading a legacy project).
	p, err = store.mutate(id, documentRevision(p), func(doc ProjectDocument) error {
		docShots := list(doc, "shots")
		assets := list(docShots[0], "assets")
		assets[0]["binned_at"] = rawValue(stamp())
		docShots[0]["assets"] = rawValue(assets)
		doc["shots"] = rawValue(docShots)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Loading the project with a binned clip must still succeed.
	loaded, err := store.Load(id)
	if err != nil {
		t.Fatalf("legacy load with binned clip failed: %v", err)
	}
	rev := documentRevision(loaded)

	// ExportReel (preferred and assembly) and ExportSection must fail with clear errors naming section + clip.
	for _, tc := range []struct {
		name string
		fn   func() (string, error)
	}{
		{"ExportReel preferred", func() (string, error) { return store.ExportReel(id, secID, rev, "preferred") }},
		{"ExportReel assembly", func() (string, error) { return store.ExportReel(id, secID, rev, "assembly") }},
		{"ExportSection", func() (string, error) { return store.ExportSection(id, secID, rev, true) }},
	} {
		_, err := tc.fn()
		if err == nil {
			t.Fatalf("%s unexpectedly succeeded with a binned clip", tc.name)
		}
		msg := err.Error()
		if !strings.Contains(msg, "Chorus 1") || !strings.Contains(msg, "Chorus Hero Shot") || !strings.Contains(strings.ToLower(msg), "binned") {
			t.Fatalf("%s error %q must name section, clip/shot, and binned state", tc.name, msg)
		}
	}

	// Render view=sections and verify inline warning names the section and clip/row title with zero inline style.
	h := &workspaceHandler{store: store, csrf: "test-csrf"}
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:4492/?project=%s&view=sections", id), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=sections status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-binned-warning="true"`) {
		t.Fatalf("view=sections missing binned clip warning element")
	}
	if !strings.Contains(body, "Chorus 1") || !strings.Contains(body, "Chorus Hero Shot") {
		t.Fatalf("view=sections warning did not name section and clip title")
	}
	if strings.Contains(body, ` style="`) {
		t.Fatalf("view=sections contains inline style attribute")
	}
}

func TestSectionHistoryRetentionCapAndUndo(t *testing.T) {
	store := testStore(t)
	p := createTestProject(t, store)
	id := shotText(p, "id")

	wav := fixtureWAV(30)
	p, err := store.ImportMedia(id, "", "soundtrack", "song.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}

	p, err = store.SaveSection(id, documentRevision(p), ProjectDocument{
		"label":         rawValue("Verse 1"),
		"kind":          rawValue("verse"),
		"start_seconds": rawValue(0.0),
		"end_seconds":   rawValue(10.0),
		"note":          rawValue("Edit 0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	secID := shotText(list(p, "music_sections")[0], "id")

	const totalEdits = 30
	for i := 1; i <= totalEdits; i++ {
		p, err = store.SaveSection(id, documentRevision(p), ProjectDocument{
			"id":            rawValue(secID),
			"label":         rawValue("Verse 1"),
			"kind":          rawValue("verse"),
			"start_seconds": rawValue(0.0),
			"end_seconds":   rawValue(10.0),
			"note":          rawValue(fmt.Sprintf("Edit %d", i)),
		})
		if err != nil {
			t.Fatalf("edit %d failed: %v", i, err)
		}
		if n := len(list(p, "section_history")); n > maxSectionHistory {
			t.Fatalf("after edit %d, section_history length = %d, exceeds cap %d", i, n, maxSectionHistory)
		}
	}

	if got := len(list(p, "section_history")); got != maxSectionHistory {
		t.Fatalf("section_history length = %d, want %d", got, maxSectionHistory)
	}

	// Undo must cleanly restore the previous edit and shrink history by 1.
	p, err = store.UndoSection(id, documentRevision(p))
	if err != nil {
		t.Fatalf("UndoSection failed: %v", err)
	}
	if got := len(list(p, "section_history")); got != maxSectionHistory-1 {
		t.Fatalf("after undo, section_history length = %d, want %d", got, maxSectionHistory-1)
	}
	wantNote := fmt.Sprintf("Edit %d", totalEdits-1)
	if got := shotText(list(p, "music_sections")[0], "note"); got != wantNote {
		t.Fatalf("after undo, section note = %q, want %q", got, wantNote)
	}
}

func TestNoInlineStyleOnSectionsAndRoomViews(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	store, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	// 1. Workspace view=sections.
	h := &workspaceHandler{store: store, csrf: "test-csrf"}
	secReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:4492/?project=%s&view=sections", id), nil)
	secRec := httptest.NewRecorder()
	h.ServeHTTP(secRec, secReq)
	if secRec.Code != http.StatusOK {
		t.Fatalf("view=sections status = %d", secRec.Code)
	}
	if strings.Contains(secRec.Body.String(), ` style="`) {
		t.Fatalf("view=sections rendered inline style attribute")
	}

	// 2. Room join page, authenticated board page, and board fragment.
	origin, err := parseShareOrigin("https://board.example.test")
	if err != nil {
		t.Fatal(err)
	}
	room, err := newStoryboardRoom(store, id, origin)
	if err != nil {
		t.Fatal(err)
	}
	makeReq := func(method, path string, cookie *http.Cookie) *http.Request {
		r := httptest.NewRequest(method, origin.String()+path, nil)
		r.RemoteAddr = "127.0.0.1:4321"
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}

	joinRec := httptest.NewRecorder()
	room.ServeHTTP(joinRec, makeReq(http.MethodGet, "/", nil))
	if joinRec.Code != http.StatusOK || strings.Contains(joinRec.Body.String(), ` style="`) {
		t.Fatalf("room join page failed or contained inline style: status=%d", joinRec.Code)
	}

	postJoin := httptest.NewRequest(http.MethodPost, origin.String()+"/join", strings.NewReader(url.Values{"invite": {room.invite}}.Encode()))
	postJoin.RemoteAddr = "127.0.0.1:4321"
	postJoin.Header.Set("Origin", origin.String())
	postJoin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	room.ServeHTTP(postRec, postJoin)
	cookie := postRec.Result().Cookies()[0]

	for _, path := range []string{"/", "/room/board"} {
		rec := httptest.NewRecorder()
		room.ServeHTTP(rec, makeReq(http.MethodGet, path, cookie))
		if rec.Code != http.StatusOK {
			t.Fatalf("room GET %s status = %d, want 200", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), ` style="`) {
			t.Fatalf("room GET %s rendered inline style attribute", path)
		}
	}
}
