package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m31labs.dev/gosx/ratelimit"
	"m31labs.dev/gosx/webmcp/wire"
)

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	} `json:"error"`
}

func mcpCall(t *testing.T, handler http.Handler, urlStr, origin, csrf, bearer string, cookie *http.Cookie, payload any) (*httptest.ResponseRecorder, rpcEnvelope) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, urlStr, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if csrf != "" {
		req.Header.Set("X-Storyboard-CSRF", csrf)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var env rpcEnvelope
	if len(bytes.TrimSpace(rec.Body.Bytes())) > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
	}
	return rec, env
}

func decodeStructuredToolResult(t *testing.T, env rpcEnvelope) map[string]any {
	t.Helper()
	if env.Error != nil {
		t.Fatalf("unexpected RPC error %d: %s (%v)", env.Error.Code, env.Error.Message, env.Error.Data)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent map[string]any `json:"structuredContent"`
		IsError           bool           `json:"isError"`
	}
	if err := json.Unmarshal(env.Result, &out); err != nil {
		t.Fatalf("decode tool result: %v (%s)", err, string(env.Result))
	}
	if out.IsError || len(out.Content) == 0 || out.StructuredContent == nil {
		t.Fatalf("unexpected tool result envelope: %s", string(env.Result))
	}
	return out.StructuredContent
}

