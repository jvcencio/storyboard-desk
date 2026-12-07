package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestBlockingPropsEncodeDecodeMergeAndLegacyBytes(t *testing.T) {
	// 1. Legacy scene with 0 props must remain byte-identical without a "props" key.
	legacy := defaultBlockingScene()
	mergedLegacy := mergeBlockingScene(nil, legacy)
	if bytes.Contains(mergedLegacy, []byte(`"props"`)) {
		t.Fatalf("empty props must be omitted from JSON, got %s", string(mergedLegacy))
	}

	// 2. Adding props through addBlockingProp picks unique IDs, free spots, and valid colours.
	spec, err := addBlockingProp(legacy, "doorway")
	if err != nil {
		t.Fatalf("add doorway: %v", err)
	}
	spec, err = addBlockingProp(spec, "car")
	if err != nil {
		t.Fatalf("add car: %v", err)
	}
	if len(spec.Props) != 2 {
		t.Fatalf("expected 2 props, got %d", len(spec.Props))
	}
	if spec.Props[0].ID != "prop-1" || spec.Props[0].Kind != "doorway" || spec.Props[1].ID != "prop-2" || spec.Props[1].Kind != "car" {
		t.Fatalf("unexpected props: %+v", spec.Props)
	}

	// 3. Round-trip through blockingFields -> decodeBlockingFields -> mergeBlockingScene.
	spec.Props[0].Name = "Saloon doorway"
	spec.Props[0].Yaw = 35
	spec.Props[0].Scale = 1.25
	decoded, errs := decodeBlockingFields(blockingFields(spec))
	if len(errs) != 0 {
		t.Fatalf("decodeBlockingFields errors: %+v", errs)
	}
	if len(decoded.Props) != 2 || decoded.Props[0].Name != "Saloon doorway" || decoded.Props[0].Yaw != 35 || decoded.Props[0].Scale != 1.25 {
		t.Fatalf("round-trip mismatch: %+v", decoded.Props)
	}

	merged := mergeBlockingScene(mergedLegacy, decoded)
	if !bytes.Contains(merged, []byte(`"Saloon doorway"`)) {
		t.Fatalf("merged JSON missing prop name: %s", string(merged))
	}

	// 4. Removing all props deletes the "props" key cleanly.
	spec, err = removeBlockingProp(spec, 1)
	if err != nil {
		t.Fatal(err)
	}
	spec, err = removeBlockingProp(spec, 0)
	if err != nil {
		t.Fatal(err)
	}
	cleared := mergeBlockingScene(merged, spec)
	if bytes.Contains(cleared, []byte(`"props"`)) {
		t.Fatalf("cleared props should drop props key, got %s", string(cleared))
	}
}

