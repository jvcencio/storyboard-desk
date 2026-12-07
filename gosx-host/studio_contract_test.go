package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	runtimehost "m31labs.dev/gosx/client/runtime/host"
	"m31labs.dev/gosx/scene/preview"
)

const (
	// maxWorkspaceWASMBrotliBytes caps the brotli-compressed Go-WASM editor bundle
	// at 2.5 MiB (2,621,440 bytes) to catch accidental dependency or asset bloat.
	maxWorkspaceWASMBrotliBytes = (5 << 20) / 2

	// maxHeadlessBlockingRenderBudget caps a 320x180 pure-Go CPU rasterized
	// blocking preview (generous enough for -race and shared CI runners while
	// catching algorithmic regressions).
	maxHeadlessBlockingRenderBudget = 5 * time.Second
)

type studioContractFixture struct {
	store     *ProjectStore
	handler   *workspaceHandler
	projectID string
	shotID    string
	shot2ID   string
	blocking  blockingScene
}

func contractPNGBytes(t testing.TB, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buf.Bytes()
}

func newStudioContractFixture(t *testing.T) *studioContractFixture {
	t.Helper()
	store, err := OpenProjectStore(t.TempDir(), true)
	if err != nil {
		t.Fatalf("OpenProjectStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	raw := ProjectDocument{
		"title":         rawValue("Studio Contract Feature"),
		"brief":         rawValue("Three-shot music-video previs with blocking, sketch, waveform, and references."),
		"aspect":        rawValue("16:9"),
		"music_video":   rawValue(true),
		"episode_notes": rawValue("Opening act on the ranch porch cutting to the night street."),
		"shots": rawValue([]ProjectDocument{
			{
				"title":       rawValue("Porch Arrival"),
				"scene":       rawValue("Act 1 · Ranch Porch"),
				"purpose":     rawValue("Establish the lead crossing the weathered porch at dusk."),
				"duration":    rawValue(5.0),
				"composition": rawValue("Wide two-shot framing porch columns and horizon."),
				"camera":      rawValue("Slow dolly in across the porch."),
			},
			{
				"title":    rawValue("Lantern Close"),
				"scene":    rawValue("Act 1 · Ranch Porch"),
				"purpose":  rawValue("Catch the warm expression as the chorus hits."),
				"duration": rawValue(4.0),
				"dialogue": rawValue("Wait for the downbeat."),
			},
			{
				"title":    rawValue("Rain Street Exit"),
				"scene":    rawValue("Act 2 · City Street"),
				"purpose":  rawValue("Cut to wet asphalt reflections under streetlights."),
				"duration": rawValue(6.0),
			},
		}),
	}
	p, err := store.CreateTemplate(raw)
	if err != nil {
		t.Fatalf("CreateTemplate: %v", err)
	}
	pid := shotText(p, "id")
	shots, err := documentShots(p)
	if err != nil || len(shots) < 3 {
		t.Fatalf("expected 3 shots, got %d (err=%v)", len(shots), err)
	}
	sid1 := shotText(shots[0], "id")
	sid2 := shotText(shots[1], "id")

	// 1. Save a 3D blocking scene with camera move, 36mm optical DOF, and procedural set preset.
	spec := defaultBlockingScene()
	spec.SetPreset = "porch"
	spec.Camera = blockingCamera{X: -1.2, Y: 2.0, Z: 7.5, Pan: -8, Tilt: -6, Lens: 35}
	spec.CameraEnd = &blockingCamera{X: 1.4, Y: 2.4, Z: 4.5, Pan: 12, Tilt: -10, Lens: 50}
	spec.DOF = &blockingDOF{Enabled: true, FocusDistance: 6.5, FStop: 2.0}

	base := blockingVersion(shots[0], "16:9")
	p, err = store.saveBlocking(pid, sid1, documentRevision(p), base, &spec, nil, 0)
	if err != nil {
		t.Fatalf("saveBlocking scene: %v", err)
	}

	// Capture and attach a headless poster so blocking, review, sketch, and canvas exercise real media.
	posterPNG, err := renderBlockingHeadlessPNG(spec, "16:9", 320, 180)
	if err != nil {
		t.Fatalf("renderBlockingHeadlessPNG for fixture: %v", err)
	}
	shot1, err := findShot(p, sid1)
	if err != nil {
		t.Fatalf("findShot(sid1): %v", err)
	}
	p, err = store.saveBlocking(pid, sid1, documentRevision(p), blockingVersion(shot1, "16:9"), nil, posterPNG, 0)
	if err != nil {
		t.Fatalf("saveBlocking poster: %v", err)
	}

	// 2. Save a 2D composition sketch take on shot 2 so sketch pad and Oklab color script have rich media.
	sketchPNG := contractPNGBytes(t, 160, 90, color.RGBA{R: 184, G: 74, B: 50, A: 255})
	sketchRes, err := store.saveSketchPNG(pid, sid2, documentRevision(p), sketchPNG, true)
	if err != nil {
		t.Fatalf("saveSketchPNG: %v", err)
	}
	p = sketchRes.Project

	// 3. Attach a realistic PCM WAV soundtrack (22.05 kHz stereo 16-bit, 3 seconds with beats).
	const sampleRate = 22050
	const frames = sampleRate * 3
	wavBytes := synthPCMWAV(sampleRate, 2, 16, frames, func(f, ch int) float64 {
		tSec := float64(f) / float64(sampleRate)
		beatPhase := math.Mod(tSec, 0.5)
		env := 0.25 + 0.55*math.Exp(-beatPhase*28.0)
		freq := 220.0
		if ch == 1 {
			freq = 330.0
		}
		return env * math.Sin(2*math.Pi*freq*tSec)
	})
	p, err = store.ImportMedia(pid, "", "soundtrack", "studio-theme.wav", int64(len(wavBytes)), bytes.NewReader(wavBytes), documentRevision(p), "", "")
	if err != nil {
		t.Fatalf("ImportMedia soundtrack: %v", err)
	}

	// Add a song section and cue so music & sections views render full waveform overlays.
	p, err = store.SaveSection(pid, documentRevision(p), ProjectDocument{
		"label":         rawValue("Verse 1"),
		"kind":          rawValue("verse"),
		"start_seconds": rawValue(0.0),
		"end_seconds":   rawValue(1.5),
	})
	if err != nil {
		t.Fatalf("SaveSection: %v", err)
	}
	cueEnd := 1.25
	p, err = store.MusicCue(pid, documentRevision(p), "Chorus lift", 0.5, &cueEnd, "", false)
	if err != nil {
		t.Fatalf("MusicCue: %v", err)
	}

	// 4. Attach a visual reference image for references view and CanvasBoard color script.
	refPNG := contractPNGBytes(t, 128, 128, color.RGBA{R: 38, G: 103, B: 168, A: 255})
	p, err = store.ImportMedia(pid, "", "reference", "dusk-palette.png", int64(len(refPNG)), bytes.NewReader(refPNG), documentRevision(p), "Dusk Palette", "Cool cobalt reference for Act 2.")
	if err != nil {
		t.Fatalf("ImportMedia reference: %v", err)
	}

	handler := &workspaceHandler{store: store, csrf: "contract-csrf-token"}
	t.Cleanup(func() { handler.Close() })

	return &studioContractFixture{
		store:     store,
		handler:   handler,
		projectID: pid,
		shotID:    sid1,
		shot2ID:   sid2,
		blocking:  spec,
	}
}

func assertStrictStudioCSP(t *testing.T, label string, headers http.Header) {
	t.Helper()
	csp := headers.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatalf("%s: missing Content-Security-Policy header", label)
	}
	required := []string{
		"default-src 'none'",
		"style-src 'self'",
		"script-src 'self' 'wasm-unsafe-eval'",
		"form-action 'self'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
	}
	for _, directive := range required {
		if !strings.Contains(csp, directive) {
			t.Errorf("%s: CSP %q missing required directive %q", label, csp, directive)
		}
	}
	for _, forbidden := range []string{"'unsafe-inline'", "'unsafe-eval'"} {
		if strings.Contains(csp, forbidden) {
			t.Errorf("%s: CSP %q must not allow %s", label, csp, forbidden)
		}
	}
	if nosniff := headers.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("%s: X-Content-Type-Options = %q, want nosniff", label, nosniff)
	}
}

