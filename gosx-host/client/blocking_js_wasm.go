//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/blockingflow"
	"m31labs.dev/gosx/client/browser"
)

// blockingClient connects the blocking page to blockingflow.Flow. It reports
// DOM events to the flow and performs the effects the flow returns; the preview
// and capture lifecycle lives in the flow, not in flags here.
type blockingClient struct {
	*eventScope
	root, form, surface js.Value
	forms               *formState
	flow                *blockingflow.Flow
	previous            string // encoded form values the scene shows now
	dragging            bool
	debounce, readiness *time.Timer
	frameID             int
	frame               js.Func
	motion, unsubscribe js.Value
	motionCallback      js.Func
	motionCleanup       func()
	audio               *audioSpectrumController
	posterSeconds       float64
	restoreSeconds      float64
	hasRestoreSeconds   bool
}

func mountBlocking(ctx context.Context, root js.Value, forms *formState) *blockingClient {
	ui := &blockingClient{eventScope: newEventScope(ctx), root: root, form: query(root, `form[action="/blocking/save"]`),
		surface: query(root, "[data-gosx-scene3d]"), forms: forms, flow: blockingflow.New(blockingflow.Plan)}
	ui.previous = ui.values().Encode()
	ui.mountMotion()
	ui.refreshShaderControls()
	if initial := attr(root, "data-blocking-initial"); initial != "" {
		ui.previous = initial
		ui.apply(ui.flow.Changed())
	}
	changed := func(e js.Value) {
		if ui.form.Call("contains", e.Get("target")).Bool() {
			if name := e.Get("target").Get("name").String(); name == "shader_source" || name == "shader_target" || name == "camera_move" ||
				strings.HasSuffix(name, ".end_x") || strings.HasSuffix(name, ".end_z") || strings.HasSuffix(name, ".end_heading") {
				ui.refreshShaderControls()
			}
			setText(query(root, "[data-shader-diagnostic]"), "")
			setText(query(root, "#blocking-frame-feedback"), "")
			ui.apply(ui.flow.Changed())
		}
	}
	ui.on(root, "input", changed)
	ui.on(root, "change", changed)
	ui.on(root, "click", func(e js.Value) {
		if closest(e.Get("target"), "[data-add-texture]").Truthy() {
			rows := query(root, ".texture-bindings")
			row := rows.Get("lastElementChild").Call("cloneNode", true)
			name, pick := query(row, "[data-texture-name]"), query(row, "[data-texture-image]")
			parts := strings.Split(name.Get("name").String(), ".")
			index, _ := strconv.Atoi(parts[1])
			prefix := fmt.Sprintf("texture.%d.", index+1)
			name.Set("name", prefix+"name")
			name.Set("value", "")
			pick.Set("name", prefix+"image")
			pick.Set("selectedIndex", 0)
			rows.Call("appendChild", row)
			name.Call("focus")
		}
		if button := closest(e.Get("target"), "[data-shader-example]"); button.Truthy() {
			if button.Call("hasAttribute", "data-image-example").Bool() {
				query(root, "[data-texture-name]").Set("value", "storyboard")
				pick := query(root, "[data-texture-image]")
				if pick.Get("value").String() == "" {
					pick.Set("selectedIndex", 1)
				}
			}
			field := ui.field("shader_source")
			field.Set("value", attr(button, "data-shader-example"))
			field.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
			ui.setMode(blockingflow.Camera)
		}
		if closest(e.Get("target"), "[data-shader-preview]").Truthy() {
			ui.setMode(blockingflow.Camera)
		}
		if button := closest(e.Get("target"), "[data-blocking-view]"); button.Truthy() {
			ui.setMode(blockingflow.Mode(attr(button, "data-blocking-view")))
		}
		if button := closest(e.Get("target"), "[data-blocking-frame]"); button.Truthy() {
			ui.frameActors(button)
		}
		if closest(e.Get("target"), "[data-camera-copy-end]").Truthy() {
			ui.copyCameraStartToEnd()
		}
		if closest(e.Get("target"), "[data-dof-autofocus]").Truthy() {
			ui.autofocusSelectedActor()
		}
		if clearBtn := closest(e.Get("target"), "[data-actor-clear-move]"); clearBtn.Truthy() {
			ui.clearActorMove(attr(clearBtn, "data-actor-clear-move"))
		}
		if closest(e.Get("target"), "[data-blocking-capture]").Truthy() {
			effect := ui.flow.CaptureClicked(attr(root, "data-saved") == "true", forms.protects(root))
			if effect.Debounce {
				ui.hasRestoreSeconds = false
				ui.posterSeconds = 0
				if ui.motion.Truthy() && (attr(root, "data-has-shader") == "true" || attr(root, "data-has-camera-move") == "true" || attr(root, "data-has-actor-move") == "true") {
					ui.motion.Call("pause")
					// The scene clock also accounts for reduced-motion preferences.
					ui.posterSeconds = ui.surface.Get("__gosxScene3DHandle").Call("getAnimationClock").Get("timeSeconds").Float()
				}
			}
			ui.apply(effect)
		}
		if closest(e.Get("target"), "[data-blocking-capture-end]").Truthy() {
			effect := ui.flow.CaptureFor(blockingflow.CaptureEnd, attr(root, "data-saved") == "true", forms.protects(root))
			if effect.Debounce {
				ui.restoreSeconds = ui.currentShotSeconds()
				ui.hasRestoreSeconds = true
				endSeconds := ui.shotEndSeconds()
				ui.posterSeconds = endSeconds
				if ui.motion.Truthy() {
					ui.motion.Call("pause")
					ui.motion.Call("seek", endSeconds*1000)
				}
				if handle := ui.surface.Get("__gosxScene3DHandle"); handle.Truthy() && handle.Get("setAnimationClock").Type() == js.TypeFunction {
					handle.Call("setAnimationClock", map[string]any{"timeSeconds": endSeconds})
				}
				ui.syncAudioSpectrum(endSeconds)
			}
			ui.apply(effect)
		}
	})
	ui.on(ui.surface, "gosx:scene3d:commands-applied", func(e js.Value) {
		if ui.flow.CaptureTarget() == blockingflow.CaptureEnd {
			if ui.motion.Truthy() {
				ui.motion.Call("pause")
				ui.motion.Call("seek", ui.posterSeconds*1000)
			}
			if handle := ui.surface.Get("__gosxScene3DHandle"); handle.Truthy() && handle.Get("setAnimationClock").Type() == js.TypeFunction {
				handle.Call("setAnimationClock", map[string]any{"timeSeconds": ui.posterSeconds})
			}
		}
		ui.apply(ui.flow.Applied(e.Get("detail").Get("revision").Int()))
		ui.syncAudioSpectrum(ui.currentShotSeconds())
	})
	ui.on(ui.surface, "pointerdown", func(e js.Value) {
		if ui.flow.Mode() != blockingflow.Plan || e.Get("button").Int() != 0 || e.Get("target").Get("tagName").String() != "CANVAS" {
			return
		}
		e.Call("preventDefault")
		ui.dragging = true
		e.Get("target").Call("setPointerCapture", e.Get("pointerId"))
		ui.place(e, true)
	})
	ui.on(ui.surface, "pointermove", func(e js.Value) {
		if ui.dragging {
			ui.place(e, false)
		}
	})
	for _, event := range []string{"pointerup", "pointercancel", "lostpointercapture"} {
		ui.on(ui.surface, event, func(js.Value) { ui.dragging = false })
	}
	ui.waitReady(0)
	return ui
}