func TestWebMCPLifecycleAndTools(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	pid := shotText(p, "id")
	shots, _ := documentShots(p)
	sid := shotText(shots[0], "id")

	savedRevs := []int{}
	h := &workspaceHandler{
		store: s,
		csrf:  "local-csrf-token",
		onSave: func(rev int) {
			savedRevs = append(savedRevs, rev)
		},
	}
	origin := "http://127.0.0.1:4492"
	mcpURL := origin + "/mcp"

	// 1. GET /api/webmcp/tools manifest + declarative GoSX FormAttrs on page.
	req := httptest.NewRequest(http.MethodGet, origin+"/api/webmcp/tools?project="+pid+"&shot="+sid, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/webmcp/tools = %d: %s", rec.Code, rec.Body.String())
	}
	var manifest wire.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Protocol != "webmcp-v1" || manifest.MCPEndpoint != "/mcp" || manifest.Role != roleOwner {
		t.Fatalf("unexpected manifest header: %+v", manifest)
	}
	if manifest.Context["project"] != pid || manifest.Context["shot"] != sid || manifest.Context["mode"] != "local" {
		t.Fatalf("unexpected manifest context: %+v", manifest.Context)
	}
	if len(manifest.Tools) != 14 {
		t.Fatalf("expected 14 local owner tools, got %d", len(manifest.Tools))
	}

	// Verify declarative GoSX WebMCP attributes on rendered create form.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, origin+"/?project="+pid, nil))
	if pageRec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", pageRec.Code)
	}
	pageHTML := pageRec.Body.String()
	for _, want := range []string{
		`toolname="storyboard_create_project"`,
		`tooldescription="`,
		`data-webmcp-tool="storyboard_create_project"`,
	} {
		if !strings.Contains(pageHTML, want) {
			t.Fatalf("rendered create form missing declarative WebMCP attribute %s", want)
		}
	}

	// 2. Local loopback security: reject missing/bad CSRF and foreign Origin.
	badCSRF, _ := mcpCall(t, h, mcpURL, origin, "wrong-csrf", "", nil, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if badCSRF.Code != http.StatusForbidden {
		t.Fatalf("wrong CSRF returned %d, want 403", badCSRF.Code)
	}
	badOrigin, _ := mcpCall(t, h, mcpURL, "http://evil.example", "local-csrf-token", "", nil, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if badOrigin.Code != http.StatusForbidden {
		t.Fatalf("foreign origin returned %d, want 403", badOrigin.Code)
	}

	// 3. initialize, notifications/initialized, ping.
	rec, env := mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": mcpProtocolVersion},
	})
	if rec.Code != http.StatusOK || env.Error != nil || !strings.Contains(string(env.Result), `"storyboard-desk"`) {
		t.Fatalf("initialize failed: %d %s", rec.Code, rec.Body.String())
	}

	notifRec, _ := mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "method": "notifications/initialized",
	})
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("notifications/initialized = %d, want 202", notifRec.Code)
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "ping",
	})
	if env.Error != nil {
		t.Fatalf("ping failed: %+v", env.Error)
	}

	// 4. tools/list + read tools.
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/list",
	})
	if env.Error != nil {
		t.Fatalf("tools/list error: %+v", env.Error)
	}
	var listed struct {
		Tools []webmcpTool `json:"tools"`
	}
	if err := json.Unmarshal(env.Result, &listed); err != nil || len(listed.Tools) != 14 {
		t.Fatalf("unexpected tools/list: err=%v count=%d", err, len(listed.Tools))
	}

	// storyboard_list_projects
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_list_projects", "arguments": map[string]any{}},
	})
	res := decodeStructuredToolResult(t, env)
	projects := res["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("expected 1 project, got %d", len(projects))
	}

	// storyboard_get_project & storyboard_get_shot (including missing project/shot -32004).
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_project", "arguments": map[string]any{"project_id": pid}},
	})
	projRes := decodeStructuredToolResult(t, env)
	if projRes["id"] != pid || int(projRes["revision"].(float64)) != 1 {
		t.Fatalf("unexpected get_project result: %+v", projRes)
	}

	_, missingEnv := mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 51, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_shot", "arguments": map[string]any{"project_id": pid, "shot_id": "missing-shot"}},
	})
	if missingEnv.Error == nil || missingEnv.Error.Code != wire.CodeNotFound {
		t.Fatalf("expected not-found error -32004, got %+v", missingEnv.Error)
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_shot", "arguments": map[string]any{"project_id": pid, "shot_id": sid}},
	})
	shotRes := decodeStructuredToolResult(t, env)
	if shotRes["id"] != sid {
		t.Fatalf("unexpected get_shot result: %+v", shotRes)
	}

	// 5. storyboard_update_shot + optimistic revision conflict.
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{
			"name": "storyboard_update_shot",
			"arguments": map[string]any{
				"project_id": pid,
				"shot_id":    sid,
				"revision":   1,
				"title":      "Desert arrival",
				"scene":      "Opening",
				"duration":   6.5,
				"fields":     map[string]any{"camera": "Slow dolly in"},
			},
		},
	})
	updRes := decodeStructuredToolResult(t, env)
	if int(updRes["revision"].(float64)) != 2 {
		t.Fatalf("expected revision 2, got %+v", updRes)
	}

	// Stale revision must return structured JSON-RPC error -32009.
	_, staleEnv := mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 8, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_update_shot",
			"arguments": map[string]any{"project_id": pid, "shot_id": sid, "revision": 1, "title": "Stale write"},
		},
	})
	if staleEnv.Error == nil || staleEnv.Error.Code != wire.CodeRevisionConflict {
		t.Fatalf("expected revision conflict error -32009, got %+v", staleEnv.Error)
	}

	// 6. storyboard_insert_shot + storyboard_move_shot + storyboard_list_shots
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 9, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_insert_shot",
			"arguments": map[string]any{"project_id": pid, "shot_id": sid, "position": "after", "revision": 2},
		},
	})
	insRes := decodeStructuredToolResult(t, env)
	insertedID := insRes["inserted_shot_id"].(string)
	if insertedID == "" || int(insRes["revision"].(float64)) != 3 || int(insRes["shot_count"].(float64)) != 2 {
		t.Fatalf("unexpected insert result: %+v", insRes)
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_move_shot",
			"arguments": map[string]any{"project_id": pid, "shot_id": sid, "delta": 1, "revision": 3},
		},
	})
	moveRes := decodeStructuredToolResult(t, env)
	order := moveRes["order"].([]any)
	if int(moveRes["revision"].(float64)) != 4 || len(order) != 2 || order[0].(string) != insertedID || order[1].(string) != sid {
		t.Fatalf("unexpected move result: %+v", moveRes)
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_list_shots", "arguments": map[string]any{"project_id": pid, "scene": "Opening"}},
	})
	listRes := decodeStructuredToolResult(t, env)
	if len(listRes["shots"].([]any)) != 2 {
		t.Fatalf("expected 2 shots in scene Opening, got %+v", listRes)
	}

	// 7. storyboard_get_blocking, storyboard_update_blocking, storyboard_frame_actors
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 12, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_blocking", "arguments": map[string]any{"project_id": pid, "shot_id": sid}},
	})
	blkGet := decodeStructuredToolResult(t, env)
	baseHash := blkGet["blocking_base"].(string)
	if baseHash == "" {
		t.Fatal("missing blocking_base")
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 13, "method": "tools/call",
		"params": map[string]any{
			"name": "storyboard_update_blocking",
			"arguments": map[string]any{
				"project_id":    pid,
				"shot_id":       sid,
				"revision":      4,
				"blocking_base": baseHash,
				"camera":        map[string]any{"x": 1.2, "y": 2.4, "z": 8.0, "pan": 10, "tilt": -6, "lens": 50},
			},
		},
	})
	blkUpd := decodeStructuredToolResult(t, env)
	if int(blkUpd["revision"].(float64)) != 5 {
		t.Fatalf("expected revision 5 after blocking update, got %+v", blkUpd)
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 14, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_frame_actors",
			"arguments": map[string]any{"project_id": pid, "shot_id": sid, "revision": 5},
		},
	})
	frameRes := decodeStructuredToolResult(t, env)
	if int(frameRes["revision"].(float64)) != 6 || frameRes["camera"] == nil {
		t.Fatalf("unexpected frame_actors result: %+v", frameRes)
	}

	// 8. storyboard_get_handoff & storyboard_create_project
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 15, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_get_handoff", "arguments": map[string]any{"project_id": pid, "scope": "shot", "shot_id": sid}},
	})
	handoffRes := decodeStructuredToolResult(t, env)
	if !strings.Contains(handoffRes["claude_handoff"].(string), "Desert arrival") {
		t.Fatalf("handoff did not include updated shot title")
	}

	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 16, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_create_project",
			"arguments": map[string]any{"title": "Second Feature", "brief": "Sci-fi noir", "aspect": "16:9"},
		},
	})
	createdRes := decodeStructuredToolResult(t, env)
	pid2 := createdRes["project_id"].(string)
	if pid2 == "" || pid2 == pid {
		t.Fatalf("unexpected create_project result: %+v", createdRes)
	}
	if len(savedRevs) == 0 {
		t.Fatal("expected onSave hook to fire on MCP mutations")
	}

	// 9. storyboard_sync_cicada_score + storyboard_get_cicada_score.
	p2Doc, err := s.Load(pid2)
	if err != nil {
		t.Fatal(err)
	}
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 25, "method": "tools/call",
		"params": map[string]any{
			"name": "storyboard_sync_cicada_score",
			"arguments": map[string]any{
				"project_id":     pid2,
				"revision":       documentRevision(p2Doc),
				"starter_id":     CicadaStarters()[0].ID,
				"synthesize_wav": true,
			},
		},
	})
	cicadaSyncRes := decodeStructuredToolResult(t, env)
	if int(cicadaSyncRes["section_count"].(float64)) == 0 || cicadaSyncRes["synthesized_wav"] != true {
		t.Fatalf("unexpected cicada sync result: %+v", cicadaSyncRes)
	}
	_, env = mcpCall(t, h, mcpURL, origin, "local-csrf-token", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 26, "method": "tools/call",
		"params": map[string]any{
			"name":      "storyboard_get_cicada_score",
			"arguments": map[string]any{"project_id": pid2},
		},
	})
	cicadaGetRes := decodeStructuredToolResult(t, env)
	if cicadaGetRes["has_score"] != true || cicadaGetRes["parsed"] == nil {
		t.Fatalf("unexpected cicada get result: %+v", cicadaGetRes)
	}
}

