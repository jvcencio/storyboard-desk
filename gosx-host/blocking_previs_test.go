package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/island"
	"m31labs.dev/gosx/scene"
	"m31labs.dev/gosx/scene/preview"
)

func TestBlockingPrevisLegacyJSONUnchanged(t *testing.T) {
	spec := defaultBlockingScene()
	encoded := string(rawValue(spec))
	for _, forbidden := range []string{`"camera_end"`, `"dof"`, `"set_preset"`, `"sky_preset"`, `"move_to"`} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("default blockingScene emitted %s: %s", forbidden, encoded)
		}
	}
	merged := string(mergeBlockingScene(nil, spec))
	for _, forbidden := range []string{`"camera_end"`, `"dof"`, `"set_preset"`, `"sky_preset"`, `"move_to"`} {
		if strings.Contains(merged, forbidden) {
			t.Fatalf("mergeBlockingScene emitted %s for default scene: %s", forbidden, merged)
		}
	}
	const wantDefaultRaw = `{"version":1,"material":"selena-matte-v1","actors":[{"id":"actor-a","name":"Actor A","x":-1,"z":0,"heading":20,"height":1.75,"colour":"#bd754b"},{"id":"actor-b","name":"Actor B","x":1,"z":-0.5,"heading":-25,"height":1.8,"colour":"#56857c"}],"camera":{"x":0,"y":2.2,"z":7,"pan":0,"tilt":-8,"lens":35}}`
	if encoded != wantDefaultRaw {
		t.Fatalf("default blockingScene JSON changed:\ngot:  %s\nwant: %s", encoded, wantDefaultRaw)
	}
	const wantMergedRaw = `{"actors":[{"colour":"#bd754b","heading":20,"height":1.75,"id":"actor-a","name":"Actor A","x":-1,"z":0},{"colour":"#56857c","heading":-25,"height":1.8,"id":"actor-b","name":"Actor B","x":1,"z":-0.5}],"camera":{"lens":35,"pan":0,"tilt":-8,"x":0,"y":2.2,"z":7},"material":"selena-matte-v1","version":1}`
	if merged != wantMergedRaw {
		t.Fatalf("mergeBlockingScene changed default scene JSON:\ngot:  %s\nwant: %s", merged, wantMergedRaw)
	}
	if got := blockingPrompt(spec); got != "" {
		t.Fatalf("default scene should have empty previs prompt, got %q", got)
	}
}

func TestBlockingCameraTimelineBindMotion(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Camera = blockingCamera{X: -2, Y: 1.8, Z: 8, Pan: -15, Tilt: -6, Lens: 35}
	spec.CameraEnd = &blockingCamera{X: 2, Y: 3.0, Z: 4, Pan: 20, Tilt: -14, Lens: 70}

	plan := blockingCameraTimeline(spec, "16:9", 5)
	if plan == nil {
		t.Fatal("expected camera timeline for scene with CameraEnd")
	}
	if err := plan.Validate(); err != nil {
		t.Fatalf("invalid camera timeline: %v", err)
	}
	if len(plan.Tweens) != 6 {
		t.Fatalf("expected 6 camera tweens (x,y,z,rotationX,rotationY,fov), got %d", len(plan.Tweens))
	}

	program, err := blockingMotionProgram(5, spec, "16:9")
	if err != nil {
		t.Fatalf("blockingMotionProgram failed to bind camera timeline: %v", err)
	}
	if len(program.Bindings) == 0 {
		t.Fatal("expected motion bindings from Timeline.BindMotion")
	}

	startCam := blockingCameraAt(spec, "16:9", 5, 0)
	midCam := blockingCameraAt(spec, "16:9", 5, 2.5)
	endCam := blockingCameraAt(spec, "16:9", 5, 5)
	if math.Abs(startCam.Position.Z-8) > 1e-6 || math.Abs(endCam.Position.Z-4) > 1e-6 {
		t.Fatalf("unexpected camera Z endpoints: start=%v end=%v", startCam.Position.Z, endCam.Position.Z)
	}
	if !(midCam.Position.Z < startCam.Position.Z && midCam.Position.Z > endCam.Position.Z) {
		t.Fatalf("expected mid camera Z between 8 and 4, got %v", midCam.Position.Z)
	}
	wantEndFOV := spec.CameraEnd.verticalFOV(blockingAspect("16:9"))
	if math.Abs(endCam.FOV-wantEndFOV) > 1e-4 {
		t.Fatalf("end FOV = %v, want %v", endCam.FOV, wantEndFOV)
	}
	wantEndRotY := spec.CameraEnd.Pan * math.Pi / 180
	if math.Abs(endCam.Rotation.Y-wantEndRotY) > 1e-6 {
		t.Fatalf("end rotationY = %v, want %v", endCam.Rotation.Y, wantEndRotY)
	}
}

