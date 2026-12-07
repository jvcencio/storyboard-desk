package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/render/palette"
)

const (
	colorScriptMaxBytes    = 16 << 20
	colorScriptMaxSwatches = 8
	colorScriptGridSteps   = 24
)

type oklabSample struct {
	L, A, B float64
	Weight  float64
}

type colorScriptSwatch struct {
	Hex   string
	Share float64
	Count int
}

type colorScriptReport struct {
	Palette      []colorScriptSwatch
	ShotColors   map[string]string
	SampledCount int
}

type beatBoardShot struct {
	Index    int
	ID       string
	Number   string
	Title    string
	Purpose  string
	Scene    string
	Duration float64
	ThumbURL string
	ColorHex string
}

type beatBoardLane struct {
	Scene         string
	TotalDuration float64
	Shots         []beatBoardShot
}

type beatBoardReference struct {
	ID       string
	Title    string
	Notes    string
	ThumbURL string
}

func shotThumbnailPath(project, shot ProjectDocument) string {
	if path, ok := boardPreview(shot); ok && path != "" {
		return path
	}
	if poster, _ := blockingPoster(project, shot); poster != nil {
		if path := shotText(poster, "path"); path != "" {
			return path
		}
	}
	return ""
}

func formatRGBHex(rgb uint32) string {
	return fmt.Sprintf("#%06x", rgb&0xffffff)
}

func oklabDistSq(a, b oklabSample) float64 {
	dl := a.L - b.L
	da := a.A - b.A
	db := a.B - b.B
	return dl*dl + da*da + db*db
}

func sampleImageOklab(img image.Image) []oklabSample {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	stepX := max(1, w/colorScriptGridSteps)
	stepY := max(1, h/colorScriptGridSteps)
	samples := make([]oklabSample, 0, colorScriptGridSteps*colorScriptGridSteps)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, b, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			rgb := ((r >> 8) << 16) | ((g >> 8) << 8) | (b >> 8)
			l, oa, ob := palette.RGBToOklab(rgb)
			// Slightly favor chromatic pixels so dark letterbox borders don't wash out color mood.
			chroma := math.Hypot(oa, ob)
			weight := 1.0 + 2.5*chroma
			samples = append(samples, oklabSample{L: l, A: oa, B: ob, Weight: weight})
		}
	}
	return samples
}

func dominantHexFromSamples(samples []oklabSample) string {
	if len(samples) == 0 {
		return ""
	}
	swatches := clusterOklabPalette(samples, 3)
	if len(swatches) == 0 {
		return ""
	}
	return swatches[0].Hex
}

// clusterOklabPalette runs deterministic farthest-point-seeded k-means in
// Oklab space (powered by m31labs.dev/gosx/render/palette) so color scripts
// are perceptually uniform and 100% reproducible across runs.
func clusterOklabPalette(samples []oklabSample, k int) []colorScriptSwatch {
	if len(samples) == 0 || k <= 0 {
		return nil
	}
	if k > len(samples) {
		k = len(samples)
	}

	// Deterministic seed 0: highest-weight sample (breaks ties by earliest index).
	centers := make([]oklabSample, 0, k)
	bestIdx := 0
	for i := 1; i < len(samples); i++ {
		if samples[i].Weight > samples[bestIdx].Weight {
			bestIdx = i
		}
	}
	centers = append(centers, samples[bestIdx])

	// Deterministic farthest-point seeding for remaining centers.
	for len(centers) < k {
		nextIdx := -1
		maxDist := -1.0
		for i, s := range samples {
			minD := math.Inf(1)
			for _, c := range centers {
				if d := oklabDistSq(s, c); d < minD {
					minD = d
				}
			}
			score := minD * s.Weight
			if score > maxDist {
				maxDist = score
				nextIdx = i
			}
		}
		if nextIdx < 0 || maxDist <= 1e-9 {
			break
		}
		centers = append(centers, samples[nextIdx])
	}

	k = len(centers)
	assignments := make([]int, len(samples))
	for iter := 0; iter < 8; iter++ {
		changed := false
		sumL := make([]float64, k)
		sumA := make([]float64, k)
		sumB := make([]float64, k)
		sumW := make([]float64, k)

		for i, s := range samples {
			bestC := 0
			bestD := oklabDistSq(s, centers[0])
			for c := 1; c < k; c++ {
				if d := oklabDistSq(s, centers[c]); d < bestD {
					bestD = d
					bestC = c
				}
			}
			if assignments[i] != bestC {
				assignments[i] = bestC
				changed = true
			}
			sumL[bestC] += s.L * s.Weight
			sumA[bestC] += s.A * s.Weight
			sumB[bestC] += s.B * s.Weight
			sumW[bestC] += s.Weight
		}
		for c := 0; c < k; c++ {
			if sumW[c] > 0 {
				centers[c] = oklabSample{
					L: sumL[c] / sumW[c],
					A: sumA[c] / sumW[c],
					B: sumB[c] / sumW[c],
				}
			}
		}
		if !changed && iter > 0 {
			break
		}
	}

	counts := make([]int, k)
	for _, c := range assignments {
		counts[c]++
	}
	total := float64(len(samples))
	swatches := make([]colorScriptSwatch, 0, k)
	seenHex := map[string]int{}
	for c := 0; c < k; c++ {
		if counts[c] == 0 {
			continue
		}
		hexColor := formatRGBHex(palette.OklabToRGB(centers[c].L, centers[c].A, centers[c].B))
		if idx, dup := seenHex[hexColor]; dup {
			swatches[idx].Count += counts[c]
			swatches[idx].Share = float64(swatches[idx].Count) / total
			continue
		}
		seenHex[hexColor] = len(swatches)
		swatches = append(swatches, colorScriptSwatch{
			Hex:   hexColor,
			Count: counts[c],
			Share: float64(counts[c]) / total,
		})
	}
	sort.Slice(swatches, func(i, j int) bool {
		if swatches[i].Count != swatches[j].Count {
			return swatches[i].Count > swatches[j].Count
		}
		return swatches[i].Hex < swatches[j].Hex
	})
	return swatches
}

