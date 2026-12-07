package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

var csrfMetaRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)

func extractHostedCSRF(t *testing.T, html string) string {
	t.Helper()
	m := csrfMetaRe.FindStringSubmatch(html)
	if len(m) != 2 || m[1] == "" {
		t.Fatalf("csrf-token meta not found in rendered hosted page")
	}
	return m[1]
}

func hostedJoin(t *testing.T, site *hostedSite, name, invite string) (*http.Cookie, string) {
	t.Helper()
	form := url.Values{"name": {name}, "invite": {invite}}
	req := httptest.NewRequest(http.MethodPost, site.origin.String()+"/join", strings.NewReader(form.Encode()))
	req.RemoteAddr = "127.0.0.1:41000"
	req.Header.Set("Origin", site.origin.String())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("join %s failed: %d %s", name, rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("join %s did not set session cookie", name)
	}
	cookie := cookies[0]

	// Load / to read the per-session CSRF token and confirm collaborator bar renders.
	getReq := httptest.NewRequest(http.MethodGet, site.origin.String()+"/", nil)
	getReq.RemoteAddr = "127.0.0.1:41000"
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	site.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET / for %s = %d: %s", name, getRec.Code, getRec.Body.String())
	}
	return cookie, extractHostedCSRF(t, getRec.Body.String())
}

func TestParseHostedOriginPolicy(t *testing.T) {
	if u, err := parseHostedOrigin("https://Studio.Example.Test:443/"); err != nil || u.String() != "https://studio.example.test" {
		t.Fatalf("HTTPS origin normalization failed: %v %v", u, err)
	}
	if u, err := parseHostedOrigin("http://127.0.0.1:4492"); err != nil || u.String() != "http://127.0.0.1:4492" {
		t.Fatalf("loopback HTTP origin failed: %v %v", u, err)
	}
	if _, err := parseHostedOrigin("http://studio.example.test"); err == nil {
		t.Fatal("non-loopback plain HTTP origin must be rejected")
	}
}