func (ui *blockingClient) refreshShaderControls() {
	hasSource := strings.TrimSpace(ui.field("shader_source").Get("value").String()) != ""
	moveField := ui.field("camera_move")
	hasMove := moveField.Truthy() && moveField.Get("checked").Bool()
	hasActorMove := ui.hasAnyActorMove()
	ui.root.Call("setAttribute", "data-has-shader", strconv.FormatBool(hasSource))
	ui.root.Call("setAttribute", "data-has-camera-move", strconv.FormatBool(hasMove))
	ui.root.Call("setAttribute", "data-has-actor-move", strconv.FormatBool(hasActorMove))
	if endBtn := query(ui.root, "[data-blocking-capture-end]"); endBtn.Truthy() {
		endBtn.Set("hidden", !(hasMove || hasActorMove))
	}
	if !hasSource && !hasMove && !hasActorMove && ui.motion.Truthy() {
		ui.motion.Call("pause")
	}
	noImages := query(ui.root, "[data-texture-image]").Get("options").Length() < 2
	each(ui.root, "[data-shader-example]", func(btn js.Value) {
		if btn.Call("hasAttribute", "data-image-example").Bool() {
			btn.Set("disabled", hasSource || noImages)
		} else {
			btn.Set("disabled", hasSource)
		}
	})
	ui.root.Call("setAttribute", "data-shader-frame", strconv.FormatBool(hasSource && ui.field("shader_target").Get("value").String() == "frame"))
}

