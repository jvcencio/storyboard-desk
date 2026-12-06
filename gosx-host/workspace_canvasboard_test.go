package main

import (
	"bytes"
	"encoding/json"
	"html"
	"image/color"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"m31labs.dev/gosx/render/palette"
)

func parseHexRGB(t testing.TB, hex string) uint32 {
	t.Helper()
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		t.Fatalf("bad hex %q: %v", hex, err)
	}
	return uint32(v)
}

func oklabDistanceHex(t testing.TB, a, b string) float64 {
	t.Helper()
	la, aa, ba := palette.RGBToOklab(parseHexRGB(t, a))
	lb, ab, bb := palette.RGBToOklab(parseHexRGB(t, b))
	dl, da, db := la-lb, aa-ab, ba-bb
	return math.Sqrt(dl*dl + da*da + db*db)
}

func TestExtractProjectColorScript(t *testing.T) {
	s := testStore(t)
	raw := ProjectDocument{
		"title":  rawValue("Color Script Film"),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("Desert dusk"), "scene": rawValue("Arrival"), "duration": rawValue(4.5)},
			{"title": rawValue("Ocean harbor"), "scene": rawValue("Departure"), "duration": rawValue(5.0)},
		}),
	}
	p, err := s.CreateTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots, _ := documentShots(p)

	// Empty project with no images returns cleanly.
	emptyReport := extractProjectColorScript(s, p, shots)
	if emptyReport.SampledCount != 0 || len(emptyReport.Palette) != 0 {
		t.Fatalf("expected empty color script before media, got %+v", emptyReport)
	}

	sid1, sid2 := shotText(shots[0], "id"), shotText(shots[1], "id")

	// Shot 1: terracotta sketch.
	terracotta := makeTestPNG(t, 96, 64, color.RGBA{R: 200, G: 75, B: 49, A: 255})
	res1, err := s.saveSketchPNG(id, sid1, documentRevision(p), terracotta, true)
	if err != nil {
		t.Fatal(err)
	}
	p = res1.Project

	// Shot 2: deep blue keyframe.
	oceanBlue := makeTestPNG(t, 96, 64, color.RGBA{R: 29, G: 78, B: 137, A: 255})
	p, err = s.ImportMedia(id, sid2, "keyframe", "ocean.png", int64(len(oceanBlue)), bytes.NewReader(oceanBlue), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	sh2, _ := findShot(p, sid2)
	kfID := shotText(list(sh2, "assets")[0], "id")
	p, err = s.Choose(id, sid2, "keyframe", kfID, false, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}

	// Visual reference: highlight gold.
	gold := makeTestPNG(t, 96, 64, color.RGBA{R: 224, G: 168, B: 46, A: 255})
	p, err = s.ImportMedia(id, "", "reference", "gold-mood.png", int64(len(gold)), bytes.NewReader(gold), documentRevision(p), "Golden hour", "Warm key light")
	if err != nil {
		t.Fatal(err)
	}

	reloaded, _ := s.Load(id)
	reloadedShots, _ := documentShots(reloaded)
	report := extractProjectColorScript(s, reloaded, reloadedShots)

	if report.SampledCount != 3 {
		t.Fatalf("SampledCount = %d, want 3", report.SampledCount)
	}
	if len(report.Palette) != 3 {
		t.Fatalf("expected 3 distinct palette clusters, got %d: %+v", len(report.Palette), report.Palette)
	}
	if d := oklabDistanceHex(t, report.ShotColors[sid1], "#c84b31"); d > 0.03 {
		t.Errorf("shot 1 color %s too far from #c84b31 (d=%.4f)", report.ShotColors[sid1], d)
	}
	if d := oklabDistanceHex(t, report.ShotColors[sid2], "#1d4e89"); d > 0.03 {
		t.Errorf("shot 2 color %s too far from #1d4e89 (d=%.4f)", report.ShotColors[sid2], d)
	}

	totalShare := 0.0
	for _, sw := range report.Palette {
		totalShare += sw.Share
	}
	if math.Abs(totalShare-1.0) > 0.01 {
		t.Errorf("palette shares sum to %.4f, want 1.0", totalShare)
	}

	// Deterministic across repeated runs.
	report2 := extractProjectColorScript(s, reloaded, reloadedShots)
	if len(report2.Palette) != len(report.Palette) {
		t.Fatalf("non-deterministic palette length")
	}
	for i := range report.Palette {
		if report.Palette[i].Hex != report2.Palette[i].Hex || report.Palette[i].Count != report2.Palette[i].Count {
			t.Fatalf("non-deterministic palette at %d: %+v vs %+v", i, report.Palette[i], report2.Palette[i])
		}
	}
}

