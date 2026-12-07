package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func solidPNGBytes(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	c := color.RGBA{R: r, G: g, B: b, A: 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestColorScriptLockPromptCarryDriftAndHostedRBAC(t *testing.T) {
	store := testStore(t)
	project := createTestProject(t, store)
	pid := shotText(project, "id")
	shots, _ := documentShots(project)
	sid := shotText(shots[0], "id")

	// 1. Legacy project without a color script lock produces zero extra prompt lines.
	if guide := colorScriptPromptGuide(project, shots[0]); guide != "" {
		t.Fatalf("unlocked project must emit empty color guide, got %q", guide)
	}
	basePrompts := promptPackage(project, shots[0], "veo")
	if strings.Contains(shotText(basePrompts, "composition"), "EPISODE COLOR SCRIPT") {
		t.Fatal("unlocked composition prompt unexpectedly included color script directive")
	}

	// 2. Import a warm terracotta sketch + a visual reference, then lock color script via HTTP.
	warmPNG := solidPNGBytes(t, 190, 108, 72)
	var err error
	project, err = store.ImportMedia(pid, sid, "sketch", "warm-frame.png", int64(len(warmPNG)), bytes.NewReader(warmPNG), documentRevision(project), "", "")
	if err != nil {
		t.Fatalf("import sketch: %v", err)
	}
	shots, _ = documentShots(project)
	sketchID := shotText(list(shots[0], "assets")[0], "id")
	project, err = store.Choose(pid, sid, "sketch", sketchID, false, documentRevision(project))
	if err != nil {
		t.Fatalf("choose sketch: %v", err)
	}
	refPNG := solidPNGBytes(t, 82, 134, 124)
	project, err = store.ImportMedia(pid, "", "reference", "dusk.png", int64(len(refPNG)), bytes.NewReader(refPNG), documentRevision(project), "Dusk Teal Look", "Primary exterior mood")
	if err != nil {
		t.Fatalf("import reference: %v", err)
	}

	h := &workspaceHandler{store: store, csrf: "continuity-csrf"}
	form := url.Values{
		"csrf":     {"continuity-csrf"},
		"project":  {pid},
		"shot":     {sid},
		"view":     {"canvas"},
		"revision": {strconv.Itoa(documentRevision(project))},
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4492/color-script-lock", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:4492")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /color-script-lock = %d: %s", rec.Code, rec.Body.String())
	}

	project, err = store.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	lock := readColorScriptLock(project)
	if lock == nil || len(lock.Swatches) < 2 || lock.ReferenceCount != 1 {
		t.Fatalf("unexpected color script lock: %+v", lock)
	}

	// 3. Keyframe composition & enhancement prompts now inherit locked palette + shot anchor + ref titles.
	shots, _ = documentShots(project)
	lockedPrompts := promptPackage(project, shots[0], "veo")
	for _, key := range []string{"composition", "enhancement"} {
		text := shotText(lockedPrompts, key)
		for _, want := range []string{"EPISODE COLOR SCRIPT (LOCKED):", "Target shot color anchor:", "Dusk Teal Look"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s prompt missing %q:\n%s", key, want, text)
			}
		}
	}

	// 4. Perceptual Oklab color drift flags a vivid neon magenta outlier against warm terracotta/teal.
	if _, drifted := shotColorDrift(lock, lock.Swatches[0].Hex); drifted {
		t.Fatal("exact swatch match should not be flagged as drift")
	}
	if dist, drifted := shotColorDrift(lock, "#ff00ff"); !drifted || dist <= colorScriptDriftThreshold {
		t.Fatalf("neon magenta outlier should trigger color drift, got dist=%.3f drifted=%v", dist, drifted)
	}

	// 5. view=board and view=canvas render continuity badges cleanly with zero inline style=.
	for _, view := range []string{"board", "canvas"} {
		gRec := httptest.NewRecorder()
		h.ServeHTTP(gRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492"+pageURL(pid, view, sid, ""), nil))
		if gRec.Code != http.StatusOK {
			t.Fatalf("GET view=%s = %d", view, gRec.Code)
		}
		body := gRec.Body.String()
		if strings.Contains(body, ` style="`) {
			t.Fatalf("view=%s emitted forbidden inline style attribute", view)
		}
		if view == "board" && (!strings.Contains(body, `data-continuity-strip="true"`) || !strings.Contains(body, `Color script locked`)) {
			t.Fatalf("view=board missing continuity strip or lock pill")
		}
		if view == "canvas" && !strings.Contains(body, `data-color-script-locked="true"`) {
			t.Fatalf("view=canvas missing locked color script banner")
		}
	}

	// 6. Hosted RBAC allows editor on /color-script-lock and /color-script-clear.
	for _, route := range []string{"/color-script-lock", "/color-script-clear"} {
		role, ok := hostedRouteRequiredRole(route)
		if !ok || role != roleEditor {
			t.Fatalf("hostedRouteRequiredRole(%q) = (%q, %v), want (%q, true)", route, role, ok, roleEditor)
		}
	}

	// 7. POST /color-script-clear restores unlocked state cleanly.
	clearForm := url.Values{
		"csrf":     {"continuity-csrf"},
		"project":  {pid},
		"shot":     {sid},
		"view":     {"canvas"},
		"revision": {strconv.Itoa(documentRevision(project))},
	}
	cReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4492/color-script-clear", strings.NewReader(clearForm.Encode()))
	cReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cReq.Header.Set("Origin", "http://127.0.0.1:4492")
	cRec := httptest.NewRecorder()
	h.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusSeeOther {
		t.Fatalf("POST /color-script-clear = %d: %s", cRec.Code, cRec.Body.String())
	}
	project, _ = store.Load(pid)
	if readColorScriptLock(project) != nil {
		t.Fatal("expected color_script_lock to be cleared")
	}
}
