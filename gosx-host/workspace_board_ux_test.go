package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestComputeShotReadinessAndSummary(t *testing.T) {
	project := ProjectDocument{
		"id":     rawValue("proj-readiness"),
		"title":  rawValue("Readiness Test"),
		"aspect": rawValue("16:9"),
	}

	needsArt := ProjectDocument{
		"id":       rawValue("s-needs"),
		"title":    rawValue("Opening Wide"),
		"scene":    rawValue("Act 1"),
		"purpose":  rawValue("Establish the empty hall"),
		"blocking": rawValue("terminal"), // Diagram preset alone is not saved 3D blocking.
	}

	binnedOnly := ProjectDocument{
		"id":                rawValue("s-binned"),
		"title":             rawValue("Binned Shot"),
		"selected_sketch":   rawValue("a-sk"),
		"selected_keyframe": rawValue("a-kf"),
		"selected_clip":     rawValue("a-cl"),
		"assets": rawValue([]ProjectDocument{
			{"id": rawValue("a-sk"), "kind": rawValue("sketch"), "binned_at": rawValue("2026-01-01")},
			{"id": rawValue("a-kf"), "kind": rawValue("keyframe"), "binned_at": rawValue("2026-01-01")},
			{"id": rawValue("a-cl"), "kind": rawValue("clip"), "binned_at": rawValue("2026-01-01")},
		}),
	}

	unselectedOnly := ProjectDocument{
		"id":    rawValue("s-unselected"),
		"title": rawValue("Unselected Take"),
		"assets": rawValue([]ProjectDocument{
			{"id": rawValue("a-1"), "kind": rawValue("keyframe"), "path": rawValue("media/k.png")},
		}),
	}

	blocked := ProjectDocument{
		"id":             rawValue("s-blocked"),
		"title":          rawValue("Porch Staging"),
		"blocking_scene": rawValue(defaultBlockingScene()),
	}

	sketched := ProjectDocument{
		"id":              rawValue("s-sketched"),
		"title":           rawValue("Rough Thumb"),
		"blocking_scene":  rawValue(defaultBlockingScene()),
		"selected_sketch": rawValue("sk-1"),
		"assets": rawValue([]ProjectDocument{
			{"id": rawValue("sk-1"), "kind": rawValue("sketch"), "path": rawValue("media/sk.png")},
		}),
	}

	keyframeApproved := ProjectDocument{
		"id":                rawValue("s-keyframe"),
		"title":             rawValue("Hero Keyframe"),
		"selected_keyframe": rawValue("kf-1"),
		"assets": rawValue([]ProjectDocument{
			{"id": rawValue("kf-1"), "kind": rawValue("keyframe"), "path": rawValue("media/kf.png"), "sha256": rawValue("abc123")},
		}),
	}
	keyframeApproved["approval"] = rawValue(ProjectDocument{
		"fingerprint": rawValue(imageFingerprint(project, keyframeApproved)),
	})

	clipFull := ProjectDocument{
		"id":                rawValue("s-clip"),
		"title":             rawValue("Final Motion"),
		"blocking_scene":    rawValue(defaultBlockingScene()),
		"selected_sketch":   rawValue("sk-2"),
		"selected_keyframe": rawValue("kf-2"),
		"selected_clip":     rawValue("cl-2"),
		"assets": rawValue([]ProjectDocument{
			{"id": rawValue("sk-2"), "kind": rawValue("sketch"), "path": rawValue("media/sk2.png")},
			{"id": rawValue("kf-2"), "kind": rawValue("keyframe"), "path": rawValue("media/kf2.png"), "sha256": rawValue("def456")},
			{"id": rawValue("cl-2"), "kind": rawValue("clip"), "path": rawValue("media/cl2.mp4"), "poster_path": rawValue("media/cl2.png")},
		}),
	}
	clipFull["approval"] = rawValue(ProjectDocument{
		"fingerprint": rawValue(imageFingerprint(project, clipFull)),
	})

	legacyNonStringBinned := ProjectDocument{
		"id":                rawValue("s-legacy"),
		"selected_keyframe": rawValue("kf-legacy"),
		"assets":            json.RawMessage(`[{"id":"kf-legacy","kind":"keyframe","binned_at":false,"path":"media/kf.png"}]`),
	}

	cases := []struct {
		name         string
		shot         ProjectDocument
		wantState    string
		wantBlocking bool
		wantSketch   bool
		wantKeyframe bool
		wantClip     bool
		wantApproved bool
	}{
		{"needs art default", needsArt, readinessNeedsArt, false, false, false, false, false},
		{"binned takes ignored", binnedOnly, readinessNeedsArt, false, false, false, false, false},
		{"unselected takes ignored", unselectedOnly, readinessNeedsArt, false, false, false, false, false},
		{"3d blocked", blocked, readinessBlocked, true, false, false, false, false},
		{"sketched supersedes blocked", sketched, readinessSketched, true, true, false, false, false},
		{"approved keyframe", keyframeApproved, readinessKeyframe, false, false, true, false, true},
		{"clip supersedes all stages", clipFull, readinessClip, true, true, true, true, true},
		{"legacy non-string binned_at", legacyNonStringBinned, readinessKeyframe, false, false, true, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := computeShotReadiness(project, tc.shot)
			if got.State != tc.wantState ||
				got.HasBlocking != tc.wantBlocking ||
				got.HasSketch != tc.wantSketch ||
				got.HasKeyframe != tc.wantKeyframe ||
				got.HasClip != tc.wantClip ||
				got.Approved != tc.wantApproved {
				t.Fatalf("computeShotReadiness = %+v, want state=%q blocking=%v sketch=%v keyframe=%v clip=%v approved=%v",
					got, tc.wantState, tc.wantBlocking, tc.wantSketch, tc.wantKeyframe, tc.wantClip, tc.wantApproved)
			}
		})
	}

	// Verify episode progress math on empty, partial, and rounding scenarios.
	if empty := summarizeEpisodeReadiness(project, nil); empty.Total != 0 || empty.Covered != 0 || empty.Percent != 0 {
		t.Fatalf("empty summary = %+v", empty)
	}

	all := []ProjectDocument{needsArt, blocked, sketched, keyframeApproved, clipFull}
	sum := summarizeEpisodeReadiness(project, all)
	if sum.Total != 5 || sum.Covered != 4 || sum.Percent != 80 ||
		sum.NeedsArt != 1 || sum.Blocked != 1 || sum.Sketched != 1 ||
		sum.Keyframe != 1 || sum.Clip != 1 || sum.Approved != 2 {
		t.Fatalf("episode summary = %+v, want 4/5 (80%%) with 1 each + 2 approved", sum)
	}

	twoOfThree := summarizeEpisodeReadiness(project, []ProjectDocument{needsArt, blocked, clipFull})
	if twoOfThree.Total != 3 || twoOfThree.Covered != 2 || twoOfThree.Percent != 67 {
		t.Fatalf("rounding summary = %+v, want 2/3 (67%%)", twoOfThree)
	}
}

