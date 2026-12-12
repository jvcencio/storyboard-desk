//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"m31labs.dev/gosx/client/jsutil"
)

type sceneRecorder struct {
	*eventScope
	root, devices, constructor             js.Value
	stream, recorder, blob                 js.Value
	events                                 *eventScope
	state, mime, extension, url, captureID string
	started                                time.Time
	request                                int
}

func (r *sceneRecorder) field(name string) js.Value {
	return query(r.root, "[data-record-"+name+"]")
}

func (r *sceneRecorder) display(state, message string) {
	r.state = state
	r.field("start").Set("disabled", state != "idle")
	r.field("stop").Set("disabled", state != "recording" && state != "requesting")
	r.field("result").Set("hidden", !r.blob.Truthy())
	r.field("save").Set("disabled", state != "preview")
	r.field("discard").Set("disabled", state != "preview")
	setText(r.field("status"), message)
}

func mountSceneAudio(parent context.Context, root js.Value) func() {
	r := &sceneRecorder{eventScope: newEventScope(parent), root: query(root, "[data-recorder]")}
	r.mountAuditions(root)
	if !r.root.Truthy() {
		return r.Dispose
	}
	r.devices = js.Global().Get("navigator").Get("mediaDevices")
	r.constructor = js.Global().Get("MediaRecorder")
	source, original := query(root, `select[name="source"]`), query(root, `select[name="parent"]`)
	syncOriginal := func(js.Value) {
		original.Set("disabled", source.Get("value").String() != "Transformed recording")
	}
	r.on(source, "change", syncOriginal)
	syncOriginal(js.Undefined())
	r.on(r.field("start"), "click", func(js.Value) { r.start() })
	r.on(r.field("stop"), "click", func(js.Value) {
		if r.state == "requesting" {
			r.request++
			r.display("idle", "Microphone request cancelled.")
		} else {
			r.stop()
		}
	})
	r.on(r.field("discard"), "click", func(js.Value) {
		if r.state == "preview" && js.Global().Call("confirm", "Discard this unsaved take?").Bool() {
			r.clearPreview()
			r.display("idle", "Ready to record.")
		}
	})
	r.on(r.field("save"), "click", func(js.Value) { r.save(false) })
	r.on(r.field("copy"), "click", func(e js.Value) {
		r.field("copy").Set("download", r.filename())
		if attr(js.Global().Get("document").Get("body"), "data-native-save") == "true" {
			e.Call("preventDefault")
			r.save(true)
		}
	})
	r.on(js.Global(), "beforeunload", func(e js.Value) {
		if r.state == "recording" || r.state == "stopping" || r.blob.Truthy() {
			e.Call("preventDefault")
			e.Set("returnValue", "")
		}
	})
	reset := func() {
		r.request++
		r.releaseMic()
		r.clearPreview()
	}
	r.on(js.Global(), "pagehide", func(js.Value) {
		reset()
		r.ready()
	})
	r.ready()
	return func() { reset(); r.Dispose() }
}

func (r *sceneRecorder) ready() {
	if !r.devices.Truthy() || r.devices.Get("getUserMedia").Type() != js.TypeFunction || r.constructor.Type() != js.TypeFunction {
		r.display("unavailable", "Microphone recording is unavailable in this window. Open the local workspace in Safari or Chrome, or import a performance below.")
		return
	}
	// Prefer lossless speech capture when the host supports it.
	for _, format := range []struct{ mime, ext string }{
		{"audio/wav", ".wav"}, {"audio/webm;codecs=pcm", ".webm"}, {"audio/mp4;codecs=alac", ".m4a"},
		{"audio/webm;codecs=opus", ".webm"}, {"audio/mp4", ".m4a"},
	} {
		if r.constructor.Call("isTypeSupported", format.mime).Bool() {
			r.mime, r.extension = format.mime, format.ext
			r.display("idle", "Microphone access is requested when you press Record.")
			return
		}
	}
	r.display("unavailable", "This recorder cannot produce a supported audio format. Import a performance below.")
}

func (r *sceneRecorder) start() {
	if r.state != "idle" {
		return
	}
	r.display("requesting", "Waiting for microphone access…")
	r.request++
	request := r.request
	constraints := map[string]any{"audio": map[string]any{"echoCancellation": false, "noiseSuppression": false, "autoGainControl": false, "channelCount": 1}, "video": false}
	acquire := r.devices.Call("getUserMedia", constraints)
	go func() {
		// A permission request cannot be aborted. Release even a late grant.
		stream, err := jsutil.AwaitPromise(acquire)
		if r.disposed || request != r.request {
			stopMicTracks(stream)
			return
		}
		if err != nil {
			r.display("idle", "Could not open the microphone. Check the input and microphone permission, then try again.")
			return
		}
		r.begin(stream)
	}()
}