func TestBlockingPropsAllKindsRender3DAndHeadlessPNG(t *testing.T) {
	spec := defaultBlockingScene()
	for _, opt := range blockingPropKinds {
		var err error
		spec, err = addBlockingProp(spec, opt.Key)
		if err != nil {
			t.Fatalf("addBlockingProp(%s): %v", opt.Key, err)
		}
	}
	if len(spec.Props) != len(blockingPropKinds) {
		t.Fatalf("expected %d props, got %d", len(blockingPropKinds), len(spec.Props))
	}

	for _, view := range []string{"plan", "camera"} {
		props, err := blockingRender(spec, "16:9", view, nil)
		if err != nil {
			t.Fatalf("blockingRender(%s): %v", view, err)
		}
		wire, err := json.Marshal(props.SceneIR())
		if err != nil {
			t.Fatal(err)
		}
		for _, prop := range spec.Props {
			if !bytes.Contains(wire, []byte(prop.ID+"-mark")) {
				t.Errorf("view=%s SceneIR missing floor mark for %s (%s)", view, prop.ID, prop.Kind)
			}
		}
		if !bytes.Contains(wire, []byte("prop-5-lintel")) && !bytes.Contains(wire, []byte("-lintel")) {
			t.Errorf("view=%s SceneIR missing doorway lintel geometry", view)
		}
		if !bytes.Contains(wire, []byte("-chassis")) || !bytes.Contains(wire, []byte("-wheel-0")) {
			t.Errorf("view=%s SceneIR missing car chassis/wheel geometry", view)
		}
		if !bytes.Contains(wire, []byte("-shade")) {
			t.Errorf("view=%s SceneIR missing lamp shade geometry", view)
		}
	}

	// Moving a prop produces Scene3D transform commands cleanly.
	beforeProps, err := blockingRender(spec, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	moved := spec
	moved.Props = append([]blockingProp{}, spec.Props...)
	moved.Props[0].X += 1.25
	afterProps, err := blockingRender(moved, "16:9", "plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	cmds := blockingPreviewCommands(beforeProps, afterProps)
	if len(cmds) == 0 {
		t.Fatal("expected Scene3D diff commands when moving a stage prop")
	}

	// Pure-Go headless PNG renderer renders the prop-populated scene cleanly.
	pngBytes, err := renderBlockingHeadlessPNG(spec, "16:9", 240, 135)
	if err != nil {
		t.Fatalf("renderBlockingHeadlessPNG with props: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("decode headless PNG with props: %v", err)
	}
}

func TestBlockingPropsHTTPWorkflowLegendAndWebMCP(t *testing.T) {
	f := newBlockingFixture(t)

	// 1. Add a doorway prop via POST /blocking/save op=add-prop.doorway.
	r := f.post("/blocking/save", func(v url.Values) {
		v.Set("op", "add-prop.doorway")
	})
	if r.Code != http.StatusSeeOther {
		t.Fatalf("add-prop.doorway status = %d: %s", r.Code, r.Body.String())
	}
	spec := f.scene()
	if len(spec.Props) != 1 || spec.Props[0].Kind != "doorway" {
		t.Fatalf("expected 1 doorway prop after save, got %+v", spec.Props)
	}

	// 2. Rename & move the prop and verify view=blocking renders without inline styles.
	r = f.post("/blocking/save", func(v url.Values) {
		v.Set("prop.0.name", "Diner exit")
		v.Set("prop.0.x", "2.5")
		v.Set("prop.0.z", "-2")
		v.Set("prop.0.yaw", "15")
		v.Set("prop.0.scale", "1.1")
	})
	if r.Code != http.StatusSeeOther {
		t.Fatalf("update prop status = %d: %s", r.Code, r.Body.String())
	}
	getRec := httptest.NewRecorder()
	f.handler.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(f.id, "blocking", f.sid, ""), nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET view=blocking = %d", getRec.Code)
	}
	html := getRec.Body.String()
	for _, want := range []string{`data-blocking-props="true"`, `Diner exit`, `value="prop.0"`, `value="add-prop.car"`} {
		if !strings.Contains(html, want) {
			t.Errorf("view=blocking missing %q", want)
		}
	}
	if strings.Contains(html, ` style="`) {
		t.Fatal("view=blocking emitted forbidden inline style attribute")
	}

	// 3. Capture poster -> Use as composition sketch -> verify blockingLegend names the prop.
	frame := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: uint8((x + y) % 255), G: uint8(y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, frame); err != nil {
		t.Fatal(err)
	}
	r = f.post("/blocking/poster", func(v url.Values) {
		v.Set("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
	})
	if r.Code != http.StatusOK {
		t.Fatalf("capture poster = %d: %s", r.Code, r.Body.String())
	}
	if r = f.post("/blocking/sketch", nil); r.Code != http.StatusSeeOther {
		t.Fatalf("use blocking poster as sketch = %d: %s", r.Code, r.Body.String())
	}
	_, shot := f.load()
	legend := blockingLegend(shot)
	if !strings.Contains(legend, "Stage props in the frame:") || !strings.Contains(legend, "Diner exit") {
		t.Fatalf("blockingLegend missing stage prop description: %q", legend)
	}

	// 4. WebMCP storyboard_update_blocking can place and update props directly.
	proj, _ := f.load()
	origin := "http://127.0.0.1:4444"
	_, env := mcpCall(t, f.handler, origin+"/mcp", origin, f.handler.csrf, "", nil, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "storyboard_update_blocking",
			"arguments": map[string]any{
				"project_id": f.id,
				"shot_id":    f.sid,
				"revision":   documentRevision(proj),
				"props": []map[string]any{
					{"id": "prop-1", "name": "Neon Booth", "kind": "table", "x": -1.5, "z": -1.0, "yaw": 0, "scale": 1.2, "colour": "#bd754b"},
					{"id": "prop-2", "name": "Street Lamp", "kind": "lamp", "x": 3.0, "z": -2.5, "yaw": 0, "scale": 1.0, "colour": "#c99d4b"},
				},
			},
		},
	})
	res := decodeStructuredToolResult(t, env)
	sceneMap := res["scene"].(map[string]any)
	propsList := sceneMap["props"].([]any)
	if len(propsList) != 2 {
		t.Fatalf("expected 2 props via WebMCP, got %+v", propsList)
	}
}
