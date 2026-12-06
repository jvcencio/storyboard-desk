//go:build browser

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientStoryboardTextures(t *testing.T) {
	store := testStore(t)
	project, err := store.Create("Image blocking", "A figure crosses the platform.", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	id, sid := shotText(project, "id"), shotText(list(project, "shots")[0], "id")
	plate := image.NewRGBA(image.Rect(0, 0, 160, 90))
	paint := func(box image.Rectangle, c color.RGBA) {
		draw.Draw(plate, box, image.NewUniform(c), image.Point{}, draw.Src)
	}
	paint(plate.Bounds(), color.RGBA{83, 138, 172, 255})
	paint(image.Rect(0, 55, 160, 90), color.RGBA{57, 75, 77, 255})
	paint(image.Rect(108, 11, 128, 30), color.RGBA{247, 204, 118, 255})
	paint(image.Rect(28, 33, 43, 64), color.RGBA{169, 71, 53, 255})
	var data bytes.Buffer
	if err = png.Encode(&data, plate); err != nil {
		t.Fatal(err)
	}
	project, err = store.ImportMedia(id, sid, "keyframe", "platform.png", int64(data.Len()), bytes.NewReader(data.Bytes()), documentRevision(project), "", "")
	if err != nil {
		t.Fatal(err)
	}
	original := list(list(project, "shots")[0], "assets")[0]
	var holdImage atomic.Bool
	release := make(chan struct{})
	handler := &workspaceHandler{store: store, csrf: "image-test"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == mediaURL(id, shotText(original, "path")) {
			w.Header().Set("Cache-Control", "no-store")
			if holdImage.Load() {
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	ctx := editorBrowserContext(t, chromedp.Flag("use-angle", "swiftshader"), chromedp.Flag("enable-unsafe-swiftshader", true))
	run := func(name string, actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(name, err)
		}
	}
	ready := chromedp.Poll(`document.querySelector('[data-blocking-editor]').dataset.blockingReady === 'true'`, nil)
	run("choose the shot image", chromedp.EmulateViewport(1440, 960), chromedp.Navigate(server.URL+pageURL(id, "blocking", sid, "")), browserReady(), ready,
		chromedp.Click(".blocking-shader summary", chromedp.ByQuery), chromedp.Click("[data-image-example]", chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('[data-texture-image]').value !== ''`, nil),
		browserText("#blocking-status", "Preview ready"))
	run("check the narrow image picker", chromedp.EmulateViewport(390, 844), chromedp.ScrollIntoView("[data-texture-image]", chromedp.ByQuery),
		chromedp.Poll(`document.documentElement.scrollWidth <= innerWidth && [...document.querySelectorAll('.texture-binding input, .texture-binding select')].every(el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= 0 && r.right <= innerWidth; })`, nil))
	if dir := os.Getenv("STORYBOARD_SHADER_PROOF_DIR"); dir != "" {
		var controls []byte
		run("capture the texture controls", chromedp.CaptureScreenshot(&controls))
		if err := os.WriteFile(filepath.Join(dir, "texture-controls.png"), controls, 0644); err != nil {
			t.Fatal(err)
		}
	}
	run("restore camera viewport", chromedp.EmulateViewport(1440, 960))
	response, err := chromedp.RunResponse(ctx, chromedp.Click(`form[action="/blocking/save"] button[type="submit"]`, chromedp.ByQuery))
	if err != nil || response.Status != 200 {
		t.Fatalf("save image binding: %v, %v", response, err)
	}
	holdImage.Store(true)
	run("capture with a pending image", browserReady(), ready, chromedp.Click("[data-shader-preview]", chromedp.ByQuery),
		browserText("#blocking-status", "Preview ready"), chromedp.Click("[data-blocking-capture]", chromedp.ByQuery), browserText("#blocking-status", "Loading storyboard images…"))
	close(release)
	run("capture after texture upload", browserText("#blocking-status", "Camera poster saved"))
	readPoster := func() (ProjectDocument, []byte) {
		t.Helper()
		p, err := store.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := findShot(p, sid)
		record := object(s, "blocking_poster")
		f, err := store.OpenMedia(id, shotText(record, "path"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var dst bytes.Buffer
		if _, err := dst.ReadFrom(f); err != nil {
			t.Fatal(err)
		}
		return record, dst.Bytes()
	}
	record, atStart := readPoster()
	check := func(poster []byte, uv, xy image.Point) {
		t.Helper()
		captured, err := png.Decode(bytes.NewReader(poster))
		if err != nil {
			t.Fatal(err)
		}
		c := color.RGBAModel.Convert(captured.At(uv.X*captured.Bounds().Dx()/160, uv.Y*captured.Bounds().Dy()/90)).(color.RGBA)
		want := plate.RGBAAt(xy.X, xy.Y)
		for i, channel := range []uint8{c.R, c.G, c.B, c.A} {
			diff := int(channel) - int([]uint8{want.R, want.G, want.B, want.A}[i])
			if diff < -5 || diff > 5 {
				t.Fatalf("poster at %v = %+v, want source %v %+v", uv, c, xy, want)
			}
		}
	}
	for _, xy := range []image.Point{{8, 9}, {118, 20}, {35, 49}, {149, 81}} {
		check(atStart, xy, xy)
	}
	if refs := list(record, "texture_sources"); len(refs) != 1 || shotText(refs[0], "sha256") != shotText(original, "sha256") {
		t.Fatal("lost source image identity", refs)
	}
	run("seek the animated image", chromedp.Evaluate(`(() => {const s=document.querySelector('#shot-playhead');s.value=5;s.dispatchEvent(new Event('input',{bubbles:true}));})()`, nil),
		chromedp.Poll(`document.querySelector('.blocking-surface').__gosxScene3DHandle.getAnimationClock().timeSeconds === 5`, nil),
		chromedp.Click("[data-blocking-capture]", chromedp.ByQuery), browserText("#blocking-status", "Camera poster saved"))
	record, atEnd := readPoster()
	if number(record, "time_seconds") != 5 || bytes.Equal(atStart, atEnd) {
		t.Fatal("motion did not change the captured composition")
	}
	check(atEnd, image.Pt(24, 49), image.Pt(32, 49))
	run("use the image for generation", chromedp.Click("[data-blocking-study-offer] button", chromedp.ByQuery), chromedp.WaitVisible("[data-blocking-study-note]", chromedp.ByQuery))
	project, err = store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shot, _ := findShot(project, sid)
	take, err := findAsset(shot, shotText(shot, "selected_sketch"))
	if err != nil || shotText(take, "sha256") != shotText(record, "sha256") || !strings.Contains(shotText(promptPackage(project, shot, "grok"), "enhancement"), "5 seconds") {
		t.Fatal("generation sketch or prompt differs from captured frame", err)
	}
	// Sample the original above a horizontal split and the pushed-in sketch below.
	// At x=24 only the second image should show the actor.
	const split = `material Split {
		param storyboard : texture2d
		param closeup : texture2d
		surface(geo) -> color {
			let coord = vec2f(geo.uv.x, 1.0 - geo.uv.y)
			return mix(sample(storyboard, coord).rgb, sample(closeup, coord).rgb, step(0.54, coord.y))
		}
	}`
	run("bind a second storyboard image", browserReady(), ready, chromedp.Click("[data-add-texture]", chromedp.ByQuery),
		chromedp.SetValue(`[name="texture.1.name"]`, "closeup", chromedp.ByQuery),
		chromedp.SetValue(`[name="texture.1.image"]`, "shot/"+sid+"/"+shotText(take, "id"), chromedp.ByQuery),
		chromedp.SetValue("#shot-shader-source", split, chromedp.ByQuery))
	response, err = chromedp.RunResponse(ctx, chromedp.Click(`form[action="/blocking/save"] button[type="submit"]`, chromedp.ByQuery))
	if err != nil || response.Status != 200 {
		var diagnostic string
		_ = chromedp.Run(ctx, chromedp.Text("body", &diagnostic, chromedp.ByQuery))
		t.Fatalf("save second image binding: %v, %v\n%s", response, err, diagnostic)
	}
	run("capture both named textures", browserReady(), ready, chromedp.Click("[data-shader-preview]", chromedp.ByQuery),
		browserText("#blocking-status", "Preview ready"), chromedp.Click("[data-blocking-capture]", chromedp.ByQuery), browserText("#blocking-status", "Camera poster saved"))
	record, composite := readPoster()
	if len(list(record, "texture_sources")) != 2 {
		t.Fatal("the composite did not retain both source images")
	}
	check(composite, image.Pt(24, 47), image.Pt(24, 47))
	check(composite, image.Pt(24, 51), image.Pt(32, 49))
	if dir := os.Getenv("STORYBOARD_SHADER_PROOF_DIR"); dir != "" {
		for name, contents := range map[string][]byte{"texture-source.png": data.Bytes(), "texture-start.png": atStart, "texture-end.png": atEnd, "texture-composite.png": composite} {
			if err := os.WriteFile(filepath.Join(dir, name), contents, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
