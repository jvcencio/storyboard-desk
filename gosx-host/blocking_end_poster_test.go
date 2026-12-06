package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/blockingflow"
)

func TestBlockingFlowCaptureEndTarget(t *testing.T) {
	flow := blockingflow.New(blockingflow.Camera)
	flow.SceneReady()

	eff := flow.CaptureFor(blockingflow.CaptureEnd, true, false)
	if !eff.Debounce || flow.Capture() != blockingflow.CaptureRequested || flow.CaptureTarget() != blockingflow.CaptureEnd {
		t.Fatalf("expected end capture requested, got %+v target=%q", eff, flow.CaptureTarget())
	}
	eff = flow.PreviewDue(true)
	if !eff.Fetch {
		t.Fatalf("expected fetch, got %+v", eff)
	}
	eff = flow.PreviewFetched(true)
	if eff.Send == 0 || flow.Capture() != blockingflow.CaptureArmed {
		t.Fatalf("expected armed capture, got %+v", eff)
	}
	eff = flow.Applied(eff.Send)
	if !eff.Frame || flow.Capture() != blockingflow.CaptureFraming {
		t.Fatalf("expected framing, got %+v", eff)
	}
	eff = flow.Framed(false)
	if !eff.Save || eff.SaveTarget != blockingflow.CaptureEnd || eff.Status != blockingflow.StatusSavingEnd {
		t.Fatalf("expected save end target, got %+v", eff)
	}
	eff = flow.PosterDone(true, "")
	if eff.Status != blockingflow.StatusEndPosterSaved || flow.Capture() != blockingflow.CaptureIdle || flow.CaptureTarget() != "" {
		t.Fatalf("expected end poster saved idle state, got %+v target=%q", eff, flow.CaptureTarget())
	}
}