func (ui *blockingClient) hasAnyActorMove() bool {
	countField := ui.field("actor_count")
	if !countField.Truthy() {
		return false
	}
	count, _ := strconv.Atoi(countField.Get("value").String())
	for i := 0; i < count; i++ {
		for _, suffix := range []string{".end_x", ".end_z", ".end_heading"} {
			f := ui.field(fmt.Sprintf("actor.%d%s", i, suffix))
			if f.Truthy() && strings.TrimSpace(f.Get("value").String()) != "" {
				return true
			}
		}
	}
	return false
}

func (ui *blockingClient) clearActorMove(index string) {
	if index == "" {
		return
	}
	for _, suffix := range []string{".end_x", ".end_z", ".end_heading"} {
		if f := ui.field("actor." + index + suffix); f.Truthy() {
			f.Set("value", "")
		}
	}
	ui.refreshShaderControls()
	ui.forms.markDirty(ui.form)
	ui.apply(ui.flow.Changed())
}

func (ui *blockingClient) copyCameraStartToEnd() {
	for _, axis := range []string{"x", "y", "z", "pan", "tilt", "lens"} {
		src, dst := ui.field("camera."+axis), ui.field("camera_end."+axis)
		if src.Truthy() && dst.Truthy() {
			dst.Set("value", src.Get("value").String())
		}
	}
	if toggle := ui.field("camera_move"); toggle.Truthy() {
		toggle.Set("checked", true)
	}
	ui.refreshShaderControls()
	ui.forms.markDirty(ui.form)
	ui.apply(ui.flow.Changed())
}

func (ui *blockingClient) autofocusSelectedActor() {
	checked := query(ui.root, `input[name="selected_actor"]:checked`)
	selVal := "0"
	if checked.Truthy() {
		selVal = checked.Get("value").String()
	}
	readFloat := func(name string) float64 {
		f := ui.field(name)
		if !f.Truthy() {
			return 0
		}
		n, _ := strconv.ParseFloat(f.Get("value").String(), 64)
		return n
	}
	var ax, ay, az float64
	if propIdx, ok := strings.CutPrefix(selVal, "prop."); ok {
		ax = readFloat("prop." + propIdx + ".x")
		az = readFloat("prop." + propIdx + ".z")
		ay = 0.9 * math.Max(0.4, readFloat("prop."+propIdx+".scale"))
	} else {
		index, _ := strconv.Atoi(selVal)
		ax = readFloat(fmt.Sprintf("actor.%d.x", index))
		az = readFloat(fmt.Sprintf("actor.%d.z", index))
		ah := readFloat(fmt.Sprintf("actor.%d.height", index))
		if ah <= 0 {
			ah = 1.75
		}
		ay = ah * 0.75
	}
	cx, cy, cz := readFloat("camera.x"), readFloat("camera.y"), readFloat("camera.z")
	dist := math.Sqrt((ax-cx)*(ax-cx) + (ay-cy)*(ay-cy) + (az-cz)*(az-cz))
	if !finite(dist) {
		dist = 7
	}
	dist = math.Max(0.5, math.Min(50, math.Round(dist*100)/100))
	if focus := ui.field("dof.focus_distance"); focus.Truthy() {
		focus.Set("value", strconv.FormatFloat(dist, 'f', 2, 64))
	}
	if toggle := ui.field("dof.enabled"); toggle.Truthy() {
		toggle.Set("checked", true)
	}
	ui.forms.markDirty(ui.form)
	ui.apply(ui.flow.Changed())
}