func TestWebMCPMoneySafetyBlocksCloudAndUnknownTools(t *testing.T) {
	s := testStore(t)
	_ = createTestProject(t, s)
	h := &workspaceHandler{store: s, csrf: "csrf-safe"}
	origin := "http://127.0.0.1:4492"

	// Verify NO cloud/billing/generation tool exists in canonical server registry or tools/list.
	forbiddenSubstrings := []string{"cloud", "billing", "submit", "openrouter", "allowance", "prepare", "connect", "quote", "pay"}
	ownerCaller := webmcpCaller{ID: "owner", Role: roleOwner, AllowedProjects: []string{"*"}}
	for _, tool := range h.mcpServer().server.ToolsFor(ownerCaller) {
		lower := strings.ToLower(tool.Name + " " + tool.Description)
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(lower, bad) {
				t.Fatalf("money-safety violation: tool %q mentions forbidden term %q", tool.Name, bad)
			}
		}
	}

	_, env := mcpCall(t, h, origin+"/mcp", origin, "csrf-safe", "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	if env.Error != nil {
		t.Fatal(env.Error)
	}
	for _, bad := range []string{"cloud_submit", "cloud-submit", "cloud_connect", "cloud-connect", "cloud_prepare", "openrouter"} {
		if strings.Contains(strings.ToLower(string(env.Result)), bad) {
			t.Fatalf("tools/list leaked forbidden cloud tool %q", bad)
		}
	}

	// Verify invoking any cloud or unknown tool fails closed.
	for i, badTool := range []string{"cloud_submit", "storyboard_cloud_submit", "/cloud-submit", "cloud_connect", "cloud_prepare", "cloud_allowance", "delete_all_projects"} {
		_, callEnv := mcpCall(t, h, origin+"/mcp", origin, "csrf-safe", "", nil, map[string]any{
			"jsonrpc": "2.0", "id": i + 10, "method": "tools/call",
			"params": map[string]any{"name": badTool, "arguments": map[string]any{}},
		})
		if callEnv.Error == nil || callEnv.Error.Code != jsonRPCInvalidParams {
			t.Fatalf("expected closed rejection for %q, got %+v", badTool, callEnv.Error)
		}
	}
}