func TestBlockingDOFAndACESTonemap(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Camera.Lens = 50
	spec.DOF = &blockingDOF{Enabled: true, FocusDistance: 6.5, FStop: 2.0}

	camProps, err := blockingRender(spec, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	if camProps.ControlZoom == nil || !*camProps.ControlZoom || camProps.ControlPan == nil || !*camProps.ControlPan {
		t.Fatal("expected ControlZoom and ControlPan enabled on blocking stage")
	}
	effects := camProps.SceneIR().PostEffects
	if len(effects) != 2 {
		t.Fatalf("expected [DOF, TonemapACES], got %d effects: %+v", len(effects), effects)
	}
	dofIR, ok := effects[0].(scene.DOFIR)
	if !ok || math.Abs(dofIR.FocusDistance-6.5) > 1e-4 || dofIR.Aperture <= 0 || dofIR.MaxBlur <= 0 {
		t.Fatalf("unexpected DOF effect: %+v", effects[0])
	}
	toneIR, ok := effects[1].(scene.TonemapIR)
	if !ok || toneIR.Mode != "aces" || math.Abs(toneIR.Exposure-1.0) > 1e-4 {
		t.Fatalf("unexpected Tonemap effect: %+v", effects[1])
	}

	// Stopping down to f/11 must reduce optical blur strength.
	stopped := spec
	stopped.DOF = &blockingDOF{Enabled: true, FocusDistance: 6.5, FStop: 11.0}
	stoppedProps, err := blockingRender(stopped, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	stoppedDOF := stoppedProps.SceneIR().PostEffects[0].(scene.DOFIR)
	if !(stoppedDOF.Aperture < dofIR.Aperture && stoppedDOF.MaxBlur < dofIR.MaxBlur) {
		t.Fatalf("expected f/11 to blur less than f/2.0: f/2=%+v f/11=%+v", dofIR, stoppedDOF)
	}

	// Changing DOF parameters while active should emit an in-place patch command.
	cmds := blockingPreviewCommands(camProps, stoppedProps)
	foundPatch := false
	for _, cmd := range cmds {
		if cmd.Kind == scene.CommandSetPostEffectParams {
			foundPatch = true
		}
		if cmd.Kind == scene.CommandSetPostEffects {
			t.Fatal("expected in-place SetPostEffectParamsCommand instead of rebuilding post chain")
		}
	}
	if !foundPatch {
		t.Fatal("expected CommandSetPostEffectParams when focus/f-stop changed")
	}

	// Plan view does not apply Camera DOF post-processing.
	planProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(planProps.SceneIR().PostEffects) != 0 {
		t.Fatalf("plan view should not attach DOF PostFX, got %+v", planProps.SceneIR().PostEffects)
	}
}

func TestBlockingSetPresetsAndSelenaMaterials(t *testing.T) {
	cache := blockingSetMaterials()
	if cache.err != nil {
		t.Fatalf("failed to decode sets.sel.json: %v", cache.err)
	}
	for _, preset := range []string{"porch", "street", "desert", "night"} {
		mat, ok := cache.materials[preset]
		if !ok || mat.FragmentWGSL == "" || mat.FragmentGLSL == "" {
			t.Fatalf("set preset %q missing compiled WGSL/GLES shaders", preset)
		}
		spec := defaultBlockingScene()
		spec.SetPreset = preset
		props, err := blockingRender(spec, "16:9", "camera", nil)
		if err != nil {
			t.Fatalf("blockingRender(%s): %v", preset, err)
		}
		wire, err := json.Marshal(props.SceneIR())
		if err != nil {
			t.Fatal(err)
		}
		wantMat := blockingSetLooks[preset].materialName
		if !bytes.Contains(wire, []byte(wantMat)) {
			t.Fatalf("preset %q did not bind Selena material %q", preset, wantMat)
		}
		if props.Background != blockingSetLooks[preset].backdrop {
			t.Fatalf("preset %q background = %q, want %q", preset, props.Background, blockingSetLooks[preset].backdrop)
		}
	}
}

func TestBlockingInSceneLabelsAndEditorUI(t *testing.T) {
	spec := defaultBlockingScene()
	spec.SetPreset = "porch"
	spec.CameraEnd = &blockingCamera{X: 0, Y: 2.2, Z: 4.5, Pan: 10, Tilt: -8, Lens: 50}
	spec.DOF = &blockingDOF{Enabled: true, FocusDistance: 5.5, FStop: 2.8}

	planProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(planProps.TextAtlases) != 1 || planProps.TextAtlases[0].ID != "actor-badges" || len(planProps.TextAtlases[0].Labels) != 2 {
		t.Fatalf("unexpected TextAtlases: %+v", planProps.TextAtlases)
	}
	if err := planProps.TextAtlases[0].Validate(); err != nil {
		t.Fatalf("invalid actor badge atlas: %v", err)
	}
	planIR := planProps.SceneIR()
	foundBadge := false
	for _, obj := range planIR.Objects {
		if obj.ID == "actor-a-badge-mark" {
			foundBadge = true
			if obj.CastShadow {
				t.Fatal("actor badge mark must not cast shadows")
			}
		}
	}
	if !foundBadge {
		t.Fatal("missing in-scene actor-a-badge-mark")
	}
	foundSlate := false
	for _, h := range planIR.HTML {
		if h.ID == "stage-slate" && strings.Contains(h.HTML, "RANCH PORCH") && strings.Contains(h.HTML, "50mm") {
			foundSlate = true
		}
	}
	if !foundSlate {
		t.Fatalf("missing stage-slate Text3D in Plan view: %+v", planIR.HTML)
	}

	// Render full editor HTML and confirm all Phase 2 controls are present.
	f := newBlockingFixture(t)
	project, shot := f.load()
	shot["blocking_scene"] = mergeBlockingScene(shot["blocking_scene"], spec)
	page := workspacePage{project: project, shot: shot, csrf: "tok", view: "blocking"}
	html := gosx.RenderHTML(page.blockingEditor(island.NewRenderer("/client/assets")))
	for _, want := range []string{
		`data-has-camera-move="true"`,
		`name="set_preset"`,
		`name="camera_move"`,
		`data-camera-copy-end="true"`,
		`name="camera_end.lens"`,
		`name="dof.enabled"`,
		`data-dof-autofocus="true"`,
		`name="dof.focus_distance"`,
		`name="dof.f_stop"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("blocking editor HTML missing %s", want)
		}
	}
}

func TestBlockingPrevisSaveValidationAndPromptLegend(t *testing.T) {
	f := newBlockingFixture(t)
	r := f.post("/blocking/save", func(v url.Values) {
		v.Set("set_preset", "desert")
		v.Set("camera_move", "true")
		v.Set("camera_end.x", "1.5")
		v.Set("camera_end.y", "2.8")
		v.Set("camera_end.z", "4.5")
		v.Set("camera_end.pan", "15")
		v.Set("camera_end.tilt", "-12")
		v.Set("camera_end.lens", "65")
		v.Set("dof.enabled", "true")
		v.Set("dof.focus_distance", "5.2")
		v.Set("dof.f_stop", "2.0")
	})
	if r.Code != 303 {
		t.Fatalf("save previs fields: %d %.300s", r.Code, r.Body.String())
	}
	saved := f.scene()
	if saved.SetPreset != "desert" || saved.CameraEnd == nil || saved.CameraEnd.Lens != 65 || !saved.DOF.active() || saved.DOF.FStop != 2.0 {
		t.Fatalf("unexpected saved previs scene: %+v", saved)
	}

	// Reject out-of-range previs parameters without mutating the project.
	for _, bad := range []struct{ key, val string }{
		{"set_preset", "volcano"},
		{"camera_end.lens", "500"},
		{"dof.focus_distance", "0.1"},
		{"dof.f_stop", "0.5"},
	} {
		resp := f.post("/blocking/save", func(v url.Values) { v.Set(bad.key, bad.val) })
		if resp.Code != 400 || !strings.Contains(resp.Body.String(), `aria-invalid="true"`) {
			t.Fatalf("invalid %s=%s was not rejected: %d", bad.key, bad.val, resp.Code)
		}
	}

	// Capture a poster at t=2.5s (allowed because CameraEnd is active) and promote to sketch.
	poster := blockingTestPoster(t, 7)
	if resp := f.post("/blocking/poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(poster))
		v.Set("time_seconds", "2.5")
	}); resp.Code != 200 {
		t.Fatalf("poster capture during camera move: %d %s", resp.Code, resp.Body.String())
	}
	if resp := f.post("/blocking/sketch", nil); resp.Code != 303 {
		t.Fatalf("promote poster to sketch: %d %s", resp.Code, resp.Body.String())
	}
	project, shot := f.load()
	if got := number(object(shot, "blocking_poster"), "time_seconds"); got != 2.5 {
		t.Fatalf("poster time_seconds = %v, want 2.5", got)
	}
	legend := blockingLegend(shot)
	for _, want := range []string{"open arid desert", "Camera move:", "dolly in", "truck right", "crane up", "pan left", "zoom in from 35mm to 65mm", "Optical depth of field: 36mm 35mm lens at f/2 focused at 5.2 m."} {
		if !strings.Contains(legend, want) {
			t.Fatalf("blockingLegend missing %q:\n%s", want, legend)
		}
	}
	prompts := promptPackage(project, shot, "manual")
	if !strings.Contains(shotText(prompts, "composition"), "open arid desert") || !strings.Contains(shotText(prompts, "enhancement"), "dolly in") {
		t.Fatalf("promptPackage did not inherit previs legend:\n%s", jsonText(prompts))
	}

	// Clearing previs options removes them from stored JSON.
	r = f.post("/blocking/save", func(v url.Values) {
		v.Set("set_preset", "studio")
		v.Del("camera_move")
		v.Del("dof.enabled")
	})
	if r.Code != 303 {
		t.Fatalf("clear previs fields: %d %s", r.Code, r.Body.String())
	}
	_, shot = f.load()
	raw := string(shot["blocking_scene"])
	for _, forbidden := range []string{`"camera_end"`, `"dof"`, `"set_preset"`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("cleared previs scene retained %s: %s", forbidden, raw)
		}
	}
}

func TestBlockingActorWalkTimelineDestMarksAndTransport(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Actors[0].MoveTo = &blockingActorMove{X: 0, Z: 0, Heading: 0}

	// Timeline generation and smooth sampling on shot-actors.
	plan := blockingActorTimeline(spec, 5)
	if plan == nil {
		t.Fatal("expected actor timeline when MoveTo is set")
	}
	if err := plan.Validate(); err != nil {
		t.Fatalf("invalid actor timeline: %v", err)
	}
	if len(plan.Tweens) != 5 {
		t.Fatalf("expected 5 actor tweens (mark x/z/rotationY + badge x/z), got %d", len(plan.Tweens))
	}
	midCmds, err := plan.Sample(2.5)
	if err != nil {
		t.Fatalf("actor timeline Sample(2.5): %v", err)
	}
	if len(midCmds) == 0 {
		t.Fatal("expected sampled commands at t=2.5s")
	}

	// Binds cleanly to shot-motion both with actor-only motion and combined with CameraEnd.
	actorOnlyProg, err := blockingMotionProgram(5, spec, "16:9")
	if err != nil {
		t.Fatalf("blockingMotionProgram (actor-only): %v", err)
	}
	if len(actorOnlyProg.Bindings) == 0 {
		t.Fatal("expected motion bindings for actor-only walk timeline")
	}
	combinedSpec := spec
	combinedSpec.CameraEnd = &blockingCamera{X: 1, Y: 2.2, Z: 5, Pan: 5, Tilt: -8, Lens: 50}
	combinedProg, err := blockingMotionProgram(5, combinedSpec, "16:9")
	if err != nil {
		t.Fatalf("blockingMotionProgram (camera+actor): %v", err)
	}
	if len(combinedProg.Bindings) <= len(actorOnlyProg.Bindings) {
		t.Fatalf("expected combined camera+actor bindings > actor-only (%d vs %d)", len(combinedProg.Bindings), len(actorOnlyProg.Bindings))
	}

	// Plan view renders non-shadow-casting Overlay destination rings + scene.Ribbon trails for moving actors only.
	planProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	planIR := planProps.SceneIR()
	foundDest, foundPath := false, false
	for _, obj := range planIR.Objects {
		if obj.ID == "actor-a-dest-mark" {
			foundDest = true
			if obj.CastShadow || obj.ReceiveShadow {
				t.Fatalf("actor-a-dest-mark must not cast or receive shadows: %+v", obj)
			}
			if obj.Overlay != "always" || obj.Y != 0 {
				t.Fatalf("actor-a-dest-mark expected Overlay=always at Y=0, got overlay=%q Y=%v", obj.Overlay, obj.Y)
			}
		}
		if obj.ID == "actor-a-path-mark" {
			t.Fatal("actor-a-path-mark should lower as a scene.Ribbon, not a stretched mesh")
		}
		if obj.ID == "actor-b-dest-mark" {
			t.Fatal("static actor-b must not render a destination mark")
		}
	}
	for _, rib := range planIR.Ribbons {
		if rib.ID == "actor-a-path-mark" {
			foundPath = true
			if rib.Overlay != "always" || rib.Color != spec.Actors[0].Colour {
				t.Fatalf("unexpected actor-a-path-mark ribbon: %+v", rib)
			}
		}
		if rib.ID == "actor-b-path-mark" {
			t.Fatal("static actor-b must not render a walk ribbon")
		}
	}
	if !foundDest || !foundPath {
		t.Fatalf("missing Plan view walk path marks: dest=%v path=%v", foundDest, foundPath)
	}
	// Camera view stays clean of Plan destination marks and ribbons.
	camProps, err := blockingRender(spec, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	camIR := camProps.SceneIR()
	for _, obj := range camIR.Objects {
		if obj.ID == "actor-a-dest-mark" || obj.ID == "actor-a-path-mark" {
			t.Fatalf("Camera view must not render Plan walk mark %q", obj.ID)
		}
	}
	if len(camIR.Ribbons) != 0 {
		t.Fatalf("Camera view must not render Plan ribbons, got %+v", camIR.Ribbons)
	}

	// Prompt and legend phrasing.
	wantPhrase := "Actor A moves from stage left to center"
	if phrase := blockingActorMovePhrase(spec); !strings.Contains(phrase, wantPhrase) {
		t.Fatalf("blockingActorMovePhrase = %q, want %q", phrase, wantPhrase)
	}
	if prompt := blockingPrompt(spec); !strings.Contains(prompt, wantPhrase) {
		t.Fatalf("blockingPrompt = %q, want %q", prompt, wantPhrase)
	}

	// Editor HTML includes actor end-mark inputs, Jump to Start/End buttons, and zero inline styles.
	f := newBlockingFixture(t)
	project, shot := f.load()
	shot["blocking_scene"] = mergeBlockingScene(shot["blocking_scene"], spec)
	page := workspacePage{project: project, shot: shot, csrf: "tok", view: "blocking"}
	html := gosx.RenderHTML(page.blockingEditor(island.NewRenderer("/client/assets")))
	for _, want := range []string{
		`data-has-actor-move="true"`,
		`name="actor.0.end_x"`,
		`name="actor.0.end_z"`,
		`name="actor.0.end_heading"`,
		`data-actor-clear-move="0"`,
		`data-shot-jump="start"`,
		`Jump to Start (0s)`,
		`data-shot-jump="end"`,
		`Jump to End`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("blocking editor HTML missing %q", want)
		}
	}
	if strings.Contains(html, ` style="`) {
		t.Fatal("blocking editor HTML must not emit inline style attributes")
	}

	// Full HTTP save, validation, poster capture at end frame, legend propagation, and clear.
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("actor.0.end_x", "0")
		v.Set("actor.0.end_z", "0")
		v.Set("actor.0.end_heading", "0")
	}); resp.Code != 303 {
		t.Fatalf("save actor walk path: %d %.300s", resp.Code, resp.Body.String())
	}
	saved := f.scene()
	if saved.Actors[0].MoveTo == nil || saved.Actors[0].MoveTo.X != 0 || saved.Actors[1].MoveTo != nil {
		t.Fatalf("unexpected saved actor moves: %+v", saved.Actors)
	}
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("actor.0.end_x", "99")
	}); resp.Code != 400 || !strings.Contains(resp.Body.String(), `aria-invalid="true"`) {
		t.Fatalf("out-of-range actor.0.end_x was not rejected: %d", resp.Code)
	}
	poster := blockingTestPoster(t, 7)
	if resp := f.post("/blocking/poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(poster))
		v.Set("time_seconds", "5")
	}); resp.Code != 200 {
		t.Fatalf("poster capture at end of actor walk: %d %s", resp.Code, resp.Body.String())
	}
	if resp := f.post("/blocking/sketch", nil); resp.Code != 303 {
		t.Fatalf("promote actor-walk poster to sketch: %d %s", resp.Code, resp.Body.String())
	}
	project, shot = f.load()
	if got := number(object(shot, "blocking_poster"), "time_seconds"); got != 5 {
		t.Fatalf("poster time_seconds = %v, want 5", got)
	}
	if legend := blockingLegend(shot); !strings.Contains(legend, wantPhrase) {
		t.Fatalf("blockingLegend missing %q:\n%s", wantPhrase, legend)
	}
	if resp := f.post("/blocking/save", func(v url.Values) {
		v.Set("actor.0.end_x", "")
		v.Set("actor.0.end_z", "")
		v.Set("actor.0.end_heading", "")
	}); resp.Code != 303 {
		t.Fatalf("clear actor walk path: %d %s", resp.Code, resp.Body.String())
	}
	_, shot = f.load()
	if strings.Contains(string(shot["blocking_scene"]), `"move_to"`) {
		t.Fatalf("cleared actor walk path retained move_to: %s", shot["blocking_scene"])
	}
}