func (ui *blockingClient) setMode(mode blockingflow.Mode) {
	if mode == blockingflow.Plan && ui.motion.Truthy() {
		ui.motion.Call("pause")
	}
	ui.root.Call("setAttribute", "data-mode", string(mode))
	each(ui.root, "[data-blocking-view]", func(tab js.Value) {
		tab.Call("setAttribute", "aria-pressed", strconv.FormatBool(attr(tab, "data-blocking-view") == string(mode)))
	})
	ui.apply(ui.flow.ModeChanged(mode))
}

func (ui *blockingClient) frameActors(button js.Value) {
	draft := ui.values().Encode()
	feedback := query(ui.root, "#blocking-frame-feedback")
	button.Set("disabled", true)
	setText(feedback, "Framing actors…")
	go func() {
		response, err := browser.Fetch(ui.ctx, browser.FetchRequest{URL: "/blocking/frame", Method: "POST", ContentType: "application/x-www-form-urlencoded", Body: []byte(draft)})
		if ui.disposed {
			return
		}
		button.Set("disabled", false)
		if draft != ui.values().Encode() {
			setText(feedback, "The shot changed. Choose Frame actors again to use the current positions.")
			return
		}
		if err != nil || response.Status != 200 {
			message := "The camera could not be framed. Try again."
			if err == nil && response.Status == 422 {
				message = strings.TrimSpace(string(response.Body))
			}
			setText(feedback, message)
			return
		}
		camera := js.Global().Get("JSON").Call("parse", string(response.Body))
		moved := false
		for _, axis := range []string{"x", "y", "z"} {
			field := ui.field("camera." + axis)
			position := camera.Get(axis).Float()
			if field.Get("valueAsNumber").Float() != position {
				field.Set("value", strconv.FormatFloat(position, 'f', -1, 64))
				moved = true
			}
		}
		if moved {
			ui.forms.markDirty(ui.form)
			setText(feedback, "Actors framed. Save blocking to keep this camera position.")
		} else {
			setText(feedback, "The camera already frames the actors.")
		}
		ui.setMode(blockingflow.Camera)
	}()
}

func (ui *blockingClient) field(name string) js.Value {
	return ui.form.Get("elements").Call("namedItem", name)
}

// values returns the blocking form together with the stage view.
func (ui *blockingClient) values() url.Values {
	values := formValues(ui.form)
	values.Set("mode", string(ui.flow.Mode()))
	return values
}

// apply performs what the flow asked for. Effects that read the canvas run
// before this function returns, inside the animation frame that requested them.
func (ui *blockingClient) apply(effect blockingflow.Effect) {
	if ui.disposed {
		return
	}
	if effect.CancelFrame {
		ui.cancelFrame()
	}
	if effect.Status != "" {
		setText(query(ui.root, "#blocking-status"), effect.Status)
	}
	if effect.Debounce {
		if ui.debounce != nil {
			ui.debounce.Stop()
		}
		ui.debounce = time.AfterFunc(80*time.Millisecond, ui.previewDue)
	}
	if effect.Fetch {
		ui.fetch()
	}
	if effect.Frame {
		ui.requestFrame()
	}
	if effect.Save {
		ui.save(effect.SaveTarget)
	}
	if effect.Redo {
		ui.previewDue()
	}
}

func (ui *blockingClient) previewDue() {
	if !ui.disposed {
		ui.apply(ui.flow.PreviewDue(ui.form.Call("checkValidity").Bool()))
	}
}