func TestBlockingEndPosterCaptureStalenessAndSketchImport(t *testing.T) {
	f := newBlockingFixture(t)

	// Save a static scene (no camera move, no actor move).
	if resp := f.post("/blocking/save", nil); resp.Code != http.StatusSeeOther {
		t.Fatalf("save static blocking: status %d: %s", resp.Code, resp.Body.String())
	}
	// End-frame poster capture must reject when there is no motion.
	pngStart := blockingTestPoster(t, 11)
	pngEnd := blockingTestPoster(t, 77)
	if resp := f.post("/blocking/end-poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngEnd))
	}); resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for static scene end-poster, got %d: %s", resp.Code, resp.Body.String())
	}

	// Import and approve a finished starter keyframe so we can verify end-sketch
	// import never revokes or alters the approved keyframe.
	project, _ := f.load()
	keyPNG := blockingTestPoster(t, 33)
	project, err := f.store.ImportMedia(f.id, f.sid, "keyframe", "approved-start.png", int64(len(keyPNG)), strings.NewReader(string(keyPNG)), documentRevision(project), "", "")
	if err != nil {
		t.Fatal(err)
	}
	shot, _ := findShot(project, f.sid)
	keyID := shotText(list(shot, "assets")[0], "id")
	project, err = f.store.Choose(f.id, f.sid, "keyframe", keyID, true, documentRevision(project))
	if err != nil {
		t.Fatal(err)
	}
	shot, _ = findShot(project, f.sid)
	if !imageApproved(project, shot) {
		t.Fatal("expected starter keyframe to be approved")
	}

	// Enable CameraEnd motion and save.
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("camera_move", "true")
		v.Set("camera_end.x", "2.5")
		v.Set("camera_end.y", "1.8")
		v.Set("camera_end.z", "3.5")
		v.Set("camera_end.pan", "-12")
		v.Set("camera_end.tilt", "2")
		v.Set("camera_end.lens", "50")
	}); resp.Code != http.StatusSeeOther {
		t.Fatalf("save moving blocking: status %d: %s", resp.Code, resp.Body.String())
	}

	// Capture start poster and end poster.
	if resp := f.post("/blocking/poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngStart))
		v.Set("time_seconds", "0")
	}); resp.Code != http.StatusOK {
		t.Fatalf("capture start poster: status %d: %s", resp.Code, resp.Body.String())
	}

	// Invalid CSRF must be rejected on /blocking/end-poster.
	if resp := f.post("/blocking/end-poster", func(v url.Values) {
		v.Set("csrf", "wrong-token")
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngEnd))
	}); resp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad csrf, got %d", resp.Code)
	}

	endResp := f.post("/blocking/end-poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngEnd))
		v.Set("time_seconds", "5")
	})
	if endResp.Code != http.StatusOK {
		t.Fatalf("capture end poster: status %d: %s", endResp.Code, endResp.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(endResp.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode end-poster json: %v", err)
	}
	if urlStr, _ := payload["url"].(string); !strings.Contains(urlStr, "/blocking/end-") {
		t.Fatalf("expected end poster media URL, got %q", urlStr)
	}

	project, shot = f.load()
	endPoster, state := blockingEndPoster(project, shot)
	if state != blockingPosterCurrent || shotText(endPoster, "frame_role") != "end" {
		t.Fatalf("expected current end poster, got state=%v poster=%v", state, endPoster)
	}

	// Import end poster as composition sketch.
	if resp := f.post("/blocking/end-sketch", nil); resp.Code != http.StatusSeeOther {
		t.Fatalf("import end sketch: status %d: %s", resp.Code, resp.Body.String())
	}

	project, shot = f.load()
	if !imageApproved(project, shot) || shotText(shot, "selected_keyframe") != keyID {
		t.Fatalf("importing end-frame sketch broke approved keyframe: selected=%q approved=%v", shotText(shot, "selected_keyframe"), imageApproved(project, shot))
	}
	endStudy := blockingStudy(shot, blockingEndStudyJob(endPoster))
	if endStudy == nil {
		t.Fatal("expected end-frame blocking sketch take to be created")
	}
	if shotText(endStudy, "kind") != "sketch" || shotText(endStudy, "original_name") != "blocking-end-study.png" {
		t.Fatalf("unexpected end study asset: kind=%q name=%q", shotText(endStudy, "kind"), shotText(endStudy, "original_name"))
	}
	if shotText(object(endStudy, "blocking_study"), "frame_role") != "end" {
		t.Fatalf("expected blocking_study.frame_role=end, got %v", object(endStudy, "blocking_study"))
	}

	// Verify cloudImages labels the end-frame study clearly.
	foundEndLabel := false
	for _, img := range cloudImages(project) {
		if shotText(img, "id") == shotText(endStudy, "id") {
			if strings.Contains(shotText(img, "label"), "end frame") {
				foundEndLabel = true
			}
		}
	}
	if !foundEndLabel {
		t.Fatal("expected cloudImages to label end-frame blocking sketch clearly")
	}

	// Editing the blocking scene must mark blocking_end_poster stale and block re-import.
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("camera_move", "true")
		v.Set("camera_end.x", "3.0")
		v.Set("camera_end.y", "1.8")
		v.Set("camera_end.z", "3.5")
		v.Set("camera_end.pan", "-12")
		v.Set("camera_end.tilt", "2")
		v.Set("camera_end.lens", "50")
	}); resp.Code != http.StatusSeeOther {
		t.Fatalf("edit blocking scene: status %d: %s", resp.Code, resp.Body.String())
	}
	project, shot = f.load()
	if _, state := blockingEndPoster(project, shot); state != blockingPosterStale {
		t.Fatalf("expected stale end poster after scene edit, got state=%v", state)
	}
	if resp := f.post("/blocking/end-sketch", nil); resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 importing stale end poster, got %d: %s", resp.Code, resp.Body.String())
	}
}

func TestBlockingEndPosterHostedRBAC(t *testing.T) {
	for _, path := range []string{"/blocking/end-poster", "/blocking/end-sketch"} {
		role, ok := hostedRouteRequiredRole(path)
		if !ok || role != roleEditor {
			t.Fatalf("hostedRouteRequiredRole(%q) = (%q, %v), want (%q, true)", path, role, ok, roleEditor)
		}
	}
}