func decodeMediaImage(store *ProjectStore, projectID, rel string) image.Image {
	if store == nil || projectID == "" || rel == "" {
		return nil
	}
	f, err := store.OpenMedia(projectID, rel)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(io.LimitReader(f, colorScriptMaxBytes))
	if err != nil {
		return nil
	}
	return img
}

// extractProjectColorScript samples every selected shot thumbnail (or blocking
// poster fallback) and visual reference image in the project to produce an
// Oklab-clustered episode palette plus per-shot dominant color accents.
func extractProjectColorScript(store *ProjectStore, project ProjectDocument, shots []ProjectDocument) colorScriptReport {
	report := colorScriptReport{
		ShotColors: map[string]string{},
	}
	if store == nil || project == nil {
		return report
	}
	projectID := shotText(project, "id")
	var allSamples []oklabSample

	for _, s := range shots {
		rel := shotThumbnailPath(project, s)
		if rel == "" {
			continue
		}
		img := decodeMediaImage(store, projectID, rel)
		if img == nil {
			continue
		}
		samples := sampleImageOklab(img)
		if len(samples) == 0 {
			continue
		}
		report.SampledCount++
		if hex := dominantHexFromSamples(samples); hex != "" {
			report.ShotColors[shotText(s, "id")] = hex
		}
		allSamples = append(allSamples, samples...)
	}

	for _, ref := range list(project, "visual_references") {
		rel := shotText(ref, "path")
		if rel == "" {
			continue
		}
		img := decodeMediaImage(store, projectID, rel)
		if img == nil {
			continue
		}
		samples := sampleImageOklab(img)
		if len(samples) == 0 {
			continue
		}
		report.SampledCount++
		allSamples = append(allSamples, samples...)
	}

	if len(allSamples) > 0 {
		report.Palette = clusterOklabPalette(allSamples, colorScriptMaxSwatches)
	}
	return report
}