// waitReady polls for the 3D surface. After ten seconds it reports the scene
// unavailable and keeps looking once a second, so a slow device still recovers.
func (ui *blockingClient) waitReady(attempt int) {
	if ui.disposed {
		return
	}
	if attr(ui.surface, "data-gosx-scene3d-ready") == "true" {
		ui.root.Call("setAttribute", "data-blocking-ready", "true")
		ui.apply(ui.flow.SceneReady())
		return
	}
	delay := 100 * time.Millisecond
	if attempt >= 100 {
		if attempt == 100 {
			ui.apply(ui.flow.SceneUnavailable())
		}
		delay = time.Second
	}
	ui.readiness = time.AfterFunc(delay, func() { ui.waitReady(attempt + 1) })
}

func (ui *blockingClient) fetch() {
	values := ui.values()
	current := values.Encode()
	values.Set("previous", ui.previous)
	body := []byte(values.Encode())
	go func() {
		response, err := browser.Fetch(ui.ctx, browser.FetchRequest{URL: "/blocking/preview", Method: "POST", ContentType: "application/x-www-form-urlencoded", Body: body})
		if ui.disposed {
			return
		}
		effect := ui.flow.PreviewFetched(err == nil && response.Status == 200)
		if effect.Status == blockingflow.StatusPreviewFailed && err == nil && response.Status == 422 {
			setText(query(ui.root, "[data-shader-diagnostic]"), strings.TrimSpace(string(response.Body)))
		}
		if effect.Send > 0 {
			setText(query(ui.root, "[data-shader-diagnostic]"), "")
			ui.previous = current
			commands := js.Global().Get("JSON").Call("parse", string(response.Body)).Get("commands")
			detail := map[string]any{"revision": effect.Send, "commands": commands}
			ui.surface.Call("dispatchEvent", js.Global().Get("CustomEvent").New("gosx:scene3d:commands", map[string]any{"detail": detail}))
		}
		ui.apply(effect)
	}()
}

func (ui *blockingClient) place(e js.Value, selectNearest bool) {
	canvas := query(ui.surface, "canvas")
	box := canvas.Call("getBoundingClientRect")
	x := (e.Get("clientX").Float()-box.Get("left").Float())/box.Get("width").Float()*16 - 8
	z := (e.Get("clientY").Float()-box.Get("top").Float())/box.Get("height").Float()*10 - 5
	if !finite(x) || !finite(z) {
		return // the canvas has no size yet
	}
	selected := query(ui.root, `input[name="selected_actor"]:checked`)
	selVal := "0"
	if selected.Truthy() {
		selVal = selected.Get("value").String()
	}
	if selectNearest {
		count, _ := strconv.Atoi(ui.field("actor_count").Get("value").String())
		for i := 0; i < count; i++ {
			ax, _ := strconv.ParseFloat(ui.field(fmt.Sprintf("actor.%d.x", i)).Get("value").String(), 64)
			az, _ := strconv.ParseFloat(ui.field(fmt.Sprintf("actor.%d.z", i)).Get("value").String(), 64)
			if math.Hypot(ax-x, az-z) < .6 {
				query(ui.root, fmt.Sprintf(`input[name="selected_actor"][value="%d"]`, i)).Set("checked", true)
				return
			}
		}
		if pf := ui.field("prop_count"); pf.Truthy() {
			propCount, _ := strconv.Atoi(pf.Get("value").String())
			for i := 0; i < propCount; i++ {
				px, _ := strconv.ParseFloat(ui.field(fmt.Sprintf("prop.%d.x", i)).Get("value").String(), 64)
				pz, _ := strconv.ParseFloat(ui.field(fmt.Sprintf("prop.%d.z", i)).Get("value").String(), 64)
				if math.Hypot(px-x, pz-z) < .7 {
					if radio := query(ui.root, fmt.Sprintf(`input[name="selected_actor"][value="prop.%d"]`, i)); radio.Truthy() {
						radio.Set("checked", true)
						return
					}
				}
			}
		}
	}
	fieldPrefix := fmt.Sprintf("actor.%s.", selVal)
	if propIdx, ok := strings.CutPrefix(selVal, "prop."); ok {
		fieldPrefix = "prop." + propIdx + "."
	}
	for name, n := range map[string]float64{"x": math.Max(-8, math.Min(8, x)), "z": math.Max(-5, math.Min(5, z))} {
		field := ui.field(fieldPrefix + name)
		if !field.Truthy() {
			continue
		}
		field.Set("value", strconv.FormatFloat(math.Round(n*100)/100, 'f', 2, 64))
		field.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
	}
}

