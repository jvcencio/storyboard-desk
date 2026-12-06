//go:build browser

package main

import (
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSelena(t *testing.T) {
	store := testStore(t)
	project, err := store.Create("Shader study", "A light study for the opening shot.", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	id, sid := shotText(project, "id"), shotText(list(project, "shots")[0], "id")
	server := httptest.NewServer(&workspaceHandler{store: store, csrf: "shader-test"})
	t.Cleanup(server.Close)
	ctx := editorBrowserContext(t, chromedp.Flag("use-angle", "swiftshader"), chromedp.Flag("enable-unsafe-swiftshader", true))
	step := func(name string, actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	ready := chromedp.Poll(`document.querySelector('[data-blocking-editor]').dataset.blockingReady === 'true'`, nil)
	frame := chromedp.Poll(`Math.abs(window.__gosx_scene3d_debug.inspect().camera.right - 16/9) < 0.0001`, nil)
	step("preview the sunset", chromedp.EmulateViewport(1440, 960), chromedp.Navigate(server.URL+pageURL(id, "blocking", sid, "")), browserReady(), ready,
		chromedp.Click(".blocking-shader summary", chromedp.ByQuery), chromedp.Click("[data-shader-example]", chromedp.ByQuery), frame, browserText("#blocking-status", "Preview ready"))
	if proof := os.Getenv("STORYBOARD_SHADER_PROOF_DIR"); proof != "" {
		var shot []byte
		step("capture sunset", chromedp.CaptureScreenshot(&shot))
		if err := os.WriteFile(filepath.Join(proof, "sunset.png"), shot, 0644); err != nil {
			t.Fatal(err)
		}
	}
	step("report a compiler error", chromedp.Evaluate(`(() => {const s=document.querySelector('[name=shader_source]'); s.value='material Broken {'; s.dispatchEvent(new Event('input',{bubbles:true}));})()`, nil),
		chromedp.Poll(`document.querySelector('[data-shader-diagnostic]').textContent.trim().length > 0`, nil), frame)
	const bars = `material Bars {
    context { time : float }
    surface(geo) -> color {
        let stripe = geo.uv.x < 0.333 ? rgb(1.0, 0.0, 0.0) : (geo.uv.x < 0.667 ? rgb(0.0, 1.0, 0.0) : rgb(0.0, 0.0, 1.0))
        return abs(time - 2.0) < 0.01 ? stripe : rgb(0.0, 0.0, 0.0)
    }
}`
	path := filepath.Join(t.TempDir(), "bars.sel")
	if err := os.WriteFile(path, []byte(bars), 0600); err != nil {
		t.Fatal(err)
	}
	// A remote Chrome host cannot open paths on the test driver's machine.
	// Both the GPU runner and the ordinary headless harness run them together.
	step("load corrected .sel file", chromedp.SetUploadFiles("[data-shader-file]", []string{path}, chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('[name=shader_source]').value.startsWith('material Bars')`, nil),
		browserText("#blocking-status", "Preview ready"))
	response, err := chromedp.RunResponse(ctx, chromedp.Click(`form[action="/blocking/save"] button[type="submit"]`, chromedp.ByQuery))
	if err != nil || response.Status != 200 {
		t.Fatalf("save material: %+v, %v", response, err)
	}
	step("reopen and capture", browserReady(), ready, chromedp.Poll(`document.querySelector('[data-blocking-editor]').dataset.saved === 'true'`, nil),
		chromedp.Click("[data-shader-preview]", chromedp.ByQuery), frame, browserText("#blocking-status", "Preview ready"))
	clock := `document.querySelector('.blocking-surface').__gosxScene3DHandle.getAnimationClock().timeSeconds`
	step("play, reverse and scrub the GoSX transport",
		chromedp.Click("[data-gosx-transport-action=play]", chromedp.ByQuery), chromedp.Poll(clock+" > 0.2", nil),
		chromedp.Click("[data-gosx-transport-action=reverse]", chromedp.ByQuery), chromedp.Poll(clock+" === 0", nil),
		chromedp.Click("[data-gosx-transport-action=pause]", chromedp.ByQuery),
		chromedp.Evaluate(`(() => {const s=document.querySelector('#shot-playhead'); s.value=2; s.dispatchEvent(new Event('input',{bubbles:true}));})()`, nil),
		chromedp.Poll(clock+" === 2", nil),
		chromedp.Click("[data-blocking-capture]", chromedp.ByQuery), browserText("#blocking-status", "Camera poster saved"))
	project, err = store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	shot, _ := findShot(project, sid)
	if got := number(object(shot, "blocking_poster"), "time_seconds"); got != 2 {
		t.Fatalf("captured shot time = %v, want 2 seconds", got)
	}
	spec, err := readBlockingScene(shot)
	if err != nil || spec.Shader == nil || spec.Shader.Source != bars {
		t.Fatal("reopened shader source", err)
	}
	file, err := store.OpenMedia(id, shotText(object(shot, "blocking_poster"), "path"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	picture, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		r, g, b, a := picture.At(picture.Bounds().Dx()*(2*i+1)/6, picture.Bounds().Dy()/2).RGBA()
		channels := [3]uint32{r, g, b}
		if a == 0 || channels[i] < 2*max(channels[(i+1)%3], channels[(i+2)%3])+1000 {
			t.Fatalf("poster stripe %d RGBA = %d %d %d %d", i, r, g, b, a)
		}
	}
	step("restore the poster time", chromedp.Reload(), browserReady(), ready, chromedp.Poll(clock+" === 2", nil))
}