func truncateBoardText(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

// buildBeatBoardProps constructs the declarative gosx.CanvasBoardProps along
// with structured lane and reference metadata for the accessible fallback list.
func buildBeatBoardProps(project ProjectDocument, shots []ProjectDocument, selectedShotID string, shotColors map[string]string) (gosx.CanvasBoardProps, []beatBoardLane, []beatBoardReference) {
	projectID := shotText(project, "id")
	laneIndex := map[string]int{}
	var lanes []beatBoardLane

	for i, s := range shots {
		sceneName := strings.TrimSpace(shotText(s, "scene"))
		if sceneName == "" {
			sceneName = "Unassigned scene"
		}
		li, ok := laneIndex[sceneName]
		if !ok {
			li = len(lanes)
			laneIndex[sceneName] = li
			lanes = append(lanes, beatBoardLane{Scene: sceneName})
		}
		dur := number(s, "duration")
		sid := shotText(s, "id")
		thumbURL := ""
		if rel := shotThumbnailPath(project, s); rel != "" {
			thumbURL = mediaURL(projectID, rel)
		}
		hex := shotColors[sid]
		if hex == "" {
			hex = "#58734a"
		}
		title := shotText(s, "title")
		if title == "" {
			title = fmt.Sprintf("Shot %03d", (i+1)*10)
		}
		lanes[li].TotalDuration += dur
		lanes[li].Shots = append(lanes[li].Shots, beatBoardShot{
			Index:    i,
			ID:       sid,
			Number:   fmt.Sprintf("SHOT %03d", (i+1)*10),
			Title:    title,
			Purpose:  shotText(s, "purpose"),
			Scene:    sceneName,
			Duration: dur,
			ThumbURL: thumbURL,
			ColorHex: hex,
		})
	}

	var refs []beatBoardReference
	for i, ref := range list(project, "visual_references") {
		path := shotText(ref, "path")
		if path == "" {
			continue
		}
		rid := shotText(ref, "id")
		if rid == "" {
			rid = fmt.Sprintf("ref-%d", i+1)
		}
		title := shotText(ref, "title")
		if title == "" {
			title = fmt.Sprintf("Reference %d", i+1)
		}
		refs = append(refs, beatBoardReference{
			ID:       rid,
			Title:    title,
			Notes:    shotText(ref, "notes"),
			ThumbURL: mediaURL(projectID, path),
		})
	}

	// World-space layout (OrthoCamera2D: +X right, +Y up).
	const (
		lanePadX    = 24.0
		laneTopPad  = 44.0
		laneBotPad  = 20.0
		laneGapY    = 36.0
		cardW       = 240.0
		cardH       = 184.0
		cardGapX    = 32.0
		thumbPad    = 10.0
		thumbH      = 112.0
		accentBarH  = 6.0
		laneHeight  = laneTopPad + cardH + laneBotPad
		laneStrideY = laneHeight + laneGapY
	)

	nodes := make([]gosx.CanvasBoardNode, 0, len(shots)*5+len(lanes)*2+len(refs)*3)
	maxLaneW := 520.0
	for _, lane := range lanes {
		w := lanePadX*2 + float64(len(lane.Shots))*cardW + float64(max(0, len(lane.Shots)-1))*cardGapX
		if w > maxLaneW {
			maxLaneW = w
		}
	}
	if len(refs) > 0 {
		w := lanePadX*2 + float64(len(refs))*cardW + float64(max(0, len(refs)-1))*cardGapX
		if w > maxLaneW {
			maxLaneW = w
		}
	}

	for li, lane := range lanes {
		laneTop := -float64(li) * laneStrideY
		laneBottom := laneTop - laneHeight
		laneBg := "#eceae0"
		if li%2 == 1 {
			laneBg = "#e7e8df"
		}
		nodes = append(nodes, gosx.CanvasBoardNode{
			ID:     fmt.Sprintf("lane:%d", li),
			Kind:   "rect",
			X:      0,
			Y:      laneBottom,
			Width:  maxLaneW,
			Height: laneHeight,
			Color:  laneBg,
		})
		nodes = append(nodes, gosx.CanvasBoardNode{
			ID:    fmt.Sprintf("lane-label:%d", li),
			Kind:  "label",
			X:     lanePadX,
			Y:     laneTop - 26,
			Color: "#27342d",
			Text:  fmt.Sprintf("%s  ·  %d shots  ·  %.1fs", strings.ToUpper(truncateBoardText(lane.Scene, 36)), len(lane.Shots), lane.TotalDuration),
		})

		cardBottom := laneBottom + laneBotPad
		for si, shot := range lane.Shots {
			cx := lanePadX + float64(si)*(cardW+cardGapX)
			if si > 0 {
				prevRight := cx - cardGapX
				midY := cardBottom + cardH/2
				nodes = append(nodes, gosx.CanvasBoardNode{
					ID:    fmt.Sprintf("link:%s", shot.ID),
					Kind:  "line",
					X1:    prevRight,
					Y1:    midY,
					X2:    cx,
					Y2:    midY,
					Color: "#8c9b80",
				})
			}

			cardFill := "#fffef9"
			if shot.ID == selectedShotID && selectedShotID != "" {
				cardFill = "#edf3e8"
			}
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:     "shot:" + shot.ID,
				Kind:   "rect",
				X:      cx,
				Y:      cardBottom,
				Width:  cardW,
				Height: cardH,
				Color:  cardFill,
			})
			// Color-script top bar on each shot card.
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:     "accent:" + shot.ID,
				Kind:   "rect",
				X:      cx,
				Y:      cardBottom + cardH - accentBarH,
				Width:  cardW,
				Height: accentBarH,
				Color:  shot.ColorHex,
			})

			thumbY := cardBottom + cardH - accentBarH - thumbPad - thumbH
			if shot.ThumbURL != "" {
				nodes = append(nodes, gosx.CanvasBoardNode{
					ID:     "thumb:" + shot.ID,
					Kind:   "image",
					X:      cx + thumbPad,
					Y:      thumbY,
					Width:  cardW - thumbPad*2,
					Height: thumbH,
					Src:    shot.ThumbURL,
				})
			} else {
				nodes = append(nodes, gosx.CanvasBoardNode{
					ID:     "thumb-empty:" + shot.ID,
					Kind:   "rect",
					X:      cx + thumbPad,
					Y:      thumbY,
					Width:  cardW - thumbPad*2,
					Height: thumbH,
					Color:  "#dfe3d6",
				})
			}

			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:    "meta:" + shot.ID,
				Kind:  "label",
				X:     cx + thumbPad,
				Y:     cardBottom + 36,
				Color: "#657266",
				Text:  fmt.Sprintf("%s · %.1fs", shot.Number, shot.Duration),
			})
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:    "title:" + shot.ID,
				Kind:  "label",
				X:     cx + thumbPad,
				Y:     cardBottom + 16,
				Color: "#27342d",
				Text:  truncateBoardText(shot.Title, 28),
			})
		}
	}

	totalLanes := len(lanes)
	if len(refs) > 0 {
		refLaneTop := -float64(totalLanes) * laneStrideY
		refLaneBottom := refLaneTop - laneHeight
		nodes = append(nodes, gosx.CanvasBoardNode{
			ID:     "lane:references",
			Kind:   "rect",
			X:      0,
			Y:      refLaneBottom,
			Width:  maxLaneW,
			Height: laneHeight,
			Color:  "#e2e8df",
		})
		nodes = append(nodes, gosx.CanvasBoardNode{
			ID:    "lane-label:references",
			Kind:  "label",
			X:     lanePadX,
			Y:     refLaneTop - 26,
			Color: "#27342d",
			Text:  fmt.Sprintf("VISUAL REFERENCES  ·  %d image(s)", len(refs)),
		})
		cardBottom := refLaneBottom + laneBotPad
		for ri, ref := range refs {
			cx := lanePadX + float64(ri)*(cardW+cardGapX)
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:     "ref:" + ref.ID,
				Kind:   "rect",
				X:      cx,
				Y:      cardBottom,
				Width:  cardW,
				Height: cardH,
				Color:  "#fffef9",
			})
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:     "ref-img:" + ref.ID,
				Kind:   "image",
				X:      cx + thumbPad,
				Y:      cardBottom + cardH - thumbPad - thumbH,
				Width:  cardW - thumbPad*2,
				Height: thumbH,
				Src:    ref.ThumbURL,
			})
			nodes = append(nodes, gosx.CanvasBoardNode{
				ID:    "ref-title:" + ref.ID,
				Kind:  "label",
				X:     cx + thumbPad,
				Y:     cardBottom + 24,
				Color: "#27342d",
				Text:  truncateBoardText(ref.Title, 28),
			})
		}
		totalLanes++
	}

	// Frame the top-left region of the board naturally on initial load.
	panX := min(maxLaneW/2, 560.0)
	panY := -min(float64(max(1, totalLanes))*laneStrideY/2, 260.0)
	tabIndex := 0
	props := gosx.CanvasBoardProps{
		ID:         "storyboard-beat-board",
		Width:      1200,
		Height:     640,
		Background: "#f4f3ed",
		Pan:        gosx.CanvasBoardPan{X: panX, Y: panY},
		Zoom:       0.9,
		Nodes:      nodes,
		OnPick:     "storyboardBeatPick",
		ClassName:  "beat-board-canvas",
		TabIndex:   &tabIndex,
	}
	return props, lanes, refs
}

