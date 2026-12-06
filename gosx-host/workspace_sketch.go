package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

const (
	sketchImageLimit   = 4 << 20
	sketchMinDimension = 64
	sketchMaxDimension = 1920
	sketchMaxPixels    = 1920 * 1080
)

type sketchSwatch struct {
	Key   string
	Label string
	Hex   string
}

var sketchSwatches = []sketchSwatch{
	{Key: "ink", Label: "Charcoal ink", Hex: "#27342d"},
	{Key: "paper", Label: "Paper white", Hex: "#fffef9"},
	{Key: "action", Label: "Terracotta action", Hex: "#b84a32"},
	{Key: "camera", Label: "Camera blue", Hex: "#2667a8"},
	{Key: "gold", Label: "Highlight gold", Hex: "#d49b2a"},
}

type sketchTool struct {
	Key   string
	Label string
	Title string
}

var sketchTools = []sketchTool{
	{Key: "brush", Label: "Ink brush", Title: "Freehand ink brush with adjustable width"},
	{Key: "eraser", Label: "Eraser", Title: "Erase ink strokes without disturbing the underlay"},
	{Key: "line", Label: "Straight line", Title: "Drag to draw a straight composition or horizon line"},
	{Key: "camera_arrow", Label: "Camera move", Title: "Blue directional arrow showing camera pan, push, or tilt"},
	{Key: "action_arrow", Label: "Actor action", Title: "Terracotta directional arrow showing subject movement"},
}

type sketchUnderlay struct {
	Key   string
	Label string
	URL   string
}

type sketchSaveResult struct {
	Project  ProjectDocument
	AssetID  string
	Path     string
	SHA256   string
	Take     int
	Selected bool
	Revision int
}

func sketchCanvasSize(aspect string) (int, int) {
	switch strings.TrimSpace(aspect) {
	case "9:16":
		return 540, 960
	case "1:1":
		return 720, 720
	default:
		return 960, 540
	}
}

// sketchUnderlays collects available onion-skin reference images for the
// selected shot: its saved 3D blocking poster, selected keyframe, selected
// sketch, and the preceding shot's primary image for continuity tracing.
func sketchUnderlays(project ProjectDocument, shots []ProjectDocument, shot ProjectDocument) []sketchUnderlay {
	if project == nil || shot == nil {
		return nil
	}
	projectID := shotText(project, "id")
	shotID := shotText(shot, "id")
	var items []sketchUnderlay

	if poster, state := blockingPoster(project, shot); poster != nil && shotText(poster, "path") != "" {
		label := "3D blocking poster"
		if state == blockingPosterStale {
			label = "3D blocking poster (previous staging)"
		}
		items = append(items, sketchUnderlay{
			Key:   "blocking",
			Label: label,
			URL:   mediaURL(projectID, shotText(poster, "path")),
		})
	}
	if kf := selectedAsset(shot, "keyframe"); kf != nil && shotText(kf, "path") != "" {
		items = append(items, sketchUnderlay{
			Key:   "keyframe",
			Label: "Selected keyframe",
			URL:   mediaURL(projectID, shotText(kf, "path")),
		})
	}
	if sk := selectedAsset(shot, "sketch"); sk != nil && shotText(sk, "path") != "" {
		items = append(items, sketchUnderlay{
			Key:   "sketch",
			Label: "Selected sketch",
			URL:   mediaURL(projectID, shotText(sk, "path")),
		})
	}
	for i, candidate := range shots {
		if shotText(candidate, "id") != shotID {
			continue
		}
		if i > 0 {
			prev := shots[i-1]
			prevPath := ""
			if path, ok := boardPreview(prev); ok && path != "" {
				prevPath = path
			} else if poster, _ := blockingPoster(project, prev); poster != nil {
				prevPath = shotText(poster, "path")
			}
			if prevPath != "" {
				title := shotText(prev, "title")
				if title == "" {
					title = fmt.Sprintf("Shot %03d", i*10)
				}
				items = append(items, sketchUnderlay{
					Key:   "previous",
					Label: "Previous shot · " + title,
					URL:   mediaURL(projectID, prevPath),
				})
			}
		}
		break
	}
	return items
}