func TestHostedSiteSessionRolesBearerAndRateLimit(t *testing.T) {
	store := testStore(t)
	projA := createTestProject(t, store)
	projB := createTestProject(t, store)
	pidA := shotText(projA, "id")
	pidB := shotText(projB, "id")
	shotA := shotText(list(projA, "shots")[0], "id")

	origin, err := parseHostedOrigin("https://studio.example.test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	site, err := newHostedSite(hostedSiteOptions{
		Store:          store,
		Origin:         origin,
		SessionSecret:  "0123456789abcdef0123456789abcdef",
		HostToken:      "owner-code-secret",
		EditorInvite:   "editor-code-secret",
		ViewerInvite:   "viewer-code-secret",
		MCPToken:       "mcp-bearer-secret",
		Now:            func() time.Time { return now },
		JoinRateLimit:  10,
		MCPRateLimit:   10,
		WriteRateLimit: 3,
		RateWindow:     time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = site.Close(context.Background()) })

	// 1. Anonymous visitor gets join screen, zero project leakage, 401 on protected routes.
	anonReq := httptest.NewRequest(http.MethodGet, origin.String()+"/", nil)
	anonRec := httptest.NewRecorder()
	site.ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusOK || !strings.Contains(anonRec.Body.String(), "Join Storyboard Desk") ||
		strings.Contains(anonRec.Body.String(), pidA) {
		t.Fatalf("anonymous GET / leaked project or skipped join page: %d", anonRec.Code)
	}

	for _, path := range []string{"/api/webmcp/tools", hostedEventsPath + "?project=" + pidA, "/download/plan?project=" + pidA} {
		r := httptest.NewRequest(http.MethodGet, origin.String()+path, nil)
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous GET %s = %d, want 401", path, w.Code)
		}
	}

	// Foreign origin on /join is rejected by session.Protect.
	badOriginJoin := httptest.NewRequest(http.MethodPost, origin.String()+"/join", strings.NewReader("name=Eve&invite=owner-code-secret"))
	badOriginJoin.Header.Set("Origin", "https://evil.example.test")
	badOriginJoin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wBad := httptest.NewRecorder()
	site.ServeHTTP(wBad, badOriginJoin)
	if wBad.Code != http.StatusForbidden {
		t.Fatalf("foreign origin /join = %d, want 403", wBad.Code)
	}

	// Invalid invite returns 403.
	badInvite := httptest.NewRequest(http.MethodPost, origin.String()+"/join", strings.NewReader("name=Eve&invite=wrong"))
	badInvite.Header.Set("Origin", origin.String())
	badInvite.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wInv := httptest.NewRecorder()
	site.ServeHTTP(wInv, badInvite)
	if wInv.Code != http.StatusForbidden {
		t.Fatalf("invalid invite = %d, want 403", wInv.Code)
	}

	// 2. Sign in as owner, editor, and viewer. Verify HTTPS cookie security flags.
	ownerCookie, ownerCSRF := hostedJoin(t, site, "Alice", "owner-code-secret")
	if !ownerCookie.Secure || !ownerCookie.HttpOnly || !strings.HasPrefix(ownerCookie.Name, "__Host-") {
		t.Fatalf("HTTPS hosted cookie missing security attributes: %+v", ownerCookie)
	}
	editorCookie, editorCSRF := hostedJoin(t, site, "Bob", "editor-code-secret")
	viewerCookie, viewerCSRF := hostedJoin(t, site, "Cara", "viewer-code-secret")

	// Tampered cookie is rejected.
	tampered := *ownerCookie
	tampered.Value += "tampered"
	tampReq := httptest.NewRequest(http.MethodGet, origin.String()+"/api/webmcp/tools", nil)
	tampReq.AddCookie(&tampered)
	tampRec := httptest.NewRecorder()
	site.ServeHTTP(tampRec, tampReq)
	if tampRec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered cookie = %d, want 401", tampRec.Code)
	}

	// 3. Role-filtered /api/webmcp/tools manifest.
	checkToolCount := func(name string, cookie *http.Cookie, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, origin.String()+"/api/webmcp/tools?project="+pidA, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s /api/webmcp/tools = %d", name, w.Code)
		}
		var m struct {
			Tools []webmcpTool `json:"tools"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		if len(m.Tools) != want {
			t.Fatalf("%s expected %d tools, got %d", name, want, len(m.Tools))
		}
	}
	checkToolCount("owner", ownerCookie, 14)
	checkToolCount("editor", editorCookie, 13)
	checkToolCount("viewer", viewerCookie, 7)

	// 4. Viewer is strictly read-only on HTTP forms and /mcp.
	postForm := func(path string, values url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, origin.String()+path, strings.NewReader(values.Encode()))
		r.RemoteAddr = "127.0.0.1:41001"
		r.Header.Set("Origin", origin.String())
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		return w
	}

	viewerSave := postForm("/save", url.Values{
		"csrf": {viewerCSRF}, "project": {pidA}, "shot": {shotA}, "revision": {"1"}, "title": {"Viewer hack"},
	}, viewerCookie)
	if viewerSave.Code != http.StatusForbidden {
		t.Fatalf("viewer POST /save = %d, want 403", viewerSave.Code)
	}

	_, viewerMCPEnv := mcpCall(t, site, origin.String()+"/mcp", origin.String(), viewerCSRF, "", viewerCookie, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_update_shot", "arguments": map[string]any{"project_id": pidA, "shot_id": shotA, "revision": 1, "title": "Nope"}},
	})
	if viewerMCPEnv.Error == nil || viewerMCPEnv.Error.Code != jsonRPCForbidden {
		t.Fatalf("viewer MCP mutation must fail with -32003, got %+v", viewerMCPEnv.Error)
	}

	// Viewer CAN call read-only MCP tool.
	_, viewerReadEnv := mcpCall(t, site, origin.String()+"/mcp", origin.String(), viewerCSRF, "", viewerCookie, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_project", "arguments": map[string]any{"project_id": pidA}},
	})
	if viewerReadEnv.Error != nil {
		t.Fatalf("viewer read MCP failed: %+v", viewerReadEnv.Error)
	}

	// 5. Editor can save shots via HTTP form & /mcp, but CANNOT /create or storyboard_create_project.
	editorSave := postForm("/save", url.Values{
		"csrf": {editorCSRF}, "project": {pidA}, "shot": {shotA}, "revision": {"1"}, "view": {"board"}, "title": {"Editor shot edit"},
	}, editorCookie)
	if editorSave.Code != http.StatusSeeOther {
		t.Fatalf("editor POST /save = %d: %s", editorSave.Code, editorSave.Body.String())
	}

	editorCreate := postForm("/create", url.Values{
		"csrf": {editorCSRF}, "title": {"Editor project"}, "aspect": {"16:9"},
	}, editorCookie)
	if editorCreate.Code != http.StatusForbidden {
		t.Fatalf("editor POST /create = %d, want 403", editorCreate.Code)
	}

	_, editorCreateMCP := mcpCall(t, site, origin.String()+"/mcp", origin.String(), editorCSRF, "", editorCookie, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_create_project", "arguments": map[string]any{"title": "Disallowed"}},
	})
	if editorCreateMCP.Error == nil || editorCreateMCP.Error.Code != jsonRPCForbidden {
		t.Fatalf("editor storyboard_create_project must fail with -32003, got %+v", editorCreateMCP.Error)
	}

	// 6. Owner CAN /create and update project settings, AND write rate limit fires on 4th write.
	ownerCreate := postForm("/create", url.Values{
		"csrf": {ownerCSRF}, "title": {"Owner studio project"}, "brief": {"Multi-user"}, "aspect": {"16:9"},
	}, ownerCookie)
	if ownerCreate.Code != http.StatusSeeOther {
		t.Fatalf("owner POST /create = %d: %s", ownerCreate.Code, ownerCreate.Body.String())
	}
	// Two more owner writes hit WriteRateLimit = 3; 4th write returns 429.
	if w := postForm("/save", url.Values{"csrf": {ownerCSRF}, "project": {pidA}, "shot": {shotA}, "revision": {"2"}, "title": {"Rev 3"}}, ownerCookie); w.Code != http.StatusSeeOther {
		t.Fatalf("owner write 2 = %d", w.Code)
	}
	if w := postForm("/save", url.Values{"csrf": {ownerCSRF}, "project": {pidA}, "shot": {shotA}, "revision": {"3"}, "title": {"Rev 4"}}, ownerCookie); w.Code != http.StatusSeeOther {
		t.Fatalf("owner write 3 = %d", w.Code)
	}
	if w := postForm("/save", url.Values{"csrf": {ownerCSRF}, "project": {pidA}, "shot": {shotA}, "revision": {"4"}, "title": {"Rev 5"}}, ownerCookie); w.Code != http.StatusTooManyRequests {
		t.Fatalf("owner write 4 should be rate limited (429), got %d", w.Code)
	}

	// 7. Bearer-token /mcp access works without cookies/CSRF; wrong bearer returns 401.
	badBearerRec, _ := mcpCall(t, site, origin.String()+"/mcp", "", "", "wrong-token", ownerCookie, map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "ping",
	})
	if badBearerRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer token = %d, want 401", badBearerRec.Code)
	}
	okBearerRec, okBearerEnv := mcpCall(t, site, origin.String()+"/mcp", "", "", "mcp-bearer-secret", nil, map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_update_shot", "arguments": map[string]any{"project_id": pidA, "shot_id": shotA, "revision": 4, "title": "Bearer updated"}},
	})
	if okBearerRec.Code != http.StatusOK || okBearerEnv.Error != nil {
		t.Fatalf("valid bearer /mcp failed: %d %+v", okBearerRec.Code, okBearerEnv.Error)
	}

	// Verify cloud tools remain blocked even with owner bearer token.
	_, cloudEnv := mcpCall(t, site, origin.String()+"/mcp", "", "", "mcp-bearer-secret", nil, map[string]any{
		"jsonrpc": "2.0", "id": 12, "method": "tools/call",
		"params": map[string]any{"name": "cloud_submit", "arguments": map[string]any{"project_id": pidB}},
	})
	if cloudEnv.Error == nil || cloudEnv.Error.Code != jsonRPCInvalidParams {
		t.Fatalf("bearer cloud_submit must fail closed, got %+v", cloudEnv.Error)
	}

	// 8. Sign out invalidates session cookie.
	signOut := postForm("/signout", url.Values{"csrf_token": {viewerCSRF}}, viewerCookie)
	if signOut.Code != http.StatusSeeOther {
		t.Fatalf("signout = %d, want 303", signOut.Code)
	}
	clearedCookies := signOut.Result().Cookies()
	if len(clearedCookies) == 0 || clearedCookies[0].MaxAge >= 0 {
		t.Fatalf("signout did not expire session cookie: %+v", clearedCookies)
	}
}

func TestHostedSiteProjectIsolation(t *testing.T) {
	store := testStore(t)
	projA := createTestProject(t, store)
	projB := createTestProject(t, store)
	pidA := shotText(projA, "id")
	pidB := shotText(projB, "id")

	origin, _ := parseHostedOrigin("http://127.0.0.1:4492")
	site, err := newHostedSite(hostedSiteOptions{
		Store:           store,
		Origin:          origin,
		SessionSecret:   "abcdef0123456789abcdef0123456789",
		EditorInvite:    "proj-a-editor",
		AllowedProjects: []string{pidA},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = site.Close(context.Background()) })

	cookie, csrf := hostedJoin(t, site, "ScopedEditor", "proj-a-editor")

	// Project A is visible; project B is forbidden.
	rA := httptest.NewRequest(http.MethodGet, origin.String()+"/?project="+pidA, nil)
	rA.AddCookie(cookie)
	wA := httptest.NewRecorder()
	site.ServeHTTP(wA, rA)
	if wA.Code != http.StatusOK || strings.Contains(wA.Body.String(), pidB) {
		t.Fatalf("project A page status=%d or leaked project B", wA.Code)
	}

	rB := httptest.NewRequest(http.MethodGet, origin.String()+"/?project="+pidB, nil)
	rB.AddCookie(cookie)
	wB := httptest.NewRecorder()
	site.ServeHTTP(wB, rB)
	if wB.Code != http.StatusForbidden {
		t.Fatalf("project B GET = %d, want 403", wB.Code)
	}

	// MCP list only returns project A; get_project on B fails with forbidden.
	_, listEnv := mcpCall(t, site, origin.String()+"/mcp", origin.String(), csrf, "", cookie, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_list_projects", "arguments": map[string]any{}},
	})
	listRes := decodeStructuredToolResult(t, listEnv)
	if len(listRes["projects"].([]any)) != 1 {
		t.Fatalf("scoped collaborator saw wrong project count: %+v", listRes)
	}

	_, getBEnv := mcpCall(t, site, origin.String()+"/mcp", origin.String(), csrf, "", cookie, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_project", "arguments": map[string]any{"project_id": pidB}},
	})
	if getBEnv.Error == nil || getBEnv.Error.Code != jsonRPCForbidden {
		t.Fatalf("scoped collaborator reading project B must fail with -32003, got %+v", getBEnv.Error)
	}
}

func TestHostedSitePerProjectLiveHubIsolation(t *testing.T) {
	store := testStore(t)
	projA := createTestProject(t, store)
	projB := createTestProject(t, store)
	pidA := shotText(projA, "id")
	pidB := shotText(projB, "id")
	shotA := shotText(list(projA, "shots")[0], "id")
	shotB := shotText(list(projB, "shots")[0], "id")

	// Start real HTTP test server so WebSockets upgrade end-to-end.
	var site *hostedSite
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)

	origin, err := parseHostedOrigin(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	site, err = newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "fedcba9876543210fedcba9876543210",
		HostToken:     "hub-owner",
		EditorInvite:  "hub-editor",
		ViewerInvite:  "hub-viewer",
		MCPToken:      "hub-mcp",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = site.Close(context.Background()) })

	// Join Alice (owner), Carol (editor), and Bob (viewer) over real HTTP.
	httpJoin := func(name, invite string) *http.Cookie {
		t.Helper()
		client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/join", strings.NewReader(url.Values{"name": {name}, "invite": {invite}}.Encode()))
		req.Header.Set("Origin", origin.String())
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || len(resp.Cookies()) == 0 {
			t.Fatalf("join %s failed: %d", name, resp.StatusCode)
		}
		return resp.Cookies()[0]
	}

	aliceCookie := httpJoin("Alice", "hub-owner")
	carolCookie := httpJoin("Carol", "hub-editor")
	bobCookie := httpJoin("Bob", "hub-viewer")

	dialHub := func(cookie *http.Cookie, projectID, shotID string) *websocket.Conn {
		t.Helper()
		wsURL := "ws://" + origin.Host + hostedEventsPath + "?project=" + projectID + "&shot=" + shotID
		cfg, err := websocket.NewConfig(wsURL, origin.String())
		if err != nil {
			t.Fatal(err)
		}
		cfg.Header = http.Header{"Cookie": {cookie.Name + "=" + cookie.Value}}
		conn, err := websocket.DialConfig(cfg)
		if err != nil {
			t.Fatalf("dial %s failed: %v", wsURL, err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	aliceWS := dialHub(aliceCookie, pidA, shotA)
	carolWS := dialHub(carolCookie, pidA, shotA)
	bobWS := dialHub(bobCookie, pidB, shotB)

	type hubMsg struct {
		Event string `json:"event"`
		Data  struct {
			ProjectID     string               `json:"project_id"`
			Revision      int                  `json:"revision"`
			Connected     int                  `json:"connected"`
			Actor         string               `json:"actor"`
			Shot          string               `json:"shot"`
			Collaborators []hostedCollaborator `json:"collaborators"`
		} `json:"data"`
	}

	readUntil := func(conn *websocket.Conn, match func(hubMsg) bool) hubMsg {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			_ = conn.SetReadDeadline(deadline)
			var raw string
			if err := websocket.Message.Receive(conn, &raw); err != nil {
				t.Fatalf("read hub message failed: %v", err)
			}
			var msg hubMsg
			if json.Unmarshal([]byte(raw), &msg) == nil && match(msg) {
				return msg
			}
		}
		t.Fatal("timed out waiting for expected hub broadcast")
		return hubMsg{}
	}

	// Wait until Alice sees both Alice and Carol on project A with names, roles, and active shot.
	presA := readUntil(aliceWS, func(m hubMsg) bool {
		return m.Event == "presence" && m.Data.ProjectID == pidA && m.Data.Connected == 2
	})
	names := map[string]hostedCollaborator{}
	for _, c := range presA.Data.Collaborators {
		names[c.Name] = c
	}
	if names["Alice"].Role != roleOwner || names["Carol"].Role != roleEditor || names["Carol"].Shot != shotA || names["Bob"].Name != "" {
		t.Fatalf("project A hub collaborators leaked or missing: %+v", presA.Data.Collaborators)
	}

	// Carol switches focus to another shot; Alice sees Carol's updated active shot.
	if err := websocket.Message.Send(carolWS, `{"event":"focus","data":{"shot":"shot-2"}}`); err != nil {
		t.Fatal(err)
	}
	focusMsg := readUntil(aliceWS, func(m hubMsg) bool {
		return m.Event == "presence" && m.Data.Actor == "Carol" && m.Data.Shot == "shot-2"
	})
	foundFocus := false
	for _, c := range focusMsg.Data.Collaborators {
		if c.Name == "Carol" && c.Shot == "shot-2" {
			foundFocus = true
		}
	}
	if !foundFocus {
		t.Fatalf("Carol's focus shot not updated in presence broadcast: %+v", focusMsg.Data.Collaborators)
	}

	// Wait until Bob sees himself on project B (only 1 collaborator).
	presB := readUntil(bobWS, func(m hubMsg) bool {
		return m.Event == "presence" && m.Data.ProjectID == pidB && m.Data.Connected == 1
	})
	if len(presB.Data.Collaborators) != 1 || presB.Data.Collaborators[0].Name != "Bob" || presB.Data.Collaborators[0].Shot != shotB {
		t.Fatalf("unexpected project B presence: %+v", presB.Data.Collaborators)
	}

	// Mutate project A via Bearer /mcp; verify Alice & Carol receive board update at rev 2.
	mcpBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_update_shot",
			"arguments": map[string]any{"project_id": pidA, "shot_id": shotA, "revision": 1, "title": "Live Hub Sync"},
		},
	})
	mcpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(string(mcpBody)))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Authorization", "Bearer hub-mcp")
	mcpResp, err := http.DefaultClient.Do(mcpReq)
	if err != nil {
		t.Fatal(err)
	}
	mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("MCP update returned %d", mcpResp.StatusCode)
	}

	boardA := readUntil(aliceWS, func(m hubMsg) bool {
		return m.Event == "board" && m.Data.ProjectID == pidA && m.Data.Revision == 2
	})
	boardCarol := readUntil(carolWS, func(m hubMsg) bool {
		return m.Event == "board" && m.Data.ProjectID == pidA && m.Data.Revision == 2
	})
	if boardA.Data.Revision != 2 || boardCarol.Data.Revision != 2 {
		t.Fatalf("expected revision 2 broadcast on project A")
	}

	// Verify Bob on project B did NOT receive project A's broadcast!
	_ = bobWS.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	var leaked string
	if err := websocket.Message.Receive(bobWS, &leaked); err == nil {
		t.Fatalf("project B hub leaked project A message: %s", leaked)
	}
}
