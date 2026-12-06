package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"

	"m31labs.dev/gosx/engine"
	"m31labs.dev/gosx/scene"
	"m31labs.dev/gosx/scene/preview"
)

const (
	blockingHeadlessMinSide = 64
	blockingHeadlessMaxSide = 1280
)

type blockingHeadlessPreview struct {
	PNG         []byte
	Width       int
	Height      int
	Metrics     preview.FrameMetrics
	Diagnostics []engine.RenderDiagnostic
	FidelityOK  bool
}

func blockingHeadlessDefaultSize(aspect string) (int, int) {
	switch aspect {
	case "9:16":
		return 360, 640
	case "1:1":
		return 480, 480
	default:
		return 640, 360
	}
}

// renderBlockingHeadlessPNG renders a deterministic pure-Go PNG preview of the
// blocking scene from the shot camera using GoSX's headless CPU rasterizer.
func renderBlockingHeadlessPNG(spec blockingScene, aspect string, width, height int) ([]byte, error) {
	rendered, err := renderBlockingHeadlessAt(spec, aspect, width, height, 5, 0)
	if err != nil {
		return nil, err
	}
	return rendered.PNG, nil
}

// renderBlockingHeadlessAt renders a headless preview frame at atSeconds along
// the shot timeline and returns the PNG together with GoSX's honest frame
// metrics and renderer diagnostics.
func renderBlockingHeadlessAt(spec blockingScene, aspect string, width, height int, duration, atSeconds float64) (*blockingHeadlessPreview, error) {
	if width == 0 && height == 0 {
		width, height = blockingHeadlessDefaultSize(aspect)
	}
	if width < blockingHeadlessMinSide || height < blockingHeadlessMinSide ||
		width > blockingHeadlessMaxSide || height > blockingHeadlessMaxSide {
		return nil, fmt.Errorf("headless preview dimensions must be between %d and %d pixels per side", blockingHeadlessMinSide, blockingHeadlessMaxSide)
	}
	if !finite(atSeconds) || atSeconds < 0 {
		return nil, fmt.Errorf("headless preview time must be non-negative")
	}
	props, err := blockingRender(spec, aspect, "camera", nil)
	if err != nil {
		return nil, err
	}
	opts := preview.Options{
		Width:      width,
		Height:     height,
		Time:       atSeconds,
		Background: props.Background,
	}
	cam := props.Camera
	if spec.CameraEnd != nil && atSeconds > 0 {
		cam = blockingCameraAt(spec, aspect, duration, atSeconds)
	}
	// GoSX's headless CPU rasterizer applies RenderCamera.RotationX/Y directly
	// as the world-to-view rotation, the inverse of Scene3D's camera-to-world Euler.
	cam.Rotation.X = -cam.Rotation.X
	cam.Rotation.Y = -cam.Rotation.Y
	opts.Camera = &cam
	result, err := preview.Render(props, opts)
	if err != nil {
		return nil, err
	}
	metrics := preview.MeasureFrame(result.Image)
	if metrics.UniqueColors < 2 && !(spec.Shader.active() && spec.Shader.Target == "frame") {
		return nil, fmt.Errorf("headless preview rendered a blank frame (coverage=%.4f, colors=%d)", metrics.Coverage, metrics.UniqueColors)
	}
	floors := preview.DefaultFidelityFloors()
	fidelityOK := metrics.Coverage >= floors.Coverage &&
		metrics.UniqueColors >= floors.UniqueColors &&
		metrics.LuminanceVariance >= floors.LuminanceVariance

	var buf bytes.Buffer
	if err := preview.WritePNG(&buf, result); err != nil {
		return nil, err
	}
	return &blockingHeadlessPreview{
		PNG:         buf.Bytes(),
		Width:       metrics.Width,
		Height:      metrics.Height,
		Metrics:     metrics,
		Diagnostics: append([]engine.RenderDiagnostic(nil), result.Bundle.Diagnostics...),
		FidelityOK:  fidelityOK,
	}, nil
}

// blockingHeadlessPreview serves GET /blocking/headless-preview?project=...&shot=...
// with optional w, h, and t (seconds) query parameters for instant browserless PNG previews.
func (h *workspaceHandler) blockingHeadlessPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project, err := h.store.Load(q.Get("project"))
	if err != nil {
		http.Error(w, "Project unavailable", http.StatusNotFound)
		return
	}
	shot, err := findShot(project, q.Get("shot"))
	if err != nil {
		http.Error(w, "Shot unavailable", http.StatusNotFound)
		return
	}
	spec, err := readBlockingScene(shot)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var width, height int
	if rawW := q.Get("w"); rawW != "" {
		width, err = strconv.Atoi(rawW)
		if err != nil {
			http.Error(w, "Invalid preview width", http.StatusBadRequest)
			return
		}
	}
	if rawH := q.Get("h"); rawH != "" {
		height, err = strconv.Atoi(rawH)
		if err != nil {
			http.Error(w, "Invalid preview height", http.StatusBadRequest)
			return
		}
	}
	duration := blockingDuration(shot)
	var atSeconds float64
	if rawT := q.Get("t"); rawT != "" {
		atSeconds, err = strconv.ParseFloat(rawT, 64)
		if err != nil || !finite(atSeconds) || atSeconds < 0 || atSeconds > duration {
			http.Error(w, "Invalid preview time", http.StatusBadRequest)
			return
		}
	}
	rendered, err := renderBlockingHeadlessAt(spec, shotText(project, "aspect"), width, height, duration, atSeconds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Headless-Fidelity-OK", strconv.FormatBool(rendered.FidelityOK))
	w.Header().Set("X-Headless-Diagnostics-Count", strconv.Itoa(len(rendered.Diagnostics)))
	_, _ = w.Write(rendered.PNG)
}

var _ = scene.Props{}