func renderColorScriptStrip(report colorScriptReport, shots []ProjectDocument) gosx.Node {
	if len(report.Palette) == 0 {
		return cls("section", "paper",
			cls("p", "eyebrow", txt("EPISODE COLOR SCRIPT")),
			el("h2", txt("Project palette")),
			cls("p", "fine", txt("Import keyframes, sketches, blocking posters, or visual references to extract the episode color script.")),
		)
	}

	const svgW = 960
	const barH = 52
	const textY = 72
	const svgH = 88

	rects := make([]any, 0, len(report.Palette)*3)
	rects = append(rects, attrs(
		"viewBox", fmt.Sprintf("0 0 %d %d", svgW, svgH),
		"role", "img",
		"aria-label", fmt.Sprintf("Episode color script with %d extracted swatches", len(report.Palette)),
		"data-color-script-svg", "true",
	))
	colW := float64(svgW) / float64(len(report.Palette))
	labels := make([]string, 0, len(report.Palette))
	for i, sw := range report.Palette {
		x := float64(i) * colW
		pct := int(math.Round(sw.Share * 100))
		rects = append(rects,
			el("rect", attrs(
				"x", fmt.Sprintf("%.1f", x+2),
				"y", "4",
				"width", fmt.Sprintf("%.1f", max(1, colW-4)),
				"height", strconv.Itoa(barH),
				"rx", "6",
				"fill", sw.Hex,
				"stroke", "#27342d",
				"stroke-opacity", "0.22",
			)),
			el("text", attrs(
				"x", fmt.Sprintf("%.1f", x+colW/2),
				"y", strconv.Itoa(textY),
				"text-anchor", "middle",
				"fill", "#27342d",
				"font-size", "12",
				"font-weight", "600",
			), txt(strings.ToUpper(sw.Hex))),
			el("text", attrs(
				"x", fmt.Sprintf("%.1f", x+colW/2),
				"y", strconv.Itoa(textY+13),
				"text-anchor", "middle",
				"fill", "#657266",
				"font-size", "10",
			), txt(fmt.Sprintf("%d%%", pct))),
		)
		labels = append(labels, fmt.Sprintf("%s (%d%%)", strings.ToUpper(sw.Hex), pct))
	}

	// Sequence color arc strip (one color bar per shot in order).
	var shotArc gosx.Node
	if len(shots) > 0 && len(report.ShotColors) > 0 {
		arcNodes := make([]any, 0, len(shots)+1)
		arcNodes = append(arcNodes, attrs(
			"viewBox", fmt.Sprintf("0 0 %d 26", svgW),
			"role", "img",
			"aria-label", "Per-shot sequence color arc",
			"data-color-arc-svg", "true",
		))
		segW := float64(svgW) / float64(len(shots))
		for i, s := range shots {
			hex := report.ShotColors[shotText(s, "id")]
			if hex == "" {
				hex = "#e2e5d7"
			}
			arcNodes = append(arcNodes, el("rect", attrs(
				"x", fmt.Sprintf("%.1f", float64(i)*segW),
				"y", "2",
				"width", fmt.Sprintf("%.1f", max(1, segW-1)),
				"height", "22",
				"fill", hex,
			)))
		}
		shotArc = gosx.Fragment(
			cls("p", "fine", txt("Shot-by-shot color arc")),
			el("svg", arcNodes...),
		)
	}

	return cls("section", "paper", attrs("data-color-script", "true"),
		cls("p", "eyebrow", txt("EPISODE COLOR SCRIPT · OKLAB PALETTE")),
		el("h2", txt("Project color script")),
		cls("p", "fine", txt(fmt.Sprintf("Sampled %d image(s) across selected shot takes and visual references · %s", report.SampledCount, strings.Join(labels, " · ")))),
		el("svg", rects...),
		shotArc,
	)
}