// decodeSketchDataURL validates a PNG data URL from the sketch pad and returns
// its raw PNG bytes and pixel dimensions.
func decodeSketchDataURL(raw string) ([]byte, int, int, error) {
	const prefix = "data:image/png;base64,"
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, prefix) {
		return nil, 0, 0, fmt.Errorf("sketch image must be a PNG data URL")
	}
	payload := strings.TrimPrefix(trimmed, prefix)
	if payload == "" {
		return nil, 0, 0, fmt.Errorf("sketch image is empty")
	}
	if base64.StdEncoding.DecodedLen(len(payload)) > sketchImageLimit+3 {
		return nil, 0, 0, fmt.Errorf("sketch PNG exceeds the 4 MiB limit")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return nil, 0, 0, fmt.Errorf("sketch image could not be decoded")
	}
	if len(data) > sketchImageLimit {
		return nil, 0, 0, fmt.Errorf("sketch PNG exceeds the 4 MiB limit")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sketch upload must be a valid PNG image")
	}
	if cfg.Width < sketchMinDimension || cfg.Height < sketchMinDimension ||
		cfg.Width > sketchMaxDimension || cfg.Height > sketchMaxDimension ||
		cfg.Width*cfg.Height > sketchMaxPixels {
		return nil, 0, 0, fmt.Errorf("sketch PNG must be between %d and %d pixels per side", sketchMinDimension, sketchMaxDimension)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, 0, 0, fmt.Errorf("sketch PNG data is corrupt")
	}
	return data, cfg.Width, cfg.Height, nil
}

// saveSketchPNG imports a validated PNG canvas drawing as a real SHA-256
// "sketch" take on the shot, and optionally selects it as the shot's active
// composition sketch.
func (s *ProjectStore) saveSketchPNG(projectID, shotID string, rev int, pngBytes []byte, selectSketch bool) (sketchSaveResult, error) {
	var res sketchSaveResult
	updated, err := s.importMedia(projectID, shotID, "sketch", "canvas-sketch.png", int64(len(pngBytes)), bytes.NewReader(pngBytes), rev, "", "", nil)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256(pngBytes)
	digest := hex.EncodeToString(sum[:])

	shot, err := findShot(updated, shotID)
	if err != nil {
		return res, err
	}
	assets := list(shot, "assets")
	var created ProjectDocument
	for i := len(assets) - 1; i >= 0; i-- {
		a := assets[i]
		if shotText(a, "kind") == "sketch" && shotText(a, "sha256") == digest {
			created = a
			break
		}
	}
	if created == nil {
		return res, fmt.Errorf("saved sketch take could not be located")
	}
	aid := shotText(created, "id")
	selected := false
	if selectSketch && aid != "" {
		chosen, err := s.Choose(projectID, shotID, "sketch", aid, false, documentRevision(updated))
		if err != nil {
			return res, err
		}
		updated = chosen
		selected = true
	}
	res = sketchSaveResult{
		Project:  updated,
		AssetID:  aid,
		Path:     shotText(created, "path"),
		SHA256:   digest,
		Take:     int(number(created, "take")),
		Selected: selected,
		Revision: documentRevision(updated),
	}
	return res, nil
}

func (h *workspaceHandler) sketchSaveRequest(rw http.ResponseWriter, r *http.Request) {
	values := r.PostForm
	projectID := values.Get("project")
	shotID := values.Get("shot")
	wantsJSON := strings.Contains(r.Header.Get("Accept"), "application/json")

	writeErr := func(status int, msg string) {
		if wantsJSON {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(status)
			_ = json.NewEncoder(rw).Encode(map[string]string{"error": msg})
			return
		}
		http.Error(rw, msg, status)
	}

	rev, err := strconv.Atoi(values.Get("revision"))
	if err != nil {
		writeErr(http.StatusBadRequest, "Invalid revision")
		return
	}
	pngBytes, _, _, err := decodeSketchDataURL(values.Get("image"))
	if err != nil {
		writeErr(http.StatusBadRequest, err.Error())
		return
	}
	selectSketch := values.Get("select_sketch") == "true"
	result, err := h.store.saveSketchPNG(projectID, shotID, rev, pngBytes, selectSketch)
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, ErrRevision):
			status = http.StatusConflict
		case errors.Is(err, ErrNotFound):
			status = http.StatusNotFound
		}
		writeErr(status, err.Error())
		return
	}
	if h.onSave != nil {
		h.onSave(result.Revision)
	}
	if wantsJSON {
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(map[string]any{
			"revision": result.Revision,
			"asset_id": result.AssetID,
			"take":     result.Take,
			"sha256":   result.SHA256,
			"selected": result.Selected,
			"url":      mediaURL(projectID, result.Path),
		})
		return
	}
	http.Redirect(rw, r, pageURL(projectID, "sketch", shotID, values.Get("scene_filter")), http.StatusSeeOther)
}