func TestWorkspaceBoardUXMarkupAndZeroInlineStyles(t *testing.T) {
	store := testStore(t)
	raw := ProjectDocument{
		"title":  rawValue("Board UX Episode"),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{
				"title":    rawValue("Rain on the Porch"),
				"scene":    rawValue("Scene 01"),
				"purpose":  rawValue("Set the quiet mood before the rider arrives."),
				"dialogue": rawValue(`"Wait for the lantern."`),
			},
			{
				"title":   rawValue("Lantern Close-Up"),
				"scene":   rawValue("Scene 01"),
				"purpose": rawValue("Catch the flicker in the glass."),
			},
			{
				"title":   rawValue("Gate Opens"),
				"scene":   rawValue("Scene 02"),
				"purpose": rawValue("Reveal the silhouette at the threshold."),
			},
		}),
	}
	project, err := store.CreateTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(project, "id")
	shots := list(project, "shots")
	s0, s1, s2 := shotText(shots[0], "id"), shotText(shots[1], "id"), shotText(shots[2], "id")

	// Shot 0: 3D blocked; Shot 1: approved keyframe; Shot 2: needs art.
	shots[0]["blocking_scene"] = rawValue(defaultBlockingScene())
	shots[1]["selected_keyframe"] = rawValue("kf-1")
	shots[1]["assets"] = rawValue([]ProjectDocument{
		{"id": rawValue("kf-1"), "kind": rawValue("keyframe"), "path": rawValue("media/" + s1 + "/kf.png"), "sha256": rawValue("deadbeef")},
	})
	shots[1]["approval"] = rawValue(ProjectDocument{
		"fingerprint": rawValue(imageFingerprint(project, shots[1])),
	})
	project["shots"] = rawValue(shots)
	dir, err := projectDirectory(store.root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeProjectDocument(dir, project); err != nil {
		dir.Close()
		t.Fatal(err)
	}
	dir.Close()

	h := &workspaceHandler{store: store, csrf: "ux-csrf"}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "board", s0, ""), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET board status = %d", rec.Code)
	}
	body := rec.Body.String()

	// Strict CSP check: zero inline style="..." attributes anywhere.
	if strings.Contains(body, ` style="`) {
		t.Fatal("board HTML emitted inline style attribute, violating style-src 'self' CSP")
	}

	for _, want := range []string{
		`class="readiness-strip"`,
		`data-readiness-strip="true"`,
		`2 of 3 shots covered (67%)`,
		`<progress class="readiness-progress" value="2" max="3"`,
		`data-readiness-count="needs-art"`,
		`data-readiness-count="blocked"`,
		`data-readiness-count="sketched"`,
		`data-readiness-count="keyframe"`,
		`data-readiness-count="clip"`,
		`data-readiness-count="approved"`,
		`data-board-filter="true"`,
		`type="search"`,
		`data-board-search="true"`,
		`placeholder="Filter shots by title, scene, purpose…"`,
		`data-board-status="all"`,
		`data-board-status="needs-art"`,
		`data-board-status="blocked"`,
		`data-board-status="sketched"`,
		`data-board-status="keyframe"`,
		`data-board-status="clip"`,
		`Showing 3 of 3 shots`,
		`draggable="true"`,
		`data-shot-card-id="` + s0 + `"`,
		`data-shot-card-id="` + s1 + `"`,
		`data-shot-card-id="` + s2 + `"`,
		`data-readiness="blocked"`,
		`data-readiness="keyframe"`,
		`data-readiness="needs-art"`,
		`data-search-text="rain on the porch scene 01 set the quiet mood before the rider arrives. &#34;wait for the lantern.&#34;"`,
		`data-badge="3d"`,
		`data-badge="keyframe"`,
		`data-badge="approved"`,
		`data-badge="needs-art"`,
		`class="card-quick-actions"`,
		`view=blocking`,
		`view=sketch`,
		`view=review`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("board HTML missing %s", want)
		}
	}

	// Scene filter updates visible match counter while keeping project-wide readiness strip.
	sceneRec := httptest.NewRecorder()
	h.ServeHTTP(sceneRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "board", "", "Scene 02"), nil))
	if sceneRec.Code != http.StatusOK {
		t.Fatalf("GET scene board status = %d", sceneRec.Code)
	}
	sceneBody := sceneRec.Body.String()
	if !strings.Contains(sceneBody, "Showing 1 of 1 shots") {
		t.Error("scene-filtered board did not report filtered visible shot count")
	}
	if !strings.Contains(sceneBody, "2 of 3 shots covered (67%)") {
		t.Error("scene-filtered board did not preserve project-wide episode readiness summary")
	}
	if !strings.Contains(sceneBody, `data-shot-index="2"`) {
		t.Error("scene-filtered card did not retain its project-level data-shot-index")
	}
	if strings.Contains(sceneBody, ` style="`) {
		t.Fatal("scene-filtered board emitted inline style attribute")
	}
}

