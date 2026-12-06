package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/scene"
)

const enamelShader = `material Enamel {
    surface(geo) -> Surface {
        return pbr(rgb(0.04, 0.64, 0.35), 0.22, 0.15)
    }
}`

func TestBlockingShaderTargets(t *testing.T) {
	spec := defaultBlockingScene()
	for _, target := range shaderTargets {
		src := sunsetShader
		if target.Key != "frame" {
			src = enamelShader
		}
		spec.Shader = &blockingShader{Target: target.Key, Source: src}
		props, err := blockingRender(spec, "9:16", "camera", nil)
		if err != nil {
			t.Fatal(target.Key, err)
		}
		wire, err := json.Marshal(props.SceneIR())
		if err != nil {
			t.Fatal(err)
		}
		if target.Key == "frame" {
			if props.OrthographicCamera == nil || props.OrthographicCamera.Right != 9.0/16 || !bytes.Contains(wire, []byte("shader-frame")) || bytes.Contains(wire, []byte("actor-a-head")) {
				t.Fatal("portrait artwork includes the blocking stage or uses the wrong camera")
			}
		} else if !bytes.Contains(wire, []byte("Enamel")) {
			t.Fatalf("%s lost its typed surface", target.Key)
		}
		plan, err := blockingRender(spec, "9:16", "plan", nil)
		if err != nil || plan.OrthographicCamera.Left != -8 {
			t.Fatal("lost the editable Plan", err)
		}
	}
}

func TestBlockingShaderSaveAndDiagnostics(t *testing.T) {
	f := newBlockingFixture(t)
	withShader := func(source string) func(url.Values) {
		return func(v url.Values) { v.Set("shader_target", "frame"); v.Set("shader_source", source) }
	}
	if r := f.post("/blocking/save", withShader(sunsetShader)); r.Code != 303 {
		t.Fatalf("save source: %d %.300s", r.Code, r.Body.String())
	}
	_, before := f.load()
	if got := f.scene().Shader; got == nil || got.Source != sunsetShader || got.Target != "frame" {
		t.Fatal("failed to reopen saved material")
	}
	broken := "material Broken { surface(geo) -> color { return } }"
	if r := f.post("/blocking/save", withShader(broken)); r.Code != 400 || !strings.Contains(r.Body.String(), "material Broken") || !strings.Contains(r.Body.String(), `aria-invalid="true"`) {
		t.Fatalf("missing shader draft or diagnostic: %d", r.Code)
	}
	_, after := f.load()
	if !bytes.Equal(before["blocking_scene"], after["blocking_scene"]) {
		t.Fatal("invalid shader replaced the saved one")
	}
	// An older form can still edit the shot without knowing about shaders.
	if r := f.post("/blocking/save", func(v url.Values) { v.Del("shader_source"); v.Set("camera.z", "8") }); r.Code != 303 || f.scene().Shader == nil {
		t.Fatal("partial edit lost shader", r.Code)
	}
	// A shader can draw a single colour, and a lossless camera frame can
	// exceed a megabyte. Exercise both the form upload and the sketch copy.
	frame := image.NewRGBA(image.Rect(0, 0, 960, 540))
	draw.Draw(frame, frame.Bounds(), image.NewUniform(color.RGBA{R: 125, A: 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&data, frame); err != nil || data.Len() <= 1<<20 {
		t.Fatal("poster fixture", data.Len(), err)
	}
	posterAt := func(seconds string) func(url.Values) {
		return func(v url.Values) {
			v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data.Bytes()))
			v.Set("time_seconds", seconds)
		}
	}
	if r := f.post("/blocking/poster", posterAt("99")); r.Code != 400 {
		t.Fatalf("captured beyond the end of the shot: %d", r.Code)
	}
	if r := f.post("/blocking/poster", posterAt("2")); r.Code != 200 {
		t.Fatalf("capture full-colour artwork: %d %.300s", r.Code, r.Body.String())
	}
	if r := f.post("/blocking/sketch", nil); r.Code != 303 {
		t.Fatal("make study", r.Code)
	}
	project, shot := f.load()
	shot["duration"] = rawValue(1)
	if _, state := blockingPoster(project, shot); state != blockingPosterStale {
		t.Fatal("trimming the shot retained a poster beyond its new end")
	}
	if legend := blockingLegend(shot); !strings.Contains(legend, "procedural artwork") || strings.Contains(legend, "Actor A") {
		t.Fatal(legend)
	}
	if r := f.post("/blocking/save", withShader("")); r.Code != 303 || f.scene().Shader != nil {
		t.Fatal("could not restore default stage", r.Code)
	}
}

