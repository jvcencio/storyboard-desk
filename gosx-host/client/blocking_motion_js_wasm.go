//go:build js && wasm

package main

import (
	"math"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/blockingflow"
	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/scene"
)

const audioSpectrumWidth = 64

type audioSpectrumSample struct {
	timeSeconds    float64
	low, mid, high float32
}

type audioSpectrumController struct {
	fetched, fetching, created bool
	durationSeconds            float64
	frames                     []audioSpectrumSample
	writer                     *scene.TextureWriter
	bins                       []float32
	buf                        []byte
	retry                      *time.Timer
}

// The GoSX transport owns playback and applies the scene clock. The range
// control seeks that transport and displays its state without a second timer.
func (ui *blockingClient) mountMotion() {
	slider := query(ui.root, "#shot-playhead")
	output := query(ui.root, "[data-shot-time]")
	first := query(ui.root, "[data-gosx-transport-action]")
	connect := func() {
		if ui.motion.Truthy() {
			return
		}
		gosx := js.Global().Get("__gosx")
		if !gosx.Truthy() || !gosx.Get("motion").Truthy() || gosx.Get("motion").Get("transport").Type() != js.TypeFunction {
			return
		}
		ui.motion = gosx.Get("motion").Call("transport", attr(first, "data-gosx-transport"))
		if !ui.motion.Truthy() {
			return
		}
		if at := slider.Get("valueAsNumber").Float(); at > 0 {
			ui.motion.Call("seek", at*1000)
		}
		duration := " / " + attr(slider, "max") + " s"
		ui.motionCallback = js.FuncOf(func(_ js.Value, args []js.Value) any {
			seconds := args[0].Get("time").Float() / 1000
			slider.Set("valueAsNumber", seconds)
			label := strconv.FormatFloat(seconds, 'f', 2, 64)
			slider.Call("setAttribute", "aria-valuetext", label+" seconds")
			setText(output, label+duration)
			ui.syncAudioSpectrum(seconds)
			return nil
		})
		ui.unsubscribe = ui.motion.Call("subscribe", ui.motionCallback)
		slider.Set("disabled", false)
		ui.syncAudioSpectrum(ui.currentShotSeconds())
	}
	connect()
	if !ui.motion.Truthy() {
		// GoSX enables its semantic buttons when its lazy transport mounts.
		callback := js.FuncOf(func(js.Value, []js.Value) any { connect(); return nil })
		observer := js.Global().Get("MutationObserver").New(callback)
		observer.Call("observe", first, map[string]any{"attributes": true, "attributeFilter": []any{"disabled"}})
		ui.motionCleanup = func() { observer.Call("disconnect"); callback.Release() }
	}
	ui.on(slider, "input", func(js.Value) {
		if ui.motion.Truthy() {
			ui.cancelMotionCapture()
			at := slider.Get("valueAsNumber").Float()
			ui.motion.Call("pause")
			ui.motion.Call("seek", at*1000)
			ui.syncAudioSpectrum(at)
		}
	})
	ui.on(query(ui.root, ".blocking-motion .shader-actions"), "click", func(e js.Value) {
		if jump := closest(e.Get("target"), "[data-shot-jump]"); jump.Truthy() {
			ui.cancelMotionCapture()
			targetSeconds := 0.0
			if attr(jump, "data-shot-jump") == "end" {
				if parsed, err := strconv.ParseFloat(attr(slider, "max"), 64); err == nil && finite(parsed) && parsed > 0 {
					targetSeconds = parsed
				}
			}
			if ui.motion.Truthy() {
				ui.motion.Call("pause")
				ui.motion.Call("seek", targetSeconds*1000)
			}
			ui.syncAudioSpectrum(targetSeconds)
			return
		}
		if closest(e.Get("target"), "[data-gosx-transport-action]").Truthy() {
			ui.cancelMotionCapture()
		}
	})
}

func (ui *blockingClient) currentShotSeconds() float64 {
	slider := query(ui.root, "#shot-playhead")
	if !slider.Truthy() {
		return 0
	}
	v := slider.Get("valueAsNumber").Float()
	if !finite(v) || v < 0 {
		return 0
	}
	return v
}