func (r *sceneRecorder) begin(stream js.Value) {
	r.stream = stream
	defer func() {
		if recover() != nil {
			r.releaseMic()
			r.display("idle", "The microphone could not start recording. Check your input and try again.")
		}
	}()
	r.recorder = r.constructor.New(stream, map[string]any{"mimeType": r.mime, "audioBitsPerSecond": 192000})
	r.captureID = js.Global().Get("crypto").Call("randomUUID").String()
	r.events = newEventScope(r.ctx)
	chunks := js.Global().Get("Array").New()
	var bytes int
	r.events.on(r.recorder, "dataavailable", func(e js.Value) {
		part := e.Get("data")
		if part.Get("size").Int() > 0 {
			chunks.Call("push", part)
			bytes += part.Get("size").Int()
			if bytes >= 255<<20 {
				r.stop()
			}
		}
	})
	interrupted := false
	r.events.on(r.recorder, "error", func(js.Value) { interrupted = true; r.stop() })
	r.events.on(stream.Call("getAudioTracks").Index(0), "ended", func(js.Value) { interrupted = true; r.stop() })
	r.events.on(r.recorder, "stop", func(js.Value) {
		r.releaseMic()
		if chunks.Length() == 0 {
			setText(r.field("clock"), "")
			r.display("idle", "The microphone returned no audio. Check your input and record again.")
			return
		}
		r.blob = js.Global().Get("Blob").New(chunks, map[string]any{"type": r.mime})
		r.url = js.Global().Get("URL").Call("createObjectURL", r.blob).String()
		r.field("preview").Set("src", r.url)
		r.field("copy").Set("href", r.url)
		message := "Listen back, then save or discard this take."
		if interrupted {
			message = "The microphone was interrupted. Listen to the captured audio before saving."
		}
		r.display("preview", message)
	})
	r.started = time.Now()
	each(r.root.Get("parentElement"), "audio", func(player js.Value) { player.Call("pause") })
	r.recorder.Call("start", 500)
	r.display("recording", "Recording your delivery…")
	setText(r.field("clock"), "0:00")
	go r.clock(r.events.ctx)
}

func (r *sceneRecorder) clock(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if r.state != "recording" {
				return
			}
			seconds := int(time.Since(r.started).Seconds())
			setText(r.field("clock"), fmt.Sprintf("%d:%02d", seconds/60, seconds%60))
			// Leave room for a final chunk in the 256 MiB, 48 kHz stereo editing copy.
			if seconds >= (256<<20)/(48000*2*2)-2 {
				r.stop()
				return
			}
		}
	}
}

func (r *sceneRecorder) stop() {
	if r.state != "recording" {
		return
	}
	r.display("stopping", "Finishing the take…")
	if r.recorder.Get("state").String() != "inactive" {
		r.recorder.Call("stop")
	}
}

func stopMicTracks(stream js.Value) {
	if stream.Truthy() {
		tracks := stream.Call("getTracks")
		for i := 0; i < tracks.Length(); i++ {
			tracks.Index(i).Call("stop")
		}
	}
}

func (r *sceneRecorder) releaseMic() {
	if r.events != nil {
		r.events.Dispose()
		r.events = nil
	}
	stopMicTracks(r.stream)
	r.stream, r.recorder = js.Undefined(), js.Undefined()
}

func (r *sceneRecorder) clearPreview() {
	if r.url != "" {
		player := r.field("preview")
		player.Call("pause")
		player.Call("removeAttribute", "src")
		player.Call("load")
		r.field("copy").Call("removeAttribute", "href")
		js.Global().Get("URL").Call("revokeObjectURL", r.url)
		r.url = ""
	}
	r.blob = js.Undefined()
	setText(r.field("clock"), "")
}

func (r *sceneRecorder) filename() string {
	name := strings.TrimSpace(strings.Map(func(ch rune) rune {
		if ch < 32 || strings.ContainsRune(`/\:*?"<>|`, ch) {
			return '-'
		}
		return ch
	}, r.field("name").Get("value").String()))
	if name == "" {
		name = "Delivery " + r.started.Format("2006-01-02 15-04-05")
	}
	return name + r.extension
}