func TestBlockingAudioReactiveShaderAndDataTextureChunk(t *testing.T) {
	// 1. audio_reactive.sel compiles cleanly with spectrum auto-bound to gosx:data:spectrum.
	shader := &blockingShader{Target: "frame", Source: audioReactiveShader}
	mat, err := shader.compile(nil)
	if err != nil {
		t.Fatalf("compile audio_reactive.sel: %v", err)
	}
	if mat.FragmentWGSL == "" || mat.FragmentGLSL == "" {
		t.Fatal("audio_reactive.sel missing WGSL or GLSL shader output")
	}
	if got := mat.Uniforms["spectrum"]; got != scene.DataTextureRef("spectrum") {
		t.Fatalf("spectrum uniform = %#v, want %q", got, scene.DataTextureRef("spectrum"))
	}

	// 2. Camera view SceneIR carries gosx:data:spectrum and renders full frame.
	spec := defaultBlockingScene()
	spec.Shader = shader
	props, err := blockingRender(spec, "16:9", "camera", nil)
	if err != nil {
		t.Fatalf("blockingRender audio_reactive: %v", err)
	}
	wire, err := json.Marshal(props.SceneIR())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(wire, []byte("AudioReactive")) || !bytes.Contains(wire, []byte(scene.DataTextureRef("spectrum"))) {
		t.Fatalf("SceneIR missing AudioReactive material or gosx:data:spectrum ref")
	}

	// 3. Trying to bind a storyboard image onto the spectrum data-texture param fails cleanly.
	bad := &blockingShader{
		Target:   "frame",
		Source:   audioReactiveShader,
		Textures: map[string]string{"spectrum": "ref/img1"},
	}
	if _, err := bad.compile(storyboardImages{{Key: "ref/img1", URL: "/media/p/img.png"}}); err == nil {
		t.Fatal("expected error when binding storyboard image to data-texture param spectrum")
	}

	// 4. shaderEditor exposes the "Insert audio-reactive example" button.
	html := gosx.RenderHTML(shaderEditor(FormView{}, blockingFields(defaultBlockingScene()), nil))
	for _, want := range []string{`data-audio-example="true"`, `Insert audio-reactive example`} {
		if !strings.Contains(html, want) {
			t.Errorf("shaderEditor HTML missing %q", want)
		}
	}
	if strings.Contains(html, ` style="`) {
		t.Fatal("shaderEditor HTML must not emit inline style attributes")
	}

	// 5. Save roundtrip works without any storyboard image picker bindings.
	f := newBlockingFixture(t)
	if r := f.post("/blocking/save", func(v url.Values) {
		v.Set("shader_target", "frame")
		v.Set("shader_source", audioReactiveShader)
	}); r.Code != 303 {
		t.Fatalf("save audio-reactive shader: %d %.300s", r.Code, r.Body.String())
	}
	if got := f.scene().Shader; got == nil || got.Source != audioReactiveShader || len(got.Textures) != 0 {
		t.Fatalf("unexpected saved audio-reactive shader: %+v", got)
	}

	// 6. Client manifest ships and serves bootstrap-feature-scene3d-data-texture.js with brotli.
	manifest, err := editorManifest()
	if err != nil {
		t.Fatal(err)
	}
	dtAsset := manifest.Runtime.BootstrapFeatureScene3DDataTexture
	if dtAsset.File == "" || dtAsset.BrotliSize <= 0 || dtAsset.GzipSize <= 0 {
		t.Fatalf("manifest missing precompressed BootstrapFeatureScene3DDataTexture: %+v", dtAsset)
	}
	if feat := manifest.Runtime.Features["scene3d-data-texture"]; feat.File != dtAsset.File {
		t.Fatalf("manifest.Runtime.Features[scene3d-data-texture] = %+v, want %+v", feat, dtAsset)
	}
	h := &workspaceHandler{}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/client/assets/runtime/"+dtAsset.File, nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "br" {
		t.Fatalf("serving data-texture chunk failed: status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}