func TestBoardUXRoomModeSafety(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	store, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	origin, err := parseShareOrigin("https://room-ux.example.test")
	if err != nil {
		t.Fatal(err)
	}
	room, err := newStoryboardRoom(store, id, origin)
	if err != nil {
		t.Fatal(err)
	}

	joinReq := httptest.NewRequest(http.MethodPost, origin.String()+"/join", strings.NewReader(url.Values{"invite": {room.invite}}.Encode()))
	joinReq.RemoteAddr = "127.0.0.1:4321"
	joinReq.Header.Set("Origin", origin.String())
	joinReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	joinRec := httptest.NewRecorder()
	room.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusSeeOther {
		t.Fatalf("room join status = %d", joinRec.Code)
	}
	cookie := joinRec.Result().Cookies()[0]

	for _, path := range []string{"/", "/room/board"} {
		req := httptest.NewRequest(http.MethodGet, origin.String()+path, nil)
		req.RemoteAddr = "127.0.0.1:4321"
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		room.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("room GET %s status = %d", path, rec.Code)
		}
		html := rec.Body.String()
		if strings.Contains(html, ` style="`) {
			t.Fatalf("room GET %s emitted inline style attribute", path)
		}
		for _, want := range []string{
			`data-shot-id="first"`,
			`data-shot-card-id="first"`,
			`draggable="true"`,
			`data-readiness-strip="true"`,
			`data-board-filter="true"`,
		} {
			if !strings.Contains(html, want) {
				t.Errorf("room GET %s missing %s", path, want)
			}
		}
		for _, forbidden := range []string{
			`card-quick-actions`,
			`view=blocking`,
			`view=sketch`,
			`view=review`,
		} {
			if strings.Contains(html, forbidden) {
				t.Errorf("room GET %s leaked non-room link/element %q", path, forbidden)
			}
		}
	}
}