func assertNoInlineStyleAttr(t *testing.T, label, htmlBody string) {
	t.Helper()
	// Check exact ` style="` (and single-quoted ` style='`) so declarative
	// GoSX attributes like `data-gosx-bind-style="..."` remain permitted.
	if idx := strings.Index(htmlBody, ` style="`); idx >= 0 {
		lo := max(0, idx-40)
		hi := min(len(htmlBody), idx+80)
		t.Errorf("%s: found forbidden inline style=\" attribute near %q", label, htmlBody[lo:hi])
	}
	if idx := strings.Index(htmlBody, ` style='`); idx >= 0 {
		lo := max(0, idx-40)
		hi := min(len(htmlBody), idx+80)
		t.Errorf("%s: found forbidden inline style=' attribute near %q", label, htmlBody[lo:hi])
	}
}

func TestStudioContractAllViewsCSPAndZeroInlineStyles(t *testing.T) {
	f := newStudioContractFixture(t)

	views := []struct {
		name     string
		sentinel string
	}{
		{"board", `id="shot-editor"`},
		{"episode", `The whole episode`},
		{"review", `data-review="true"`},
		{"library", `Media Library`},
		{"generate", `Generate`},
		{"music", `data-waveform-panel="true"`},
		{"sections", `Verse 1`},
		{"direction", `action="/project"`},
		{"references", `Dusk Palette`},
		{"handoff", `Manual direction review`},
		{"exports", `Exports`},
		{"sketch", `data-sketch-editor="true"`},
		{"canvas", `data-beat-board="true"`},
		{"blocking", `data-blocking-editor="true"`},
	}

	for _, v := range views {
		t.Run("view/"+v.name, func(t *testing.T) {
			u := "http://127.0.0.1:4492" + pageURL(f.projectID, v.name, f.shotID, "")
			req := httptest.NewRequest(http.MethodGet, u, nil)
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET view=%s status = %d, want 200: %s", v.name, rec.Code, rec.Body.String())
			}
			assertStrictStudioCSP(t, "view="+v.name, rec.Header())
			if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
				t.Errorf("view=%s Content-Type = %q, want text/html", v.name, ct)
			}
			body := rec.Body.String()
			assertNoInlineStyleAttr(t, "view="+v.name, body)

			if !strings.Contains(body, v.sentinel) {
				t.Errorf("view=%s missing expected studio markup %q", v.name, v.sentinel)
			}
			// Verify declarative data-gosx-bind-style is preserved on workbench shell pages.
			if v.name == "board" && !strings.Contains(body, `data-gosx-bind-style=`) {
				t.Errorf("view=board expected declarative data-gosx-bind-style attribute on studio shell")
			}
		})
	}

	t.Run("hosted/join-with-google-oauth", func(t *testing.T) {
		origin, err := parseHostedOrigin("https://studio.example.com")
		if err != nil {
			t.Fatalf("parseHostedOrigin: %v", err)
		}
		site, err := newHostedSite(hostedSiteOptions{
			Store:         f.store,
			Origin:        origin,
			SessionSecret: "0123456789abcdef0123456789abcdef",
			MCPToken:      "contract-mcp-bearer-token",
			GoogleOAuth: hostedGoogleOAuthConfig{
				ClientID:     "contract-google-client-id",
				ClientSecret: "contract-google-client-secret",
				OwnerEmails:  []string{"director@studio.example.com"},
			},
		})
		if err != nil {
			t.Fatalf("newHostedSite: %v", err)
		}
		defer site.Close(t.Context())

		req := httptest.NewRequest(http.MethodGet, "https://studio.example.com/join", nil)
		req.Host = "studio.example.com"
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET /join status = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		assertStrictStudioCSP(t, "hosted /join", rec.Header())
		body := rec.Body.String()
		assertNoInlineStyleAttr(t, "hosted /join", body)
		for _, want := range []string{
			`href="/auth/google"`,
			`data-oauth-provider="google"`,
			`Sign in with Google`,
			`action="/join"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("hosted /join missing %q", want)
			}
		}
	})

	t.Run("api/webmcp/tools", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492/api/webmcp/tools?project="+f.projectID+"&shot="+f.shotID, nil)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/webmcp/tools status = %d, want 200", rec.Code)
		}
		assertStrictStudioCSP(t, "GET /api/webmcp/tools", rec.Header())
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("GET /api/webmcp/tools Content-Type = %q, want application/json", ct)
		}
		assertNoInlineStyleAttr(t, "GET /api/webmcp/tools", rec.Body.String())
	})
}

func assertNoPaidCloudTools(t *testing.T, source string, tools []struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}) {
	t.Helper()
	if len(tools) == 0 {
		t.Fatalf("%s returned zero tools", source)
	}
	forbiddenTokens := []string{
		"cloud",
		"openrouter",
		"veo",
		"generate",
		"billing",
		"charge",
		"credit",
		"allowance",
		"payment",
		"paid",
		"draw_local",
	}
	for _, tool := range tools {
		combined := strings.ToLower(tool.Name + " " + tool.Description)
		for _, tok := range forbiddenTokens {
			if strings.Contains(combined, tok) {
				t.Errorf("%s exposed forbidden paid/cloud generation tool %q (matched %q): %s", source, tool.Name, tok, tool.Description)
			}
		}
	}
}

func TestStudioContractWebMCPMoneySafety(t *testing.T) {
	f := newStudioContractFixture(t)
	origin := "http://127.0.0.1:4492"

	// 1. Inspect GET /api/webmcp/tools manifest.
	req := httptest.NewRequest(http.MethodGet, origin+"/api/webmcp/tools?project="+f.projectID+"&shot="+f.shotID, nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/webmcp/tools: %d %s", rec.Code, rec.Body.String())
	}
	var manifest struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("decode /api/webmcp/tools: %v", err)
	}
	assertNoPaidCloudTools(t, "GET /api/webmcp/tools", manifest.Tools)

	// 2. Inspect POST /mcp tools/list.
	mcpRec, env := mcpCall(t, f.handler, origin+"/mcp", origin, f.handler.csrf, "", nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	if mcpRec.Code != http.StatusOK || env.Error != nil {
		t.Fatalf("POST /mcp tools/list failed: status=%d err=%+v", mcpRec.Code, env.Error)
	}
	var listResult struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(env.Result, &listResult); err != nil {
		t.Fatalf("decode tools/list result: %v", err)
	}
	assertNoPaidCloudTools(t, "POST /mcp tools/list", listResult.Tools)

	if len(manifest.Tools) != len(listResult.Tools) {
		t.Fatalf("tool count mismatch: manifest=%d vs tools/list=%d", len(manifest.Tools), len(listResult.Tools))
	}

	// 3. Also verify hosted Bearer MCP exposes zero paid cloud generation tools.
	hostedOrigin, err := parseHostedOrigin("https://studio.example.com")
	if err != nil {
		t.Fatalf("parseHostedOrigin: %v", err)
	}
	site, err := newHostedSite(hostedSiteOptions{
		Store:         f.store,
		Origin:        hostedOrigin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		MCPToken:      "contract-mcp-bearer-token",
	})
	if err != nil {
		t.Fatalf("newHostedSite: %v", err)
	}
	defer site.Close(t.Context())

	hostedRec, hostedEnv := mcpCall(t, site, "https://studio.example.com/mcp", "", "", "contract-mcp-bearer-token", nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	if hostedRec.Code != http.StatusOK || hostedEnv.Error != nil {
		t.Fatalf("hosted POST /mcp tools/list failed: status=%d err=%+v", hostedRec.Code, hostedEnv.Error)
	}
	var hostedList struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(hostedEnv.Result, &hostedList); err != nil {
		t.Fatalf("decode hosted tools/list result: %v", err)
	}
	assertNoPaidCloudTools(t, "hosted POST /mcp tools/list", hostedList.Tools)

	// 4. Attempting to invoke hypothetical paid cloud tools must fail closed.
	for _, paidTool := range []string{
		"cloud_submit",
		"storyboard_generate_image",
		"storyboard_generate_video",
		"storyboard_cloud_prepare",
	} {
		callRec, callEnv := mcpCall(t, f.handler, origin+"/mcp", origin, f.handler.csrf, "", nil, map[string]any{
			"jsonrpc": "2.0",
			"id":      paidTool,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      paidTool,
				"arguments": map[string]any{"project_id": f.projectID},
			},
		})
		if callRec.Code != http.StatusOK || callEnv.Error == nil || callEnv.Error.Code != jsonRPCInvalidParams {
			t.Errorf("tools/call(%q): expected JSON-RPC invalid-params rejection, got status=%d err=%+v", paidTool, callRec.Code, callEnv.Error)
		}
	}
}

func TestStudioContractPrecompressedAssetsAndWASMBudget(t *testing.T) {
	manifest, err := editorManifest()
	if err != nil {
		t.Fatalf("editorManifest: %v", err)
	}

	wsAsset, ok := manifest.GoWASM["workspace"]
	if !ok || wsAsset.File == "" {
		t.Fatalf("build.json missing goWASM.workspace asset: %+v", manifest.GoWASM)
	}
	t.Logf("Go-WASM workspace bundle: raw=%d bytes (%.2f MiB), gzip=%d bytes (%.2f MiB), brotli=%d bytes (%.2f KiB), budget<=%d bytes (%.2f MiB)",
		wsAsset.Size, float64(wsAsset.Size)/(1<<20),
		wsAsset.GzipSize, float64(wsAsset.GzipSize)/(1<<20),
		wsAsset.BrotliSize, float64(wsAsset.BrotliSize)/1024.0,
		maxWorkspaceWASMBrotliBytes, float64(maxWorkspaceWASMBrotliBytes)/(1<<20),
	)
	if wsAsset.Size <= 0 || wsAsset.GzipSize <= 0 || wsAsset.BrotliSize <= 0 {
		t.Fatalf("workspace WASM missing compressed sizes: %+v", wsAsset)
	}
	if !(wsAsset.BrotliSize < wsAsset.GzipSize && wsAsset.GzipSize < wsAsset.Size) {
		t.Errorf("expected brotli (%d) < gzip (%d) < raw (%d)", wsAsset.BrotliSize, wsAsset.GzipSize, wsAsset.Size)
	}
	if wsAsset.BrotliSize > maxWorkspaceWASMBrotliBytes {
		t.Fatalf("workspace Go-WASM brotli size %d exceeds regression budget %d (2.5 MiB)", wsAsset.BrotliSize, maxWorkspaceWASMBrotliBytes)
	}

	assetsToCheck := []struct {
		label       string
		urlPath     string
		contentType string
		wantBr      int64
		wantGz      int64
	}{
		{
			label:       "go-wasm/workspace",
			urlPath:     manifest.GoWASMURL("/client/assets", "workspace"),
			contentType: "application/wasm",
			wantBr:      wsAsset.BrotliSize,
			wantGz:      wsAsset.GzipSize,
		},
		{
			label:       "runtime/bootstrap",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.Bootstrap.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.Bootstrap.BrotliSize,
			wantGz:      manifest.Runtime.Bootstrap.GzipSize,
		},
		{
			label:       "runtime/standard-go-wasm-exec",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.StandardGoWASMExec.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.StandardGoWASMExec.BrotliSize,
			wantGz:      manifest.Runtime.StandardGoWASMExec.GzipSize,
		},
		{
			label:       "runtime/feature-engines",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.BootstrapFeatureEngines.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.BootstrapFeatureEngines.BrotliSize,
			wantGz:      manifest.Runtime.BootstrapFeatureEngines.GzipSize,
		},
		{
			label:       "runtime/feature-controllers",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.BootstrapFeatureControllers.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.BootstrapFeatureControllers.BrotliSize,
			wantGz:      manifest.Runtime.BootstrapFeatureControllers.GzipSize,
		},
		{
			label:       "runtime/controller-input",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.BootstrapControllerInput.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.BootstrapControllerInput.BrotliSize,
			wantGz:      manifest.Runtime.BootstrapControllerInput.GzipSize,
		},
		{
			label:       "runtime/feature-scene3d",
			urlPath:     "/client/assets/runtime/" + manifest.Runtime.BootstrapFeatureScene3D.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      manifest.Runtime.BootstrapFeatureScene3D.BrotliSize,
			wantGz:      manifest.Runtime.BootstrapFeatureScene3D.GzipSize,
		},
	}
	for _, featName := range []string{"workbench", "motion-transport"} {
		fa, ok := manifest.Runtime.Features[featName]
		if !ok || fa.File == "" {
			t.Fatalf("manifest missing runtime feature %q", featName)
		}
		assetsToCheck = append(assetsToCheck, struct {
			label       string
			urlPath     string
			contentType string
			wantBr      int64
			wantGz      int64
		}{
			label:       "runtime/feature-" + featName,
			urlPath:     "/client/assets/runtime/" + fa.File,
			contentType: "text/javascript; charset=utf-8",
			wantBr:      fa.BrotliSize,
			wantGz:      fa.GzipSize,
		})
	}

	h := &workspaceHandler{}
	for _, item := range assetsToCheck {
		for _, enc := range []struct {
			accept   string
			encoding string
			wantSize int64
		}{
			{"gzip, br", "br", item.wantBr},
			{"gzip", "gzip", item.wantGz},
		} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492"+item.urlPath, nil)
			req.Header.Set("Accept-Encoding", enc.accept)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("%s (%s): status = %d, want 200", item.label, enc.encoding, rec.Code)
			}
			if got := rec.Header().Get("Content-Encoding"); got != enc.encoding {
				t.Errorf("%s (%s): Content-Encoding = %q, want %q", item.label, enc.encoding, got, enc.encoding)
			}
			if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
				t.Errorf("%s (%s): Cache-Control = %q, want immutable", item.label, enc.encoding, got)
			}
			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Errorf("%s (%s): Vary = %q, want Accept-Encoding", item.label, enc.encoding, got)
			}
			if got := rec.Header().Get("Content-Type"); got != item.contentType {
				t.Errorf("%s (%s): Content-Type = %q, want %q", item.label, enc.encoding, got, item.contentType)
			}
			if int64(rec.Body.Len()) != enc.wantSize || rec.Header().Get("Content-Length") != strconv.FormatInt(enc.wantSize, 10) {
				t.Errorf("%s (%s): body=%d Content-Length=%q, want %d", item.label, enc.encoding, rec.Body.Len(), rec.Header().Get("Content-Length"), enc.wantSize)
			}
			if item.label == "go-wasm/workspace" && enc.encoding == "br" && int64(rec.Body.Len()) > maxWorkspaceWASMBrotliBytes {
				t.Errorf("served workspace.wasm.br length %d exceeds budget %d", rec.Body.Len(), maxWorkspaceWASMBrotliBytes)
			}
		}
	}
}

func TestStudioContractHeadlessBlockingBudget(t *testing.T) {
	f := newStudioContractFixture(t)

	start := time.Now()
	pngBytes, err := renderBlockingHeadlessPNG(f.blocking, "16:9", 320, 180)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("renderBlockingHeadlessPNG: %v", err)
	}
	t.Logf("renderBlockingHeadlessPNG(320x180, porch+DOF+CameraEnd): %d bytes in %s (budget <= %s)", len(pngBytes), elapsed.Round(time.Millisecond), maxHeadlessBlockingRenderBudget)
	if elapsed > maxHeadlessBlockingRenderBudget {
		t.Fatalf("headless blocking render took %s, exceeding budget %s", elapsed, maxHeadlessBlockingRenderBudget)
	}

	rgba := decodeRGBA(t, pngBytes)
	if rgba.Bounds().Dx() != 320 || rgba.Bounds().Dy() != 180 {
		t.Fatalf("decoded headless PNG dimensions = %dx%d, want 320x180", rgba.Bounds().Dx(), rgba.Bounds().Dy())
	}
	metrics := preview.MeasureFrame(rgba)
	floors := preview.DefaultFidelityFloors()
	if metrics.Coverage < floors.Coverage || metrics.UniqueColors < floors.UniqueColors || metrics.LuminanceVariance < floors.LuminanceVariance {
		t.Fatalf("headless blocking PNG failed non-blank fidelity floors: %+v (floors=%+v)", metrics, floors)
	}

	// Verify the HTTP route renders mid-move frame cleanly with strict headers.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492/blocking/headless-preview?project="+f.projectID+"&shot="+f.shotID+"&w=320&h=180&t=2.5", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /blocking/headless-preview status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertStrictStudioCSP(t, "GET /blocking/headless-preview", rec.Header())
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if rec.Header().Get("X-Headless-Fidelity-OK") != "true" {
		t.Fatalf("X-Headless-Fidelity-OK = %q, want true", rec.Header().Get("X-Headless-Fidelity-OK"))
	}
	midRGBA := decodeRGBA(t, rec.Body.Bytes())
	if midRGBA.Bounds().Dx() != 320 || midRGBA.Bounds().Dy() != 180 {
		t.Fatalf("HTTP headless PNG dimensions = %dx%d, want 320x180", midRGBA.Bounds().Dx(), midRGBA.Bounds().Dy())
	}
	if bytes.Equal(pngBytes, rec.Body.Bytes()) {
		t.Error("expected mid-move headless preview (t=2.5s) to differ from start frame (t=0s)")
	}
}

func TestStudioContractAllAdvertisedRuntimeScriptsServe200(t *testing.T) {
	f := newStudioContractFixture(t)
	scriptTagRe := regexp.MustCompile(`<script\b[^>]*\bsrc="([^"]+)"[^>]*>`)
	integrityRe := regexp.MustCompile(`\s+integrity="([^"]+)"`)

	origin, err := parseHostedOrigin("https://studio.example.com")
	if err != nil {
		t.Fatal(err)
	}
	site, err := newHostedSite(hostedSiteOptions{
		Store:         f.store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		MCPToken:      "contract-mcp-bearer-token",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, view := range []string{"board", "blocking"} {
		u := "http://127.0.0.1:4492" + pageURL(f.projectID, view, f.shotID, "")
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET view=%s status = %d", view, rec.Code)
		}
		htmlBody := rec.Body.String()
		if !strings.Contains(htmlBody, runtimehost.HostCompatibilityAsset.Path) {
			t.Fatalf("view=%s missing GoSX host-compat script %q", view, runtimehost.HostCompatibilityAsset.Path)
		}
		if compatIdx, bootIdx := strings.Index(htmlBody, runtimehost.HostCompatibilityAsset.Path), strings.Index(htmlBody, `data-gosx-script="bootstrap"`); compatIdx < 0 || bootIdx < compatIdx {
			t.Fatalf("view=%s host-compat script must appear before bootstrap script", view)
		}
		matches := scriptTagRe.FindAllStringSubmatch(htmlBody, -1)
		if len(matches) < 3 {
			t.Fatalf("view=%s expected at least 3 runtime scripts, got %d", view, len(matches))
		}
		for _, m := range matches {
			tag, src := m[0], m[1]
			// 1. Local workspace serves 200 OK with valid JS and matching SRI hash.
			sRec := httptest.NewRecorder()
			f.handler.ServeHTTP(sRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492"+src, nil))
			if sRec.Code != http.StatusOK {
				t.Fatalf("local GET %s (from view=%s) = %d, want 200", src, view, sRec.Code)
			}
			if ct := sRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
				t.Fatalf("local GET %s Content-Type = %q, want text/javascript", src, ct)
			}
			if im := integrityRe.FindStringSubmatch(tag); len(im) == 2 && strings.HasPrefix(im[1], "sha256-") {
				sum := sha256.Sum256(sRec.Body.Bytes())
				gotSRI := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
				if gotSRI != im[1] {
					t.Fatalf("SRI mismatch for %s: served %s, advertised %s", src, gotSRI, im[1])
				}
			}

			// 2. Hosted site serves the same immutable runtime scripts cleanly (including brotli).
			hReq := httptest.NewRequest(http.MethodGet, origin.String()+src, nil)
			hReq.Header.Set("Accept-Encoding", "br")
			hRec := httptest.NewRecorder()
			site.ServeHTTP(hRec, hReq)
			if hRec.Code != http.StatusOK {
				t.Fatalf("hosted GET %s (from view=%s) = %d, want 200", src, view, hRec.Code)
			}
			if hRec.Header().Get("Content-Encoding") != "br" {
				t.Fatalf("hosted GET %s Content-Encoding = %q, want br", src, hRec.Header().Get("Content-Encoding"))
			}
		}
		if view == "blocking" {
			for _, attrName := range []string{
				"data-gosx-scene3d-command-url",
				"data-gosx-scene3d-selena-lighting-url",
				"data-gosx-scene3d-webgpu-url",
				"data-gosx-scene3d-webgl-url",
				"data-gosx-scene3d-html-surface-url",
				"data-gosx-scene3d-overlay-dom-url",
				"data-gosx-scene3d-dom-regions-url",
				"data-gosx-scene3d-control-forms-url",
			} {
				re := regexp.MustCompile(attrName + `="([^"]+)"`)
				m := re.FindStringSubmatch(htmlBody)
				if len(m) != 2 {
					t.Fatalf("view=blocking missing Scene3D chunk attr %s", attrName)
				}
				chunkURL := m[1]
				if !strings.HasPrefix(chunkURL, "/client/assets/runtime/") {
					t.Fatalf("view=blocking %s = %q, must be bundled under /client/assets/runtime/", attrName, chunkURL)
				}
				cRec := httptest.NewRecorder()
				f.handler.ServeHTTP(cRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492"+chunkURL, nil))
				if cRec.Code != http.StatusOK {
					t.Fatalf("GET %s (%s) = %d, want 200", chunkURL, attrName, cRec.Code)
				}
			}
		}
	}
}
