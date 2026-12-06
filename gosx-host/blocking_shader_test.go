package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/url"
	"strings"
	"testing"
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