// GoSX schedules its draw before commands-applied. The next animation frame
// reads that draw before WebGL discards its buffer.
func (ui *blockingClient) requestFrame() {
	ui.cancelFrame()
	waitForImages := false
	each(ui.form, "[data-texture-image]", func(pick js.Value) {
		waitForImages = waitForImages || pick.Get("value").String() != ""
	})
	start := time.Now()
	var callback js.Func
	callback = js.FuncOf(func(js.Value, []js.Value) any {
		ui.frameID = 0
		if waitForImages {
			handle := ui.surface.Get("__gosxScene3DHandle")
			stats := handle.Call("getFrameStats")
			pending := stats.Get("pendingResources").Int() > 0
			if stats.Get("failedResources").Int() > 0 || (pending && time.Since(start) > 30*time.Second) {
				callback.Release()
				ui.apply(ui.flow.FrameUnavailable("The storyboard image could not be rendered. Check the binding and retry capture."))
				return nil
			}
			if pending {
				setText(query(ui.root, "#blocking-status"), "Loading storyboard images…")
				handle.Call("setAnimationClock", map[string]any{"timeSeconds": ui.posterSeconds})
				ui.frameID = js.Global().Call("requestAnimationFrame", callback).Int()
				return nil
			}
		}
		callback.Release()
		ui.apply(ui.flow.Framed(ui.forms.protects(ui.root)))
		return nil
	})
	ui.frame = callback
	ui.frameID = js.Global().Call("requestAnimationFrame", callback).Int()
}

func (ui *blockingClient) cancelFrame() {
	if ui.frameID != 0 {
		js.Global().Call("cancelAnimationFrame", ui.frameID)
		ui.frame.Release()
		ui.frameID = 0
	}
}

func (ui *blockingClient) shotEndSeconds() float64 {
	slider := query(ui.root, "#shot-playhead")
	if slider.Truthy() {
		if parsed, err := strconv.ParseFloat(attr(slider, "max"), 64); err == nil && finite(parsed) && parsed > 0 {
			return parsed
		}
	}
	return 5
}

func (ui *blockingClient) restoreMotionAfterEndCapture() {
	if !ui.hasRestoreSeconds {
		return
	}
	at := ui.restoreSeconds
	ui.hasRestoreSeconds = false
	if ui.motion.Truthy() {
		ui.motion.Call("pause")
		ui.motion.Call("seek", at*1000)
	}
	if handle := ui.surface.Get("__gosxScene3DHandle"); handle.Truthy() && handle.Get("setAnimationClock").Type() == js.TypeFunction {
		handle.Call("setAnimationClock", map[string]any{"timeSeconds": at})
	}
	ui.syncAudioSpectrum(at)
}

