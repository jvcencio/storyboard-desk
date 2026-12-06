package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/island"
	"m31labs.dev/gosx/scene"
)

func TestBlockingPrevisLegacyJSONUnchanged(t *testing.T) {
	spec := defaultBlockingScene()
	encoded := string(rawValue(spec))
	for _, forbidden := range []string{`"camera_end"`, `"dof"`, `"set_preset"`, `"move_to"`} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("default blockingScene emitted %s: %s", forbidden, encoded)
		}
	}
	merged := string(mergeBlockingScene(nil, spec))
	for _, forbidden := range []string{`"camera_end"`, `"dof"`, `"set_preset"`, `"move_to"`} {
		if strings.Contains(merged, forbidden) {
			t.Fatalf("mergeBlockingScene emitted %s for default scene: %s", forbidden, merged)
		}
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

	// Plan view renders non-shadow-casting destination + path marks for moving actors only.
	planProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	foundDest, foundPath := false, false
	for _, obj := range planProps.SceneIR().Objects {
		if obj.ID == "actor-a-dest-mark" {
			foundDest = true
			if obj.CastShadow {
				t.Fatal("actor-a-dest-mark must not cast shadows")
			}
		}
		if obj.ID == "actor-a-path-mark" {
			foundPath = true
			if obj.CastShadow {
				t.Fatal("actor-a-path-mark must not cast shadows")
			}
		}
		if obj.ID == "actor-b-dest-mark" {
			t.Fatal("static actor-b must not render a destination mark")
		}
	}
	if !foundDest || !foundPath {
		t.Fatalf("missing Plan view walk path marks: dest=%v path=%v", foundDest, foundPath)
	}
	// Camera view stays clean of Plan destination marks.
	camProps, err := blockingRender(spec, "16:9", "camera", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, obj := range camProps.SceneIR().Objects {
		if obj.ID == "actor-a-dest-mark" || obj.ID == "actor-a-path-mark" {
			t.Fatalf("Camera view must not render Plan walk mark %q", obj.ID)
		}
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