func (ui *blockingClient) shaderBindsSpectrum() bool {
	if attr(ui.root, "data-mode") != string(blockingflow.Camera) {
		return false
	}
	field := ui.field("shader_source")
	if !field.Truthy() {
		return false
	}
	src := field.Get("value").String()
	return strings.Contains(src, "spectrum") && strings.Contains(src, "r16float")
}

func (ui *blockingClient) ensureDataTextureChunkURL() {
	chunkURL := attr(ui.root, "data-scene3d-data-texture-url")
	if chunkURL == "" {
		return
	}
	doc := js.Global().Get("document")
	for _, selector := range []string{`script[data-gosx-script="feature-scene3d"]`, `script[data-gosx-script="bootstrap"]`} {
		tag := query(doc, selector)
		if !tag.Truthy() {
			continue
		}
		dataset := tag.Get("dataset")
		if dataset.Truthy() && !dataset.Get("gosxScene3dDataTextureUrl").Truthy() {
			dataset.Set("gosxScene3dDataTextureUrl", chunkURL)
		}
	}
}

func (ui *blockingClient) syncAudioSpectrum(atSeconds float64) {
	if ui.disposed || !ui.shaderBindsSpectrum() || attr(ui.root, "data-has-soundtrack") != "true" {
		return
	}
	projectID := attr(ui.root, "data-project-id")
	if projectID == "" {
		return
	}
	if ui.audio == nil {
		ui.audio = &audioSpectrumController{
			bins: make([]float32, audioSpectrumWidth),
			buf:  make([]byte, 0, audioSpectrumWidth*2),
		}
	}
	ctrl := ui.audio
	if !ctrl.fetched && !ctrl.fetching {
		ctrl.fetching = true
		endpoint := "/music/waveform?project=" + url.QueryEscape(projectID)
		go func() {
			resp, err := browser.Fetch(ui.ctx, browser.FetchRequest{URL: endpoint, Method: "GET"})
			if ui.disposed {
				return
			}
			ctrl.fetching = false
			ctrl.fetched = true
			if err != nil || resp.Status != 200 || len(resp.Body) == 0 {
				return
			}
			parsed := js.Global().Get("JSON").Call("parse", string(resp.Body))
			if !parsed.Truthy() {
				return
			}
			if dur := parsed.Get("duration_seconds"); dur.Type() == js.TypeNumber {
				ctrl.durationSeconds = dur.Float()
			}
			spec := parsed.Get("spectrum")
			if !spec.Truthy() {
				return
			}
			n := spec.Length()
			if n <= 0 {
				return
			}
			frames := make([]audioSpectrumSample, 0, n)
			for i := 0; i < n; i++ {
				item := spec.Index(i)
				frames = append(frames, audioSpectrumSample{
					timeSeconds: item.Get("time_seconds").Float(),
					low:         float32(item.Get("low").Float()),
					mid:         float32(item.Get("mid").Float()),
					high:        float32(item.Get("high").Float()),
				})
			}
			ctrl.frames = frames
			ui.writeAudioSpectrum(ui.currentShotSeconds())
		}()
		return
	}
	if len(ctrl.frames) == 0 {
		return
	}
	ui.writeAudioSpectrum(atSeconds)
}