func TestBlockingOverlayGizmosAndRibbonMotionTrails(t *testing.T) {
	spec := defaultBlockingScene()
	spec.Actors[0].MoveTo = &blockingActorMove{X: 2.5, Z: -1.5, Heading: 45}
	spec.Camera = blockingCamera{X: -2.0, Y: 2.2, Z: 6.5, Pan: -10, Tilt: -8, Lens: 35}
	spec.CameraEnd = &blockingCamera{X: 1.5, Y: 2.6, Z: 3.5, Pan: 15, Tilt: -10, Lens: 50}

	planProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	planIR := planProps.SceneIR()

	// Verify all Plan-view guide/mark gizmos use Scene3D's post-depth Overlay render
	// phase at Y=0 without height-offset workarounds, and never cast or receive shadows.
	wantOverlays := map[string]bool{
		"stage-marks":        false,
		"actor-a-mark":       false,
		"actor-b-mark":       false,
		"actor-a-badge-mark": false,
		"actor-b-badge-mark": false,
		"actor-a-dest-mark":  false,
		"camera-end-mark":    false,
	}
	for _, obj := range planIR.Objects {
		if _, tracked := wantOverlays[obj.ID]; !tracked {
			continue
		}
		wantOverlays[obj.ID] = true
		if obj.Overlay != "always" {
			t.Errorf("Plan gizmo %q overlay = %q, want \"always\"", obj.ID, obj.Overlay)
		}
		if obj.Y != 0 {
			t.Errorf("Plan gizmo %q retained Y-offset %v, want 0", obj.ID, obj.Y)
		}
		if obj.CastShadow || obj.ReceiveShadow {
			t.Errorf("Plan gizmo %q shadow flags cast=%v receive=%v, want false/false", obj.ID, obj.CastShadow, obj.ReceiveShadow)
		}
	}
	for id, seen := range wantOverlays {
		if !seen {
			t.Errorf("Plan view missing expected Overlay gizmo %q", id)
		}
	}

	// Verify Camera view uses Overlay="bias" on floor marks so figures still occlude them naturally.
	camProps, err := blockingRender(spec, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, obj := range camProps.SceneIR().Objects {
		if obj.ID == "stage-marks" || obj.ID == "actor-a-mark" || obj.ID == "actor-a-badge-mark" {
			if obj.Overlay != "bias" || obj.Y != 0 || obj.CastShadow || obj.ReceiveShadow {
				t.Errorf("Camera mark %q expected Overlay=bias Y=0 no-shadow, got overlay=%q Y=%v cast=%v receive=%v",
					obj.ID, obj.Overlay, obj.Y, obj.CastShadow, obj.ReceiveShadow)
			}
		}
		if obj.ID == "camera-end-mark" {
			t.Fatal("Camera view must not render Plan camera-end-mark")
		}
	}

	// Verify both actor walk path and camera motion path emit smooth scene.Ribbon trails.
	ribbons := map[string]scene.RibbonIR{}
	for _, r := range planIR.Ribbons {
		ribbons[r.ID] = r
	}
	actorRibbon, ok := ribbons["actor-a-path-mark"]
	if !ok {
		t.Fatalf("missing actor-a-path-mark ribbon in %+v", planIR.Ribbons)
	}
	if actorRibbon.Overlay != "always" || actorRibbon.Count != blockingRibbonPointSamples || actorRibbon.HeadWidth <= actorRibbon.TailWidth {
		t.Fatalf("unexpected actor ribbon config: %+v", actorRibbon)
	}
	actorPts, err := scene.DecodeRibbonPoints(actorRibbon.Points)
	if err != nil || len(actorPts) != blockingRibbonPointSamples {
		t.Fatalf("decode actor ribbon points: len=%d err=%v", len(actorPts), err)
	}
	if math.Abs(actorPts[0].X-2.5) > 1e-5 || math.Abs(actorPts[0].Z+1.5) > 1e-5 || actorPts[0].Y != 0 {
		t.Fatalf("actor ribbon head point = %+v, want (2.5, 0, -1.5)", actorPts[0])
	}
	lastPt := actorPts[len(actorPts)-1]
	if math.Abs(lastPt.X-spec.Actors[0].X) > 1e-5 || math.Abs(lastPt.Z-spec.Actors[0].Z) > 1e-5 || lastPt.Y != 0 {
		t.Fatalf("actor ribbon tail point = %+v, want (%v, 0, %v)", lastPt, spec.Actors[0].X, spec.Actors[0].Z)
	}

	camRibbon, ok := ribbons["camera-path-mark"]
	if !ok {
		t.Fatalf("missing camera-path-mark ribbon in %+v", planIR.Ribbons)
	}
	if camRibbon.Overlay != "always" || camRibbon.Color != blockingCameraAccentColour || camRibbon.Count != blockingRibbonPointSamples {
		t.Fatalf("unexpected camera ribbon config: %+v", camRibbon)
	}
	camPts, err := scene.DecodeRibbonPoints(camRibbon.Points)
	if err != nil || len(camPts) != blockingRibbonPointSamples {
		t.Fatalf("decode camera ribbon points: len=%d err=%v", len(camPts), err)
	}
	if math.Abs(camPts[0].X-1.5) > 1e-5 || math.Abs(camPts[0].Z-3.5) > 1e-5 ||
		math.Abs(camPts[len(camPts)-1].X+2.0) > 1e-5 || math.Abs(camPts[len(camPts)-1].Z-6.5) > 1e-5 {
		t.Fatalf("unexpected camera ribbon endpoints: head=%+v tail=%+v", camPts[0], camPts[len(camPts)-1])
	}

	// Moving an actor destination or camera end in Plan view patches ribbon points in place.
	movedSpec := spec
	movedActors := append([]blockingActor(nil), spec.Actors...)
	movedActors[0].MoveTo = &blockingActorMove{X: 3.2, Z: -2.0, Heading: 45}
	movedSpec.Actors = movedActors
	movedSpec.CameraEnd = &blockingCamera{X: 2.2, Y: 2.6, Z: 3.0, Pan: 15, Tilt: -10, Lens: 50}
	movedPlan, err := blockingRender(movedSpec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	cmds := blockingPreviewCommands(planProps, movedPlan)
	patchedRibbons := map[string]bool{}
	for _, cmd := range cmds {
		if cmd.Kind == scene.CommandSetRibbonPoints {
			patchedRibbons[cmd.ObjectID] = true
		}
	}
	if !patchedRibbons["actor-a-path-mark"] || !patchedRibbons["camera-path-mark"] {
		t.Fatalf("expected CommandSetRibbonPoints for actor and camera trails, got patched=%v cmds=%+v", patchedRibbons, cmds)
	}

	// Verify scene3d-ribbon runtime chunk is staged and served with brotli compression.
	manifest, err := editorManifest()
	if err != nil {
		t.Fatalf("editorManifest: %v", err)
	}
	ribbonAsset, ok := manifest.Runtime.Features["scene3d-ribbon"]
	if !ok || ribbonAsset.File == "" || ribbonAsset.BrotliSize <= 0 || ribbonAsset.GzipSize <= 0 {
		t.Fatalf("manifest missing precompressed scene3d-ribbon feature chunk: %+v", ribbonAsset)
	}
	h := &workspaceHandler{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/client/assets/runtime/"+ribbonAsset.File, nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("serving scene3d-ribbon chunk failed: status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}

func TestBlockingSkyHorizonTintPresetsAndHeadlessPreview(t *testing.T) {
	// Default Studio Cyc + auto sky leaves Environment.Sky nil so default SceneIR is clean.
	studioDefault, err := blockingRender(defaultBlockingScene(), "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	if studioDefault.SceneIR().Environment.Sky != nil {
		t.Fatalf("default studio scene emitted unexpected Sky: %+v", studioDefault.SceneIR().Environment.Sky)
	}

	// Exterior set presets automatically populate matching physical Sky + HorizonTint,
	// while explicit sky_preset="studio" forces a flat Studio Neutral cyclorama.
	porchAuto := defaultBlockingScene()
	porchAuto.SetPreset = "porch"
	porchProps, err := blockingRender(porchAuto, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	porchSky := porchProps.SceneIR().Environment.Sky
	if porchSky == nil || porchSky.Mode != "physical" || porchSky.HorizonTint == "" || porchSky.HorizonTintStrength <= 0 {
		t.Fatalf("porch auto sky missing physical HorizonTint: %+v", porchSky)
	}
	porchFlat := porchAuto
	porchFlat.SkyPreset = "studio"
	porchFlatProps, err := blockingRender(porchFlat, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	if porchFlatProps.SceneIR().Environment.Sky != nil {
		t.Fatalf("explicit studio neutral sky should clear Environment.Sky, got %+v", porchFlatProps.SceneIR().Environment.Sky)
	}

	// Explicit atmospheric presets populate HorizonTint, ZenithDarken, fallback stops, and Night stars.
	for _, tc := range []struct {
		preset   string
		wantTint string
		wantStar bool
	}{
		{"golden", "#ff6a2a", false},
		{"overcast", "#d4dce6", false},
		{"dusk", "#ff7a45", false},
		{"night", "#284066", true},
	} {
		spec := defaultBlockingScene()
		spec.Light = "key-right"
		spec.SkyPreset = tc.preset
		camProps, err := blockingRender(spec, "16:9", "camera", nil)
		if err != nil {
			t.Fatalf("blockingRender(%s): %v", tc.preset, err)
		}
		sky := camProps.SceneIR().Environment.Sky
		if sky == nil || sky.Mode != "physical" || sky.HorizonTint != tc.wantTint || sky.HorizonTintStrength <= 0 || sky.ZenithDarken <= 0 {
			t.Fatalf("sky preset %q = %+v, want tint %q", tc.preset, sky, tc.wantTint)
		}
		if sky.TopColor == "" || sky.HorizonColor == "" || sky.BottomColor == "" {
			t.Fatalf("sky preset %q did not populate fallback gradient stops: %+v", tc.preset, sky)
		}
		if (sky.Night != nil) != tc.wantStar {
			t.Fatalf("sky preset %q Night = %+v, wantStar=%v", tc.preset, sky.Night, tc.wantStar)
		}
		// Sun horizontal bearing aligns with the shot's key light so shadows agree with the horizon glow.
		keyDir := blockingKeyLight(spec)
		dotXZ := sky.SunDirection.X*keyDir.X + sky.SunDirection.Z*keyDir.Z
		if dotXZ <= 0 {
			t.Fatalf("sky preset %q sun direction %+v does not align with key light %+v", tc.preset, sky.SunDirection, keyDir)
		}
		// Plan view keeps Environment.Sky nil for crisp orthographic floor staging, and shows preset on stage-slate.
		planProps, err := blockingRender(spec, "16:9", "plan", nil)
		if err != nil {
			t.Fatal(err)
		}
		if planProps.SceneIR().Environment.Sky != nil {
			t.Fatalf("plan view should not attach physical Sky dome: %+v", planProps.SceneIR().Environment.Sky)
		}

		// Headless pure-Go PNG preview renders cleanly and meets fidelity floors.
		pngBytes, err := renderBlockingHeadlessPNG(spec, "16:9", 320, 180)
		if err != nil {
			t.Fatalf("renderBlockingHeadlessPNG(%s): %v", tc.preset, err)
		}
		metrics := preview.MeasureFrame(decodeRGBA(t, pngBytes))
		floors := preview.DefaultFidelityFloors()
		if metrics.Coverage < floors.Coverage || metrics.UniqueColors < floors.UniqueColors || metrics.LuminanceVariance < floors.LuminanceVariance {
			t.Fatalf("headless preview for sky %q failed fidelity floors: %+v", tc.preset, metrics)
		}
	}

	// Editor HTML exposes name="sky_preset" with zero inline styles; HTTP save/validate/legend/clear round-trips cleanly.
	f := newBlockingFixture(t)
	project, shot := f.load()
	page := workspacePage{project: project, shot: shot, csrf: "tok", view: "blocking"}
	html := gosx.RenderHTML(page.blockingEditor(island.NewRenderer("/client/assets")))
	if !strings.Contains(html, `name="sky_preset"`) || !strings.Contains(html, `Golden Sunset`) {
		t.Fatalf("blocking editor HTML missing sky_preset selector")
	}
	if strings.Contains(html, ` style="`) {
		t.Fatal("blocking editor HTML emitted inline style attribute")
	}

	if resp := f.post("/blocking/save", func(v url.Values) { v.Set("sky_preset", "mars") }); resp.Code != 400 {
		t.Fatalf("invalid sky_preset should return 400, got %d", resp.Code)
	}
	if resp := f.post("/blocking/save", func(v url.Values) { v.Set("sky_preset", "golden") }); resp.Code != 303 {
		t.Fatalf("save sky_preset=golden: %d %s", resp.Code, resp.Body.String())
	}
	if got := f.scene().SkyPreset; got != "golden" {
		t.Fatalf("saved SkyPreset = %q, want golden", got)
	}
	f.capture(blockingTestPoster(t, 12))
	if resp := f.post("/blocking/sketch", nil); resp.Code != 303 {
		t.Fatalf("promote golden-sky poster: %d", resp.Code)
	}
	_, shot = f.load()
	if legend := blockingLegend(shot); !strings.Contains(legend, "Golden-hour sunset sky with warm amber horizon glow.") {
		t.Fatalf("blockingLegend missing sky atmosphere phrase:\n%s", legend)
	}

	// Resetting sky_preset to "auto" removes sky_preset from stored JSON so default scenes stay byte-identical.
	if resp := f.post("/blocking/save", func(v url.Values) { v.Set("sky_preset", "auto") }); resp.Code != 303 {
		t.Fatalf("reset sky_preset=auto: %d", resp.Code)
	}
	_, shot = f.load()
	if strings.Contains(string(shot["blocking_scene"]), `"sky_preset"`) {
		t.Fatalf("auto sky_preset leaked into stored JSON: %s", shot["blocking_scene"])
	}
	if gotCompact := string(rawValue(object(shot, "blocking_scene"))); gotCompact != string(mergeBlockingScene(nil, defaultBlockingScene())) {
		t.Fatalf("reset scene JSON differs from default:\ngot:  %s\nwant: %s", gotCompact, mergeBlockingScene(nil, defaultBlockingScene()))
	}
}
