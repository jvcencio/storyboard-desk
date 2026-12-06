package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"m31labs.dev/gosx/scene/preview"
)

func decodeRGBA(t *testing.T, data []byte) *image.RGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	b := img.Bounds()
	rgba := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}
	return rgba
}

func TestRenderBlockingHeadlessPNG(t *testing.T) {
	spec := defaultBlockingScene()
	pngBytes, err := renderBlockingHeadlessPNG(spec, "16:9", 320, 180)
	if err != nil {
		t.Fatalf("renderBlockingHeadlessPNG: %v", err)
	}
	img := decodeRGBA(t, pngBytes)
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
		t.Fatalf("unexpected dimensions: %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
	metrics := preview.MeasureFrame(img)
	floors := preview.DefaultFidelityFloors()
	if metrics.Coverage < floors.Coverage || metrics.UniqueColors < floors.UniqueColors || metrics.LuminanceVariance < floors.LuminanceVariance {
		t.Fatalf("headless preview appears blank or flat: %+v", metrics)
	}

	// Preset and DOF renders produce distinct, valid non-blank PNGs.
	night := defaultBlockingScene()
	night.SetPreset = "night"
	night.DOF = &blockingDOF{Enabled: true, FocusDistance: 7.0, FStop: 2.0}
	nightBytes, err := renderBlockingHeadlessPNG(night, "9:16", 180, 320)
	if err != nil {
		t.Fatalf("night headless render: %v", err)
	}
	nightImg := decodeRGBA(t, nightBytes)
	if nightImg.Bounds().Dx() != 180 || nightImg.Bounds().Dy() != 320 {
		t.Fatalf("unexpected portrait dimensions: %dx%d", nightImg.Bounds().Dx(), nightImg.Bounds().Dy())
	}
	if bytes.Equal(pngBytes, nightBytes) {
		t.Fatal("night portrait render matched studio landscape bytes")
	}

	// Sampling an animated camera move at t=0 vs t=5 produces different frames.
	moving := defaultBlockingScene()
	moving.CameraEnd = &blockingCamera{X: 2.5, Y: 3.0, Z: 3.5, Pan: 25, Tilt: -14, Lens: 55}
	frame0, err := renderBlockingHeadlessAt(moving, "16:9", 240, 135, 5, 0)
	if err != nil {
		t.Fatalf("t=0 render: %v", err)
	}
	frameEnd, err := renderBlockingHeadlessAt(moving, "16:9", 240, 135, 5, 5)
	if err != nil {
		t.Fatalf("t=5 render: %v", err)
	}
	if bytes.Equal(frame0.PNG, frameEnd.PNG) {
		t.Fatal("animated camera move produced identical frames at t=0 and t=5")
	}

	// Out-of-bounds sizes are rejected cleanly.
	if _, err := renderBlockingHeadlessPNG(spec, "16:9", 16, 16); err == nil {
		t.Fatal("expected error for tiny headless preview dimensions")
	}
	if _, err := renderBlockingHeadlessPNG(spec, "16:9", 4096, 4096); err == nil {
		t.Fatal("expected error for oversized headless preview dimensions")
	}
}

func TestBlockingHeadlessPreviewHTTPHandler(t *testing.T) {
	f := newBlockingFixture(t)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/blocking/headless-preview?project="+f.id+"&shot="+f.sid+"&w=320&h=180", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /blocking/headless-preview: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if rec.Header().Get("X-Headless-Fidelity-OK") != "true" {
		t.Fatalf("expected X-Headless-Fidelity-OK=true, got %q", rec.Header().Get("X-Headless-Fidelity-OK"))
	}
	img := decodeRGBA(t, rec.Body.Bytes())
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
		t.Fatalf("HTTP PNG size = %dx%d, want 320x180", img.Bounds().Dx(), img.Bounds().Dy())
	}

	// Out-of-range time returns 400; missing project returns 404.
	badTime := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/blocking/headless-preview?project="+f.id+"&shot="+f.sid+"&t=99", nil)
	recBad := httptest.NewRecorder()
	f.handler.ServeHTTP(recBad, badTime)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range time status = %d, want 400", recBad.Code)
	}
	missing := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/blocking/headless-preview?project=no-such-project&shot=first", nil)
	recMiss := httptest.NewRecorder()
	f.handler.ServeHTTP(recMiss, missing)
	if recMiss.Code != http.StatusNotFound {
		t.Fatalf("missing project status = %d, want 404", recMiss.Code)
	}
}
