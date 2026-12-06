package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func makeTestPNG(t testing.TB, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeSketchDataURL(pngBytes []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
}

func TestDecodeSketchDataURLValidation(t *testing.T) {
	validPNG := makeTestPNG(t, 128, 72, color.RGBA{R: 39, G: 52, B: 45, A: 255})
	got, w, h, err := decodeSketchDataURL(makeSketchDataURL(validPNG))
	if err != nil {
		t.Fatalf("valid PNG failed: %v", err)
	}
	if w != 128 || h != 72 || !bytes.Equal(got, validPNG) {
		t.Fatalf("unexpected decoded result: %dx%d (%d bytes)", w, h, len(got))
	}

	tinyPNG := makeTestPNG(t, 32, 32, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	oversizePNG := makeTestPNG(t, 1921, 100, color.RGBA{R: 0, G: 0, B: 255, A: 255})
	corruptPNG := append([]byte("\x89PNG\r\n\x1a\n"), []byte("not-a-real-ihdr-chunk")...)

	cases := []struct {
		name string
		raw  string
	}{
		{name: "missing prefix", raw: base64.StdEncoding.EncodeToString(validPNG)},
		{name: "wrong mime", raw: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(validPNG)},
		{name: "empty payload", raw: "data:image/png;base64,"},
		{name: "bad base64", raw: "data:image/png;base64,!!!not-base64!!!"},
		{name: "non-png bytes", raw: "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("hello world"))},
		{name: "below min dimension", raw: makeSketchDataURL(tinyPNG)},
		{name: "above max dimension", raw: makeSketchDataURL(oversizePNG)},
		{name: "corrupt png", raw: makeSketchDataURL(corruptPNG)},
	}
	for _, tc := range cases {
		if _, _, _, err := decodeSketchDataURL(tc.raw); err == nil {
			t.Errorf("case %q: expected error, got nil", tc.name)
		}
	}
}

func TestSketchCanvasSize(t *testing.T) {
	if w, h := sketchCanvasSize("16:9"); w != 960 || h != 540 {
		t.Fatalf("16:9 got %dx%d", w, h)
	}
	if w, h := sketchCanvasSize("9:16"); w != 540 || h != 960 {
		t.Fatalf("9:16 got %dx%d", w, h)
	}
	if w, h := sketchCanvasSize("1:1"); w != 720 || h != 720 {
		t.Fatalf("1:1 got %dx%d", w, h)
	}
}

func TestSketchSaveEndpointAndGuards(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	shots, _ := documentShots(p)
	sid := shotText(shots[0], "id")

	savedRevs := []int{}
	h := &workspaceHandler{
		store: s,
		csrf:  "secret-csrf",
		onSave: func(rev int) {
			savedRevs = append(savedRevs, rev)
		},
	}

	pngBytes := makeTestPNG(t, 160, 90, color.RGBA{R: 184, G: 74, B: 50, A: 255})
	dataURL := makeSketchDataURL(pngBytes)

	postSketch := func(form url.Values, origin, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4444/sketch/save", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// 1. Wrong CSRF must fail with 403.
	badCSRF := url.Values{"csrf": {"wrong"}, "project": {id}, "shot": {sid}, "revision": {"1"}, "image": {dataURL}}
	if rec := postSketch(badCSRF, "http://127.0.0.1:4444", "application/json"); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong csrf: got %d, want 403", rec.Code)
	}

	// 2. Wrong Origin must fail with 403.
	goodForm := url.Values{"csrf": {"secret-csrf"}, "project": {id}, "shot": {sid}, "revision": {"1"}, "image": {dataURL}, "select_sketch": {"true"}}
	if rec := postSketch(goodForm, "http://evil.example", "application/json"); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong origin: got %d, want 403", rec.Code)
	}

	// 3. Invalid revision string must fail with 400.
	badRev := url.Values{"csrf": {"secret-csrf"}, "project": {id}, "shot": {sid}, "revision": {"abc"}, "image": {dataURL}}
	if rec := postSketch(badRev, "http://127.0.0.1:4444", "application/json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad rev: got %d, want 400", rec.Code)
	}

	// 4. Stale revision must fail with 409 Conflict.
	staleRev := url.Values{"csrf": {"secret-csrf"}, "project": {id}, "shot": {sid}, "revision": {"99"}, "image": {dataURL}}
	if rec := postSketch(staleRev, "http://127.0.0.1:4444", "application/json"); rec.Code != http.StatusConflict {
		t.Fatalf("stale rev: got %d, want 409 (%s)", rec.Code, rec.Body.String())
	}

	// 5. Unknown shot must fail with 404 Not Found.
	badShot := url.Values{"csrf": {"secret-csrf"}, "project": {id}, "shot": {"missing-shot"}, "revision": {"1"}, "image": {dataURL}}
	if rec := postSketch(badShot, "http://127.0.0.1:4444", "application/json"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing shot: got %d, want 404 (%s)", rec.Code, rec.Body.String())
	}

	// 6. Valid save with select_sketch=true creates SHA-256 sketch take and selects it.
	rec := postSketch(goodForm, "http://127.0.0.1:4444", "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("save sketch: got %d %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Revision int    `json:"revision"`
		AssetID  string `json:"asset_id"`
		Take     int    `json:"take"`
		SHA256   string `json:"sha256"`
		Selected bool   `json:"selected"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode json response: %v (%s)", err, rec.Body.String())
	}
	expectedSum := sha256.Sum256(pngBytes)
	expectedHex := hex.EncodeToString(expectedSum[:])
	if payload.AssetID == "" || payload.Take != 1 || !payload.Selected || payload.SHA256 != expectedHex {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if len(savedRevs) != 1 || savedRevs[0] != payload.Revision {
		t.Fatalf("onSave not called with new revision: %v vs %d", savedRevs, payload.Revision)
	}

	reloaded, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shot, err := findShot(reloaded, sid)
	if err != nil {
		t.Fatal(err)
	}
	if shotText(shot, "selected_sketch") != payload.AssetID {
		t.Fatalf("selected_sketch = %q, want %q", shotText(shot, "selected_sketch"), payload.AssetID)
	}
	asset, err := findAsset(shot, payload.AssetID)
	if err != nil {
		t.Fatal(err)
	}
	if shotText(asset, "kind") != "sketch" || shotText(asset, "original_name") != "canvas-sketch.png" || shotText(asset, "sha256") != expectedHex {
		t.Fatalf("unexpected stored asset: %v", asset)
	}
	f, err := s.OpenMedia(id, shotText(asset, "path"))
	if err != nil {
		t.Fatal(err)
	}
	storedBytes, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(storedBytes, pngBytes) {
		t.Fatal("stored PNG bytes mismatch")
	}

	// 7. Second save with select_sketch omitted creates take 2 without changing selected_sketch.
	pngBytes2 := makeTestPNG(t, 160, 90, color.RGBA{R: 38, G: 103, B: 168, A: 255})
	form2 := url.Values{
		"csrf":     {"secret-csrf"},
		"project":  {id},
		"shot":     {sid},
		"revision": {strings.TrimSpace(jsonText(payload.Revision))},
		"image":    {makeSketchDataURL(pngBytes2)},
	}
	rec2 := postSketch(form2, "http://127.0.0.1:4444", "application/json")
	if rec2.Code != http.StatusOK {
		t.Fatalf("save sketch 2: got %d %s", rec2.Code, rec2.Body.String())
	}
	var payload2 struct {
		Revision int    `json:"revision"`
		AssetID  string `json:"asset_id"`
		Take     int    `json:"take"`
		Selected bool   `json:"selected"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload2); err != nil {
		t.Fatal(err)
	}
	if payload2.Take != 2 || payload2.Selected {
		t.Fatalf("unexpected second save payload: %+v", payload2)
	}
	reloaded2, _ := s.Load(id)
	shot2, _ := findShot(reloaded2, sid)
	if shotText(shot2, "selected_sketch") != payload.AssetID {
		t.Fatalf("unselected save overwrote selected_sketch: got %q, want %q", shotText(shot2, "selected_sketch"), payload.AssetID)
	}

	// 8. Non-JSON POST redirects cleanly back to view=sketch.
	form3 := url.Values{
		"csrf":     {"secret-csrf"},
		"project":  {id},
		"shot":     {sid},
		"revision": {strings.TrimSpace(jsonText(payload2.Revision))},
		"image":    {makeSketchDataURL(pngBytes2)},
	}
	rec3 := postSketch(form3, "http://127.0.0.1:4444", "text/html")
	if rec3.Code != http.StatusSeeOther || !strings.Contains(rec3.Header().Get("Location"), "view=sketch") {
		t.Fatalf("html redirect: got %d loc=%q", rec3.Code, rec3.Header().Get("Location"))
	}
}

func TestSketchViewAndOnionSkinUnderlays(t *testing.T) {
	s := testStore(t)
	raw := ProjectDocument{
		"title":  rawValue("Sketch Studio Film"),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("Opening wide"), "scene": rawValue("Act 1"), "duration": rawValue(4)},
			{"title": rawValue("Hero reaction"), "scene": rawValue("Act 1"), "duration": rawValue(3)},
		}),
	}
	p, err := s.CreateTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots, _ := documentShots(p)
	sid1, sid2 := shotText(shots[0], "id"), shotText(shots[1], "id")

	// Import and select a sketch on shot 1 (previous shot underlay).
	png1 := makeTestPNG(t, 128, 72, color.RGBA{R: 90, G: 110, B: 85, A: 255})
	res1, err := s.saveSketchPNG(id, sid1, documentRevision(p), png1, true)
	if err != nil {
		t.Fatal(err)
	}
	p = res1.Project

	// Import and select a keyframe and sketch on shot 2.
	kfBytes := makeTestPNG(t, 128, 72, color.RGBA{R: 40, G: 70, B: 120, A: 255})
	p, err = s.ImportMedia(id, sid2, "keyframe", "kf.png", int64(len(kfBytes)), bytes.NewReader(kfBytes), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	sh2, _ := findShot(p, sid2)
	kfID := shotText(list(sh2, "assets")[0], "id")
	p, err = s.Choose(id, sid2, "keyframe", kfID, false, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}

	sk2Bytes := makeTestPNG(t, 128, 72, color.RGBA{R: 180, G: 80, B: 60, A: 255})
	res2, err := s.saveSketchPNG(id, sid2, documentRevision(p), sk2Bytes, true)
	if err != nil {
		t.Fatal(err)
	}
	p = res2.Project

	// Attach a blocking poster record on shot 2 to verify blocking underlay priority.
	shots, _ = documentShots(p)
	shots[1]["blocking_poster"] = rawValue(ProjectDocument{"path": rawValue("media/" + sid2 + "/blocking/poster.png")})
	p["shots"] = rawValue(shots)
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeProjectDocument(dir, p); err != nil {
		dir.Close()
		t.Fatal(err)
	}
	dir.Close()

	reloaded, _ := s.Load(id)
	reloadedShots, _ := documentShots(reloaded)
	underlays := sketchUnderlays(reloaded, reloadedShots, reloadedShots[1])
	if len(underlays) != 4 {
		t.Fatalf("expected 4 underlays (blocking, keyframe, sketch, previous), got %d: %+v", len(underlays), underlays)
	}
	wantKeys := []string{"blocking", "keyframe", "sketch", "previous"}
	for i, want := range wantKeys {
		if underlays[i].Key != want {
			t.Errorf("underlay[%d].Key = %q, want %q", i, underlays[i].Key, want)
		}
		if !strings.HasPrefix(underlays[i].URL, "/media/") {
			t.Errorf("underlay[%d].URL = %q, want /media/ prefix", i, underlays[i].URL)
		}
	}

	// Render GET /?project=<id>&view=sketch&shot=<sid2>
	h := &workspaceHandler{store: s, csrf: "tok"}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "sketch", sid2, ""), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=sketch: got %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`data-sketch-editor="true"`,
		`data-sketch-canvas="true"`,
		`data-sketch-tool="brush"`,
		`data-sketch-tool="eraser"`,
		`data-sketch-tool="line"`,
		`data-sketch-tool="camera_arrow"`,
		`data-sketch-tool="action_arrow"`,
		`data-sketch-color="#27342d"`,
		`data-sketch-color="#fffef9"`,
		`data-sketch-color="#b84a32"`,
		`data-sketch-color="#2667a8"`,
		`data-sketch-color="#d49b2a"`,
		`data-sketch-guides="true"`,
		`data-sketch-underlay="true"`,
		`data-sketch-opacity="true"`,
		`data-sketch-undo="true"`,
		`data-sketch-redo="true"`,
		`data-sketch-clear="true"`,
		`data-sketch-save="true"`,
		`Previous shot · Opening wide`,
		`3D blocking poster`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("sketch page missing %q", needle)
		}
	}
	if strings.Contains(body, ` style="`) {
		t.Error("sketch page emitted inline style attribute, violating strict style-src 'self' CSP")
	}
}