func (ui *blockingClient) writeAudioSpectrum(atSeconds float64) {
	ctrl := ui.audio
	if ui.disposed || ctrl == nil || len(ctrl.frames) == 0 || !ui.shaderBindsSpectrum() {
		return
	}
	ui.ensureDataTextureChunkURL()
	if ctrl.writer == nil {
		mountID := attr(ui.surface, "id")
		if mountID == "" {
			mountID = "blocking-stage"
			ui.surface.Set("id", mountID)
		}
		ctrl.writer = scene.NewTextureWriter(mountID)
	}
	if !ctrl.writer.Prepare() {
		if ctrl.retry == nil {
			ctrl.retry = time.AfterFunc(80*time.Millisecond, func() {
				if ui.audio != nil {
					ui.audio.retry = nil
				}
				ui.writeAudioSpectrum(ui.currentShotSeconds())
			})
		}
		return
	}
	if !ctrl.created {
		applied, err := ctrl.writer.Create("spectrum", audioSpectrumWidth, 1, scene.TextureR16Float)
		if err != nil || !applied {
			return
		}
		ctrl.created = true
	}
	low, mid, high := sampleAudioBands(ctrl.frames, ctrl.durationSeconds, atSeconds)
	fillSpectrumRow(ctrl.bins, low, mid, high, atSeconds)
	ctrl.buf = scene.AppendFloat16(ctrl.buf[:0], ctrl.bins)
	_, _ = ctrl.writer.WriteTexture("spectrum", audioSpectrumWidth, 1, scene.TextureR16Float, ctrl.buf, 0, 0)
}

func sampleAudioBands(frames []audioSpectrumSample, duration, atSeconds float64) (low, mid, high float32) {
	n := len(frames)
	if n == 0 {
		return 0, 0, 0
	}
	if n == 1 {
		return frames[0].low, frames[0].mid, frames[0].high
	}
	t := atSeconds
	if !finite(t) || t < 0 {
		t = 0
	}
	if duration > 0 && t > duration {
		t = math.Mod(t, duration)
	}
	if t <= frames[0].timeSeconds {
		return frames[0].low, frames[0].mid, frames[0].high
	}
	last := frames[n-1]
	if t >= last.timeSeconds {
		return last.low, last.mid, last.high
	}
	// Binary search for the surrounding spectrum frames.
	lo, hi := 0, n-1
	for lo+1 < hi {
		m := (lo + hi) / 2
		if frames[m].timeSeconds <= t {
			lo = m
		} else {
			hi = m
		}
	}
	a, b := frames[lo], frames[hi]
	span := b.timeSeconds - a.timeSeconds
	alpha := float32(0)
	if span > 1e-6 {
		alpha = float32(math.Max(0, math.Min(1, (t-a.timeSeconds)/span)))
	}
	lerp := func(x, y float32) float32 { return x + (y-x)*alpha }
	return lerp(a.low, b.low), lerp(a.mid, b.mid), lerp(a.high, b.high)
}

func fillSpectrumRow(bins []float32, low, mid, high float32, atSeconds float64) {
	n := len(bins)
	if n == 0 {
		return
	}
	for i := 0; i < n; i++ {
		u := float64(i) / float64(max(1, n-1))
		// Smooth triangular band weights centered at 0.0 (low), 0.5 (mid), 1.0 (high).
		wLow := math.Max(0, 1.0-u*2.0)
		wMid := math.Max(0, 1.0-math.Abs(u-0.5)*2.0)
		wHigh := math.Max(0, (u-0.5)*2.0)
		base := float64(low)*wLow + float64(mid)*wMid + float64(high)*wHigh
		ripple := 1.0 + 0.14*math.Sin(u*math.Pi*11.0+atSeconds*4.5)
		v := base * ripple
		if v < 0 {
			v = 0
		}
		if v > 1.5 {
			v = 1.5
		}
		bins[i] = float32(v)
	}
	// Preserve exact anchor readings at texel 0 (low), mid, and maxX (high).
	bins[0] = low
	bins[n/2] = mid
	bins[n-1] = high
}

func (ui *blockingClient) disposeAudioSpectrum() {
	if ui.audio == nil {
		return
	}
	if ui.audio.retry != nil {
		ui.audio.retry.Stop()
		ui.audio.retry = nil
	}
	if ui.audio.writer != nil {
		ui.audio.writer.Dispose()
		ui.audio.writer = nil
	}
	ui.audio = nil
}

func (ui *blockingClient) cancelMotionCapture() {
	switch ui.flow.Capture() {
	case blockingflow.CaptureRequested, blockingflow.CaptureArmed, blockingflow.CaptureFraming:
		ui.apply(ui.flow.Changed())
	}
}