func sketchSwatchChip(hexColor string) gosx.Node {
	return el("svg",
		attrs("width", "16", "height", "16", "viewBox", "0 0 16 16", "aria-hidden", "true"),
		el("rect", attrs("x", "1", "y", "1", "width", "14", "height", "14", "rx", "3", "fill", hexColor, "stroke", "#27342d", "stroke-width", "1.2")),
	)
}

func (w workspacePage) sketchPad() gosx.Node {
	if w.shot == nil {
		return cls("section", "paper", el("h2", txt("Sketch pad")), el("p", txt("Add or select a shot before sketching.")))
	}
	projectID := shotText(w.project, "id")
	shotID := shotText(w.shot, "id")
	aspect := shotText(w.project, "aspect")
	canvasW, canvasH := sketchCanvasSize(aspect)
	underlays := sketchUnderlays(w.project, w.shots, w.shot)

	defaultUnderlay := ""
	if len(underlays) > 0 && underlays[0].Key == "blocking" {
		defaultUnderlay = underlays[0].URL
	}

	shotSwitch := []any{
		attrs("method", "get", "action", "/", "class", "scene-filter"),
		hidden("project", projectID),
		hidden("view", "sketch"),
		w.shotSelector("shot", shotID),
		button("Open shot"),
		link("Edit 3D blocking ↗", w.href("blocking", shotID), "button secondary"),
		link("Media library ↗", w.href("library", shotID), "button secondary"),
	}

	toolButtons := make([]any, 0, len(sketchTools)+1)
	toolButtons = append(toolButtons, attrs("role", "group", "aria-label", "Drawing tools", "class", "button-row"))
	for i, tool := range sketchTools {
		pressed := "false"
		class := "button secondary"
		if i == 0 {
			pressed = "true"
			class = "button primary"
		}
		toolButtons = append(toolButtons, el("button",
			attrs("type", "button", "class", class, "data-sketch-tool", tool.Key, "aria-pressed", pressed, "title", tool.Title),
			txt(tool.Label),
		))
	}

	swatchButtons := make([]any, 0, len(sketchSwatches)+1)
	swatchButtons = append(swatchButtons, attrs("role", "group", "aria-label", "Ink colours", "class", "button-row"))
	for i, swatch := range sketchSwatches {
		pressed := "false"
		class := "button secondary"
		if i == 0 {
			pressed = "true"
			class = "button primary"
		}
		swatchButtons = append(swatchButtons, el("button",
			attrs("type", "button", "class", class, "data-sketch-color", swatch.Hex, "aria-pressed", pressed, "title", swatch.Label),
			sketchSwatchChip(swatch.Hex),
			txt(swatch.Label),
		))
	}

	underlayOptions := []any{
		attrs("name", "underlay", "data-sketch-underlay", "true"),
		el("option", attrs("value", ""), txt("None · blank paper")),
	}
	for _, u := range underlays {
		optAttrs := attrs("value", u.URL, "data-underlay-key", u.Key)
		if u.URL == defaultUnderlay {
			optAttrs = append(optAttrs, attrs("selected", "selected")...)
		}
		underlayOptions = append(underlayOptions, el("option", optAttrs, txt(u.Label)))
	}

	selectChecked := !imageApproved(w.project, w.shot)
	selectCheckboxAttrs := attrs("type", "checkbox", "name", "select_sketch", "value", "true", "data-sketch-select", "true")
	if selectChecked {
		selectCheckboxAttrs = append(selectCheckboxAttrs, attrs("checked", "checked")...)
	}
	selectNote := "Immediately makes the saved drawing this shot's active composition sketch for review and generation."
	if !selectChecked {
		selectNote = "This shot already has an approved finished image. Leave unchecked to keep the approval intact, or check to replace the selected sketch."
	}

	saveFormChildren := []any{
		attrs("method", "post", "action", "/sketch/save", "data-sketch-form", "true"),
		hidden("csrf", w.csrf),
		hidden("project", projectID),
		hidden("shot", shotID),
		hidden("revision", strconv.Itoa(documentRevision(w.project))),
		hidden("view", "sketch"),
		hidden("scene_filter", w.scene),
		el("label",
			el("input", selectCheckboxAttrs),
			txt("Select as shot's composition sketch"),
		),
		cls("p", "fine", txt(selectNote)),
		el("div", attrs("class", "button-row"),
			el("button", attrs("type", "button", "class", "button primary", "data-sketch-save", "true"), txt("Save as Sketch Take")),
			el("button", attrs("type", "button", "class", "button secondary", "data-sketch-undo", "true", "disabled", "disabled"), txt("Undo")),
			el("button", attrs("type", "button", "class", "button secondary", "data-sketch-redo", "true", "disabled", "disabled"), txt("Redo")),
			el("button", attrs("type", "button", "class", "button secondary", "data-sketch-clear", "true"), txt("Clear canvas")),
		),
		el("p", attrs("role", "status", "class", "status", "data-sketch-status", "true"), txt("Ready to draw · strokes stay local until saved.")),
	}

	existingSketches := []any{}
	for _, a := range list(w.shot, "assets") {
		if shotText(a, "kind") != "sketch" || shotText(a, "binned_at") != "" {
			continue
		}
		aid := shotText(a, "id")
		badge := fmt.Sprintf("Sketch · take %g", number(a, "take"))
		if shotText(w.shot, "selected_sketch") == aid {
			badge += " · selected"
		}
		existingSketches = append(existingSketches, cls("article", "paper take-card",
			el("h3", txt(badge)),
			el("img", attrs("src", mediaURL(projectID, shotText(a, "path")), "alt", badge, "loading", "lazy")),
			cls("p", "fine", txt(shotText(a, "original_name"))),
		))
	}
	var takesSection gosx.Node
	if len(existingSketches) > 0 {
		takesSection = cls("section", "paper",
			el("h3", txt("Saved sketch takes for this shot")),
			cls("div", "media-grid", attrs("data-sketch-takes", "true"), fragment(existingSketches...)),
		)
	} else {
		takesSection = cls("section", "paper",
			el("h3", txt("Saved sketch takes for this shot")),
			cls("div", "media-grid", attrs("data-sketch-takes", "true"),
				cls("p", "fine", attrs("data-sketch-empty", "true"), txt("No saved sketches yet. Draw above and save to create take 1.")),
			),
		)
	}

	return el("section",
		attrs("data-sketch-editor", "true",
			"data-aspect", aspect,
			"data-canvas-width", strconv.Itoa(canvasW),
			"data-canvas-height", strconv.Itoa(canvasH)),
		el("form", shotSwitch...),
		cls("div", "paper",
			cls("p", "eyebrow", txt("IN-APP 2D COMPOSITION STUDIO")),
			el("h2", txt("Sketch pad · "+shotText(w.shot, "title"))),
			cls("p", "fine", txt(fmt.Sprintf("%s · %dx%d px · %s · Works offline across Windows, macOS, and Linux.", aspect, canvasW, canvasH, shotText(w.shot, "purpose")))),
			el("fieldset",
				el("legend", txt("Tools")),
				el("div", toolButtons...),
				el("label",
					txt("Stroke width · "),
					el("span", attrs("data-sketch-width-label", "true"), txt("5 px")),
					el("input", attrs("type", "range", "min", "2", "max", "24", "value", "5", "data-sketch-width", "true")),
				),
				el("label",
					el("input", attrs("type", "checkbox", "checked", "checked", "data-sketch-guides", "true")),
					txt("Show Rule-of-Thirds & Safe-Frame guides (hidden in saved PNG)"),
				),
			),
			el("fieldset",
				el("legend", txt("Ink palette")),
				el("div", swatchButtons...),
			),
			el("fieldset",
				el("legend", txt("Onion-skin underlay")),
				el("label", txt("Reference beneath canvas"), el("select", underlayOptions...)),
				el("label",
					txt("Underlay opacity · "),
					el("span", attrs("data-sketch-opacity-label", "true"), txt("35%")),
					el("input", attrs("type", "range", "min", "0", "max", "100", "value", "35", "data-sketch-opacity", "true")),
				),
				el("label",
					el("input", attrs("type", "checkbox", "checked", "checked", "data-sketch-bake-underlay", "true")),
					txt("Include underlay in saved sketch take"),
				),
			),
			el("div", attrs("class", "sketch-stage"),
				el("canvas", attrs(
					"id", "sketch-canvas",
					"width", strconv.Itoa(canvasW),
					"height", strconv.Itoa(canvasH),
					"data-sketch-canvas", "true",
					"aria-label", "Composition sketch canvas for "+shotText(w.shot, "title"),
					"tabindex", "0",
				)),
			),
			cls("p", "fine", txt("Draw with mouse, trackpad, or stylus. Shortcuts: Ctrl/Cmd+Z to undo, Ctrl/Cmd+Y to redo.")),
			el("form", saveFormChildren...),
		),
		takesSection,
	)
}