func TestBoardUXHostedPresenceBarAndJSONMoveContract(t *testing.T) {
	store := testStore(t)
	project, err := store.CreateTemplate(ProjectDocument{
		"title": rawValue("Hosted UX Episode"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("First Shot"), "purpose": rawValue("Open")},
			{"title": rawValue("Second Shot"), "purpose": rawValue("Middle")},
			{"title": rawValue("Third Shot"), "purpose": rawValue("End")},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	pid := shotText(project, "id")
	shots := list(project, "shots")
	s0, s1, s2 := shotText(shots[0], "id"), shotText(shots[1], "id"), shotText(shots[2], "id")

	// Verify the JSON /move contract used by drag-and-drop multi-step reordering.
	h := &workspaceHandler{store: store, csrf: "drag-csrf"}
	rev := documentRevision(project)
	for step := 0; step < 2; step++ {
		form := url.Values{
			"csrf":     {"drag-csrf"},
			"project":  {pid},
			"shot":     {s0},
			"delta":    {"1"},
			"revision": {json.Number(string(rawValue(rev))).String()},
			"view":     {"board"},
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/move", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://127.0.0.1:4444")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("JSON /move step %d status = %d: %s", step, rec.Code, rec.Body.String())
		}
		var payload struct {
			OK       bool   `json:"ok"`
			Redirect string `json:"redirect"`
			Data     struct {
				Revision int `json:"revision"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("JSON /move step %d decode: %v", step, err)
		}
		if !payload.OK || payload.Data.Revision <= rev || !strings.HasPrefix(payload.Redirect, "/") {
			t.Fatalf("JSON /move step %d unexpected payload: %+v", step, payload)
		}
		rev = payload.Data.Revision
	}
	reordered, err := store.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	gotShots := list(reordered, "shots")
	if shotText(gotShots[0], "id") != s1 || shotText(gotShots[1], "id") != s2 || shotText(gotShots[2], "id") != s0 {
		t.Fatalf("sequential drag-drop moves produced wrong order: [%s, %s, %s]",
			shotText(gotShots[0], "id"), shotText(gotShots[1], "id"), shotText(gotShots[2], "id"))
	}

	// Verify hosted workspace renders collaborator presence bar alongside board UX without inline styles.
	origin, err := parseHostedOrigin("https://hosted-ux.example.test")
	if err != nil {
		t.Fatal(err)
	}
	site, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		EditorInvite:  "editor-invite-code",
	})
	if err != nil {
		t.Fatal(err)
	}
	cookie, _ := hostedJoin(t, site, "Dana", "editor-invite-code")
	req := httptest.NewRequest(http.MethodGet, origin.String()+pageURL(pid, "board", s1, ""), nil)
	req.RemoteAddr = "127.0.0.1:41001"
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("hosted board GET status = %d", rec.Code)
	}
	html := rec.Body.String()
	if strings.Contains(html, ` style="`) {
		t.Fatal("hosted board HTML emitted inline style attribute")
	}
	for _, want := range []string{
		`id="collaborator-presence-bar"`,
		`data-hosted-events="/hosted/events?`,
		`id="hosted-presence"`,
		`data-readiness-strip="true"`,
		`data-board-filter="true"`,
		`data-shot-card-id="` + s1 + `"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("hosted board HTML missing %s", want)
		}
	}
}