func (r *sceneRecorder) save(copyOnly bool) {
	if r.state != "preview" {
		return
	}
	data := js.Global().Get("FormData").New(r.field("fields"))
	data.Call("append", "file", r.blob, r.filename())
	data.Call("append", "capture_id", r.captureID)
	path := "/upload"
	if copyOnly {
		path = "/recording-copy"
	}
	r.display("saving", "Saving the recording…")
	work := js.Global().Call("fetch", path, map[string]any{"method": "POST", "body": data, "headers": map[string]any{"Accept": "application/json"}})
	request := r.request
	go func() {
		res, err := jsutil.AwaitPromiseContext(r.ctx, work)
		if r.disposed || request != r.request {
			return
		}
		if err != nil {
			r.display("preview", "The local workspace did not respond. Your take is here to download or save again.")
			return
		}
		if !res.Get("ok").Bool() {
			body, _ := jsutil.AwaitPromiseContext(r.ctx, res.Call("text"))
			if !r.disposed && request == r.request {
				r.display("preview", "Could not save this take. "+strings.TrimSpace(body.String()))
			}
			return
		}
		if copyOnly {
			r.display("preview", "Your take is still here. Choose Save take to add it to this scene.")
			return
		}
		r.clearPreview()
		r.display("saved", "Take saved. Reload to see it in Compare performances.")
		js.Global().Get("location").Call("replace", attr(r.root, "data-saved-url"))
	}()
}

// Keep the listening point through the page loads used to price and import takes.
// Auditioning still works in windows where session storage is unavailable.
func sceneCueStorage(cue js.Value, save bool) {
	defer func() { _ = recover() }()
	key := "sbd.scene-cue." + attr(cue, "data-audition-cue")
	storage := js.Global().Get("sessionStorage")
	if save {
		if n := cue.Get("valueAsNumber").Float(); finite(n) && n >= 0 {
			storage.Call("setItem", key, cue.Get("value"))
		}
		return
	}
	if value := storage.Call("getItem", key); value.Type() == js.TypeString {
		cue.Set("value", value)
	}
}

func (r *sceneRecorder) mountAuditions(root js.Value) {
	cue := query(root, "[data-audition-cue]")
	if cue.Truthy() && r.root.Truthy() {
		sceneCueStorage(cue, false)
		r.on(cue, "input", func(js.Value) { sceneCueStorage(cue, true) })
	}
	status := query(root, "[data-audition-status]")
	if cue.Truthy() && !r.root.Truthy() {
		refresh := func(js.Value) {
			each(root, "[data-scene-start]", func(b js.Value) {
				pressed := "false"
				if cue.Get("valueAsNumber").Float() == dataNumber(b, "scene-start") {
					pressed = "true"
				}
				b.Call("setAttribute", "aria-pressed", pressed)
			})
			setText(status, "Choose Play from cue on any take.")
		}
		r.on(cue, "input", refresh)
		each(root, "[data-scene-start]", func(b js.Value) {
			r.on(b, "click", func(js.Value) {
				each(root, "audio", func(audio js.Value) { audio.Call("pause") })
				cue.Set("value", attr(b, "data-scene-start"))
				refresh(js.Undefined())
				cue.Call("focus")
			})
		})
		refresh(js.Undefined())
	}
	each(root, "audio", func(player js.Value) {
		r.on(player, "play", func(js.Value) {
			if r.state == "recording" || r.state == "requesting" {
				player.Call("pause")
				return
			}
			if player.Get("paused").Bool() {
				return
			}
			each(root, "audio", func(other js.Value) {
				if !other.Equal(player) {
					other.Call("pause")
				}
			})
		})
	})
	each(root, "[data-performance]", func(card js.Value) {
		player, play := query(card, "audio"), query(card, "[data-audition]")
		// WebKit may defer the first seek while a preload=none player opens.
		pendingCue := -1.0
		r.on(player, "loadedmetadata", func(js.Value) {
			if pendingCue >= 0 {
				seek(player, pendingCue)
				pendingCue = -1
			}
		})
		r.on(play, "click", func(js.Value) {
			if r.state == "recording" || r.state == "requesting" {
				return
			}
			at := cue.Get("valueAsNumber").Float()
			if !finite(at) || at < 0 || at >= dataNumber(play, "duration") {
				setText(status, "Choose a cue within this take.")
				cue.Call("focus")
				return
			}
			each(root, "audio", func(other js.Value) {
				if !other.Equal(player) {
					other.Call("pause")
				}
			})
			if player.Get("readyState").Int() == 0 {
				pendingCue = at
			}
			seek(player, at)
			start := strings.TrimSuffix(fmt.Sprintf("%.3f", at), "0")
			setText(status, fmt.Sprintf("Playing %s from %s s.", query(card, "h3").Get("textContent").String(), start))
			promise := player.Call("play")
			go func() {
				if _, err := jsutil.AwaitPromiseContext(r.ctx, promise); err != nil && !r.disposed && player.Get("error").Truthy() {
					setText(status, "This take could not be played.")
				}
			}()
		})
	})
}