func TestCloudVideoFirstAndLastFrameTransitionAndMoneySafety(t *testing.T) {
	s, c, fake, id, sid, startID := cloudFixture(t)
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	// Approve the starter keyframe.
	p, err = s.Choose(id, sid, "keyframe", startID, true, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	// Import an end-frame sketch take.
	endPNG := blockingTestPoster(t, 99)
	p, err = s.ImportMedia(id, sid, "sketch", "blocking-end-study.png", int64(len(endPNG)), strings.NewReader(string(endPNG)), documentRevision(p), "End-frame study", "")
	if err != nil {
		t.Fatal(err)
	}
	shot, _ := findShot(p, sid)
	assets := list(shot, "assets")
	endID := shotText(assets[len(assets)-1], "id")
	endRelPath := shotText(assets[len(assets)-1], "path")

	// 1. Model without last_frame support (falModel) must reject end_asset.
	if _, err := c.Prepare(id, sid, documentRevision(p), ProjectDocument{
		"kind":       rawValue("video"),
		"model":      rawValue(falModel),
		"prompt":     rawValue("Camera glides to end pose."),
		"duration":   rawValue(8),
		"resolution": rawValue("720p"),
		"end_asset":  rawValue(endID),
	}); err == nil {
		t.Fatal("expected falModel to reject end_asset")
	}

	// 2. OpenRouter video model whose catalog entry lacks last_frame must reject end_asset.
	origCatalog := cloneDocument(c.catalog)
	videos := list(c.catalog, "videos")
	for i := range videos {
		if shotText(videos[i], "id") == videoModels[0] {
			videos[i]["supported_frame_images"] = rawValue([]string{"first_frame"})
		}
	}
	c.catalog["videos"] = rawValue(videos)
	if _, err := c.Prepare(id, sid, documentRevision(p), ProjectDocument{
		"kind":       rawValue("video"),
		"model":      rawValue(videoModels[0]),
		"prompt":     rawValue("Camera glides to end pose."),
		"duration":   rawValue(8),
		"resolution": rawValue("720p"),
		"end_asset":  rawValue(endID),
	}); err == nil {
		t.Fatal("expected video model without last_frame capability to reject end_asset")
	}
	c.catalog = origCatalog

	// 3. Prepare a valid first_frame + last_frame quote on a last_frame-capable Veo 3.1 model.
	q, err := c.Prepare(id, sid, documentRevision(p), ProjectDocument{
		"kind":       rawValue("video"),
		"model":      rawValue(videoModels[0]),
		"prompt":     rawValue("Smooth dolly from start pose to end pose."),
		"duration":   rawValue(8),
		"resolution": rawValue("720p"),
		"end_asset":  rawValue(endID),
	})
	if err != nil {
		t.Fatalf("prepare first+last frame video quote: %v", err)
	}
	refs := list(q, "refs")
	if len(refs) != 2 {
		t.Fatalf("expected 2 refs (first_frame + last_frame), got %d", len(refs))
	}
	if shotText(refs[0], "role") != "first_frame" || shotText(refs[1], "role") != "last_frame" || shotText(refs[1], "id") != endID {
		t.Fatalf("unexpected ref roles/ids: %+v", refs)
	}
	if shotText(q, "basis") == directionBasis(p, shot) {
		t.Fatal("expected end_asset to be bound into quote basis")
	}

	// 4. Tampering with the end_asset bytes on disk must fail Submit before any spend.
	endDiskPath := filepath.Join(s.path, id, endRelPath)
	if err := os.WriteFile(endDiskPath, []byte("tampered-end-frame"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Submit(shotText(q, "id"), true); err == nil {
		t.Fatal("expected tampered end_asset to be rejected on Submit")
	}
	if fake.videos != 0 || len(c.jobs) != 0 {
		t.Fatal("tampered end_asset committed spend or submitted job")
	}

	// Restore clean end_asset bytes and submit cleanly.
	if err := os.WriteFile(endDiskPath, endPNG, 0600); err != nil {
		t.Fatal(err)
	}
	job, err := c.Submit(shotText(q, "id"), true)
	if err != nil {
		t.Fatalf("submit valid first+last frame video quote: %v", err)
	}
	jobRefs := list(job, "refs")
	if len(jobRefs) != 2 || shotText(jobRefs[0], "snapshot") == "" || shotText(jobRefs[1], "snapshot") == "" {
		t.Fatalf("expected both frame snapshots to be recorded, got %+v", jobRefs)
	}

	// 5. Verify CloudService.body emits both first_frame and last_frame.
	body, err := c.body(job)
	if err != nil {
		t.Fatalf("build provider body: %v", err)
	}
	frameImages := list(body, "frame_images")
	if len(frameImages) != 2 {
		t.Fatalf("expected 2 frame_images in provider payload, got %d", len(frameImages))
	}
	if shotText(frameImages[0], "frame_type") != "first_frame" || shotText(frameImages[1], "frame_type") != "last_frame" {
		t.Fatalf("expected first_frame + last_frame, got %q and %q", shotText(frameImages[0], "frame_type"), shotText(frameImages[1], "frame_type"))
	}
	if !strings.Contains(string(frameImages[1]["image_url"]), "data:image/png;base64,") {
		t.Fatalf("expected base64 PNG data URI for last_frame, got %s", string(frameImages[1]["image_url"]))
	}

	// 6. Tampering with the saved snapshot on disk must fail body() before provider call.
	if err := s.writeAux("", "cloud/"+shotText(jobRefs[1], "snapshot"), []byte("corrupted-snapshot")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.body(job); err == nil {
		t.Fatal("expected corrupted last_frame snapshot to be rejected by body()")
	}
}

func TestBlockingAndGenerateViewsZeroInlineStyle(t *testing.T) {
	f := newBlockingFixture(t)
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("camera_move", "true")
		v.Set("camera_end.x", "2")
		v.Set("camera_end.y", "1.7")
		v.Set("camera_end.z", "4")
		v.Set("camera_end.pan", "-8")
		v.Set("camera_end.tilt", "0")
		v.Set("camera_end.lens", "45")
	}); resp.Code != http.StatusSeeOther {
		t.Fatalf("save moving blocking: %d", resp.Code)
	}
	pngEnd := blockingTestPoster(t, 55)
	if resp := f.post("/blocking/end-poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngEnd))
	}); resp.Code != http.StatusOK {
		t.Fatalf("capture end poster: %d", resp.Code)
	}

	// Render blocking view and check HTML + zero inline style.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/?project="+url.QueryEscape(f.id)+"&view=blocking&shot="+url.QueryEscape(f.sid), nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET blocking view: %d", rec.Code)
	}
	blockingHTML := rec.Body.String()
	if strings.Contains(blockingHTML, " style=\"") {
		t.Fatal("blocking view contains inline style attribute")
	}
	for _, want := range []string{"Capture end-frame poster", "Use end poster as composition sketch", `data-blocking-capture-end="true"`, `data-blocking-end-poster="true"`} {
		if !strings.Contains(blockingHTML, want) {
			t.Fatalf("blocking view missing %q", want)
		}
	}

	// Render generate view and check End frame selector + zero inline style.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/?project="+url.QueryEscape(f.id)+"&view=generate&shot="+url.QueryEscape(f.sid), nil)
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET generate view: %d", rec.Code)
	}
	genHTML := rec.Body.String()
	if strings.Contains(genHTML, " style=\"") {
		t.Fatal("generate view contains inline style attribute")
	}
	for _, want := range []string{`name="end_asset"`, `data-last-frame="true"`, "None (single-frame video)"} {
		if !strings.Contains(genHTML, want) {
			t.Fatalf("generate view missing %q", want)
		}
	}
}