func TestWebMCPRateLimitAdmissionControl(t *testing.T) {
	s := testStore(t)
	_ = createTestProject(t, s)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	limiter := ratelimit.NewKeyed(64, func() time.Time { return now })
	srv := newWebMCPServer(s, limiter, 2, time.Minute, nil)

	h := &workspaceHandler{store: s, csrf: "csrf-rl", mcp: srv}
	origin := "http://127.0.0.1:4492"
	reqPayload := map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "storyboard_list_projects", "arguments": map[string]any{}},
	}
	for i := 0; i < 2; i++ {
		rec, env := mcpCall(t, h, origin+"/mcp", origin, "csrf-rl", "", nil, reqPayload)
		if rec.Code != http.StatusOK || env.Error != nil {
			t.Fatalf("allowed call %d failed: %d %+v", i, rec.Code, env.Error)
		}
	}
	rec, env := mcpCall(t, h, origin+"/mcp", origin, "csrf-rl", "", nil, reqPayload)
	if rec.Code != http.StatusTooManyRequests || env.Error == nil || env.Error.Code != jsonRPCRateLimited {
		t.Fatalf("3rd call should be rate limited: status=%d err=%+v", rec.Code, env.Error)
	}

	// Advancing clock past window restores capacity.
	now = now.Add(2 * time.Minute)
	rec, env = mcpCall(t, h, origin+"/mcp", origin, "csrf-rl", "", nil, reqPayload)
	if rec.Code != http.StatusOK || env.Error != nil {
		t.Fatalf("post-window call failed: %d %+v", rec.Code, env.Error)
	}
}

func TestLoadHostedEnvFromDotEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte("STORYBOARD_TEST_ENV_LOAD=\"loaded-from-dotenv\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Unsetenv("STORYBOARD_TEST_ENV_LOAD")
	t.Cleanup(func() { _ = os.Unsetenv("STORYBOARD_TEST_ENV_LOAD") })

	if err := loadHostedEnv(dir); err != nil {
		t.Fatalf("loadHostedEnv: %v", err)
	}
	if got := os.Getenv("STORYBOARD_TEST_ENV_LOAD"); got != "loaded-from-dotenv" {
		t.Fatalf("STORYBOARD_TEST_ENV_LOAD = %q, want loaded-from-dotenv", got)
	}
}