func (w workspacePage) canvasBoardView() gosx.Node {
	if w.project == nil {
		return cls("section", "paper", el("h2", txt("Beat board")), el("p", txt("Create or open a project to explore the spatial beat board.")))
	}
	projectID := shotText(w.project, "id")
	selectedShotID := shotText(w.shot, "id")
	colorScript := extractProjectColorScript(w.store, w.project, w.shots)
	boardProps, lanes, refs := buildBeatBoardProps(w.project, w.shots, selectedShotID, colorScript.ShotColors)

	colorLock := readColorScriptLock(w.project)

	// Accessible HTML card index fallback alongside the spatial CanvasBoard.
	laneSections := make([]any, 0, len(lanes)+1)
	for _, lane := range lanes {
		cards := make([]gosx.Node, 0, len(lane.Shots))
		for _, shot := range lane.Shots {
			var art gosx.Node
			if shot.ThumbURL != "" {
				art = el("a", attrs("href", w.href("sketch", shot.ID), "class", "card-art"),
					el("img", attrs("src", shot.ThumbURL, "alt", shot.Title, "loading", "lazy")))
			} else {
				art = link("＋", w.href("sketch", shot.ID), "card-art")
			}
			var driftBadge gosx.Node
			if colorLock != nil {
				if dist, drifted := shotColorDrift(colorLock, shot.ColorHex); drifted {
					driftBadge = cls("span", "continuity-pill is-drift", attrs("data-beat-color-drift", shot.ID, "title", fmt.Sprintf("Oklab ΔE %.3f from locked palette", dist)), txt("Color drift"))
				}
			}
			cards = append(cards, cls("article", "shot-card",
				cls("div", "card-top",
					el("span", sketchSwatchChip(shot.ColorHex), txt(" "+shot.Number)),
					driftBadge,
					el("span", txt(fmt.Sprintf("%.1fs", shot.Duration))),
				),
				art,
				cls("div", "card-body",
					cls("p", "eyebrow", txt(shot.Scene)),
					el("h3", txt(shot.Title)),
					el("p", txt(shot.Purpose)),
				),
				cls("div", "card-footer",
					link("Edit shot ↗", w.href("board", shot.ID), "button secondary"),
					link("Sketch pad ↗", w.href("sketch", shot.ID), "button secondary"),
				),
			))
		}
		laneSections = append(laneSections, cls("section", "paper",
			cls("p", "eyebrow", txt(fmt.Sprintf("SCENE LANE · %d SHOTS · %.1fs", len(lane.Shots), lane.TotalDuration))),
			el("h3", txt(lane.Scene)),
			cls("div", "shot-grid", gosx.Fragment(cards...)),
		))
	}

	if len(refs) > 0 {
		refCards := make([]gosx.Node, 0, len(refs))
		for _, ref := range refs {
			refCards = append(refCards, cls("article", "paper",
				el("img", attrs("src", ref.ThumbURL, "alt", ref.Title, "class", "reference-image", "loading", "lazy")),
				el("h3", txt(ref.Title)),
				el("p", txt(ref.Notes)),
			))
		}
		laneSections = append(laneSections, cls("section", "paper",
			cls("p", "eyebrow", txt("VISUAL REFERENCES")),
			el("h3", txt(fmt.Sprintf("%d reference image(s)", len(refs)))),
			cls("div", "reference-grid", gosx.Fragment(refCards...)),
		))
	}

	return el("section",
		attrs("data-beat-board", "true", "data-project-id", projectID),
		renderColorScriptStrip(colorScript, w.shots),
		cls("section", "paper continuity-lock-card", w.colorScriptLockControls(colorScript)),
		cls("section", "paper",
			cls("p", "eyebrow", txt("SPATIAL BEAT & REFERENCE BOARD")),
			el("h2", txt("Beat board · "+shotText(w.project, "title"))),
			cls("p", "fine", txt(fmt.Sprintf("%d scene lane(s) · %d shot(s) · %d visual reference(s). Drag to pan, scroll to zoom, or use the accessible card index below.", len(lanes), len(w.shots), len(refs)))),
			el("div", attrs("class", "button-row", "role", "toolbar", "aria-label", "Beat board viewport controls"),
				el("button", attrs("type", "button", "class", "button secondary", "data-board-zoom-in", "true"), txt("Zoom in +")),
				el("button", attrs("type", "button", "class", "button secondary", "data-board-zoom-out", "true"), txt("Zoom out −")),
				el("button", attrs("type", "button", "class", "button secondary", "data-board-fit", "true"), txt("Fit board")),
				el("button", attrs("type", "button", "class", "button secondary", "data-board-reset", "true"), txt("Reset view")),
				link("Open Sketch pad ↗", w.href("sketch", selectedShotID), "button primary"),
			),
			el("p", attrs("role", "status", "class", "fine", "data-board-status", "true"), txt("Drag to pan, scroll to zoom, click a shot card to inspect or double-click to sketch.")),
			gosx.CanvasBoard(boardProps),
		),
		el("section", attrs("aria-label", "Accessible beat board card index", "data-beat-board-index", "true"),
			fragment(laneSections...),
		),
	)
}