// save reads the canvas now, while the frame the flow asked for is current,
// then posts it.
func (ui *blockingClient) save(target blockingflow.CaptureTarget) {
	values := formValues(ui.form)
	values.Set("time_seconds", strconv.FormatFloat(ui.posterSeconds, 'f', -1, 64))
	values.Set("image", query(ui.surface, "canvas").Call("toDataURL", "image/png").String())
	if target == blockingflow.CaptureEnd {
		ui.restoreMotionAfterEndCapture()
	}
	endpoint := "/blocking/poster"
	if target == blockingflow.CaptureEnd {
		endpoint = "/blocking/end-poster"
	}
	body := []byte(values.Encode())
	go func() {
		response, err := browser.Fetch(ui.ctx, browser.FetchRequest{URL: endpoint, Method: "POST", ContentType: "application/x-www-form-urlencoded", Body: body})
		if ui.disposed {
			return
		}
		if err != nil {
			ui.apply(ui.flow.PosterDone(false, ""))
			return
		}
		if response.Status != 200 {
			ui.apply(ui.flow.PosterDone(false, strings.TrimSpace(string(response.Body))))
			return
		}
		data := js.Global().Get("JSON").Call("parse", string(response.Body))
		rev := strconv.Itoa(data.Get("revision").Int())
		ui.field("revision").Set("value", rev)
		ui.syncOfferRevisions(rev)
		if target == blockingflow.CaptureEnd {
			ui.showEndPoster(data.Get("url"))
		} else {
			ui.showPoster(data.Get("url"))
		}
		ui.apply(ui.flow.PosterDone(true, ""))
	}()
}

func (ui *blockingClient) syncOfferRevisions(rev string) {
	for _, selector := range []string{"[data-blocking-study-offer]", "[data-blocking-end-study-offer]"} {
		if offer := query(ui.root, selector); offer.Truthy() {
			if revision := query(offer, `input[name="revision"]`); revision.Truthy() {
				revision.Set("value", rev)
			}
		}
	}
}

// showPoster displays the new poster and offers it as a composition sketch.
// A note about a sketch made from the previous poster no longer applies.
func (ui *blockingClient) showPoster(source js.Value) {
	poster := query(ui.root, ".blocking-poster:not([data-blocking-end-poster])")
	if !poster.Truthy() {
		poster = js.Global().Get("document").Call("createElement", "img")
		poster.Set("className", "blocking-poster")
		poster.Set("alt", "Saved camera blocking study")
		query(ui.root, "#blocking-status").Call("after", poster)
	}
	poster.Set("src", source)
	if note := query(ui.root, "[data-blocking-study-note]"); note.Truthy() {
		note.Call("remove")
	}
	if offer := query(ui.root, "[data-blocking-study-offer]"); offer.Truthy() {
		offer.Call("removeAttribute", "hidden")
		// Every form on the page carries the project revision, and the poster
		// request just advanced it.
		if revision := query(offer, `input[name="revision"]`); revision.Truthy() {
			revision.Set("value", ui.field("revision").Get("value"))
		}
	}
}

// showEndPoster displays the captured end-frame poster and offers it as a
// composition sketch for video transition generation.
func (ui *blockingClient) showEndPoster(source js.Value) {
	poster := query(ui.root, "[data-blocking-end-poster]")
	if !poster.Truthy() {
		poster = js.Global().Get("document").Call("createElement", "img")
		poster.Set("className", "blocking-poster")
		poster.Set("alt", "Saved end-frame camera blocking study")
		poster.Call("setAttribute", "data-blocking-end-poster", "true")
		anchor := query(ui.root, "[data-blocking-study-offer]")
		if !anchor.Truthy() {
			anchor = query(ui.root, "#blocking-status")
		}
		anchor.Call("after", poster)
	}
	poster.Set("src", source)
	if note := query(ui.root, "[data-blocking-end-study-note]"); note.Truthy() {
		note.Call("remove")
	}
	if offer := query(ui.root, "[data-blocking-end-study-offer]"); offer.Truthy() {
		offer.Call("removeAttribute", "hidden")
		if revision := query(offer, `input[name="revision"]`); revision.Truthy() {
			revision.Set("value", ui.field("revision").Get("value"))
		}
	}
}

func (ui *blockingClient) Dispose() {
	ui.disposeAudioSpectrum()
	if ui.motionCleanup != nil {
		ui.motionCleanup()
		ui.motionCleanup = nil
	}
	if ui.unsubscribe.Truthy() {
		ui.unsubscribe.Invoke()
		ui.motionCallback.Release()
		ui.unsubscribe = js.Undefined()
	}
	for _, timer := range []*time.Timer{ui.debounce, ui.readiness} {
		if timer != nil {
			timer.Stop()
		}
	}
	ui.cancelFrame()
	ui.eventScope.Dispose()
}