func TestBuildBeatBoardPropsLayoutAndNodes(t *testing.T) {
	s := testStore(t)
	raw := ProjectDocument{
		"title": rawValue("Spatial Board Story"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("Terminal arrival"), "scene": rawValue("Act I"), "duration": rawValue(3.5), "purpose": rawValue("Establish space")},
			{"title": rawValue("Ticket counter"), "scene": rawValue("Act I"), "duration": rawValue(2.5), "purpose": rawValue("Introduce tension")},
			{"title": rawValue("Gate run"), "scene": rawValue("Act II"), "duration": rawValue(4.0), "purpose": rawValue("Escalate pace")},
			{"title": rawValue("Epilogue tag"), "scene": rawValue(""), "duration": rawValue(2.0), "purpose": rawValue("Button ending")},
		}),
	}
	p, err := s.CreateTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots, _ := documentShots(p)

	png1 := makeTestPNG(t, 96, 64, color.RGBA{R: 120, G: 140, B: 100, A: 255})
	res, err := s.saveSketchPNG(id, shotText(shots[0], "id"), documentRevision(p), png1, true)
	if err != nil {
		t.Fatal(err)
	}
	p = res.Project
	refPNG := makeTestPNG(t, 96, 64, color.RGBA{R: 80, G: 90, B: 110, A: 255})
	p, err = s.ImportMedia(id, "", "reference", "ref.png", int64(len(refPNG)), bytes.NewReader(refPNG), documentRevision(p), "Terminal lighting", "Cool dusk")
	if err != nil {
		t.Fatal(err)
	}

	shots, _ = documentShots(p)
	shotColors := map[string]string{shotText(shots[0], "id"): "#788c64"}
	props, lanes, refs := buildBeatBoardProps(p, shots, shotText(shots[0], "id"), shotColors)

	if len(lanes) != 3 {
		t.Fatalf("expected 3 scene lanes, got %d", len(lanes))
	}
	if lanes[0].Scene != "Act I" || len(lanes[0].Shots) != 2 || lanes[0].TotalDuration != 6.0 {
		t.Fatalf("unexpected lane 0: %+v", lanes[0])
	}
	if lanes[1].Scene != "Act II" || len(lanes[1].Shots) != 1 {
		t.Fatalf("unexpected lane 1: %+v", lanes[1])
	}
	if lanes[2].Scene != "Unassigned scene" || len(lanes[2].Shots) != 1 {
		t.Fatalf("unexpected lane 2: %+v", lanes[2])
	}
	if len(refs) != 1 || refs[0].Title != "Terminal lighting" {
		t.Fatalf("unexpected refs: %+v", refs)
	}
	if props.ID != "storyboard-beat-board" || props.Width <= 0 || props.Height <= 0 || props.Zoom <= 0 {
		t.Fatalf("invalid board props: %+v", props)
	}

	byID := map[string]string{}
	hasThumb := false
	hasConnector := false
	hasRefImage := false
	for _, n := range props.Nodes {
		byID[n.ID] = n.Kind
		if n.ID == "thumb:"+shotText(shots[0], "id") && n.Kind == "image" && strings.HasPrefix(n.Src, "/media/") {
			hasThumb = true
		}
		if n.ID == "link:"+shotText(shots[1], "id") && n.Kind == "line" {
			hasConnector = true
		}
		if strings.HasPrefix(n.ID, "ref-img:") && n.Kind == "image" && strings.HasPrefix(n.Src, "/media/") {
			hasRefImage = true
		}
	}
	if !hasThumb {
		t.Error("missing shot thumbnail image node")
	}
	if !hasConnector {
		t.Error("missing sequence connector line between shots in Act I")
	}
	if !hasRefImage {
		t.Error("missing visual reference image node")
	}
	for _, wantID := range []string{"lane:0", "lane:1", "lane:2", "lane:references", "shot:" + shotText(shots[0], "id")} {
		if byID[wantID] != "rect" {
			t.Errorf("node %q kind = %q, want rect", wantID, byID[wantID])
		}
	}
}

func TestCanvasBoardViewHTTP(t *testing.T) {
	s := testStore(t)
	raw := ProjectDocument{
		"title": rawValue("Beat Board Episode"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("First beat"), "scene": rawValue("Prologue"), "duration": rawValue(3.0)},
			{"title": rawValue("Second beat"), "scene": rawValue("Prologue"), "duration": rawValue(4.0)},
		}),
	}
	p, err := s.CreateTemplate(raw)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots, _ := documentShots(p)

	pngBytes := makeTestPNG(t, 96, 64, color.RGBA{R: 184, G: 74, B: 50, A: 255})
	res, err := s.saveSketchPNG(id, shotText(shots[0], "id"), documentRevision(p), pngBytes, true)
	if err != nil {
		t.Fatal(err)
	}
	p = res.Project
	refBytes := makeTestPNG(t, 96, 64, color.RGBA{R: 38, G: 103, B: 168, A: 255})
	p, err = s.ImportMedia(id, "", "reference", "mood.png", int64(len(refBytes)), bytes.NewReader(refBytes), documentRevision(p), "Blue night", "Moonlit alley")
	if err != nil {
		t.Fatal(err)
	}

	h := &workspaceHandler{store: s, csrf: "tok"}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "canvas", "", ""), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=canvas: got %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`data-beat-board="true"`,
		`data-gosx-surface-kind="canvas2d"`,
		`data-gosx-engine-component="CanvasBoard"`,
		`data-color-script="true"`,
		`data-color-script-svg="true"`,
		`data-color-arc-svg="true"`,
		`data-beat-board-index="true"`,
		`Beat board`,
		`Sketch pad`,
		`First beat`,
		`Second beat`,
		`Blue night`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("canvas view missing %q", needle)
		}
	}
	if strings.Contains(body, ` style="`) {
		t.Error("canvas view emitted inline style attribute, violating strict style-src 'self' CSP")
	}

	// Verify the CanvasBoard serialized engine props JSON is valid and contains nodes.
	re := regexp.MustCompile(`data-gosx-engine-props="([^"]+)"`)
	match := re.FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatal("could not find data-gosx-engine-props on CanvasBoard element")
	}
	var wire struct {
		Board struct {
			Zoom float64 `json:"zoom"`
		} `json:"board"`
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(match[1])), &wire); err != nil {
		t.Fatalf("invalid CanvasBoard props JSON: %v", err)
	}
	if wire.Board.Zoom <= 0 || len(wire.Nodes) < 6 {
		t.Fatalf("unexpected CanvasBoard wire payload: zoom=%v nodes=%d", wire.Board.Zoom, len(wire.Nodes))
	}
}
