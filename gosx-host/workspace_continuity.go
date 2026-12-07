package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/render/palette"
)

const colorScriptDriftThreshold = 0.26

type lockedColorSwatch struct {
	Hex   string  `json:"hex"`
	Name  string  `json:"name"`
	Share float64 `json:"share"`
}

type colorScriptLockData struct {
	LockedAt        string              `json:"locked_at"`
	Swatches        []lockedColorSwatch `json:"swatches"`
	ShotColors      map[string]string   `json:"shot_colors,omitempty"`
	ReferenceCount  int                 `json:"reference_count"`
	ReferenceTitles []string            `json:"reference_titles,omitempty"`
	SampledCount    int                 `json:"sampled_count"`
}

func readColorScriptLock(p ProjectDocument) *colorScriptLockData {
	if p == nil || len(p["color_script_lock"]) == 0 || nullJSON(p["color_script_lock"]) {
		return nil
	}
	var lock colorScriptLockData
	if err := json.Unmarshal(p["color_script_lock"], &lock); err != nil || len(lock.Swatches) == 0 {
		return nil
	}
	return &lock
}

func hexToOklab(hex string) (float64, float64, float64, bool) {
	hex = strings.TrimSpace(hex)
	if !blockingColour.MatchString(hex) {
		return 0, 0, 0, false
	}
	n, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	l, a, b := palette.RGBToOklab(uint32(n))
	return l, a, b, true
}

// shotColorDrift computes the minimum perceptual Oklab distance between a
// shot's dominant colour and the locked episode palette swatches.
func shotColorDrift(lock *colorScriptLockData, shotHex string) (float64, bool) {
	if lock == nil || len(lock.Swatches) == 0 || shotHex == "" {
		return 0, false
	}
	sl, sa, sb, ok := hexToOklab(shotHex)
	if !ok {
		return 0, false
	}
	minDist := math.Inf(1)
	for _, sw := range lock.Swatches {
		wl, wa, wb, wok := hexToOklab(sw.Hex)
		if !wok {
			continue
		}
		d := math.Sqrt((sl-wl)*(sl-wl) + (sa-wa)*(sa-wa) + (sb-wb)*(sb-wb))
		if d < minDist {
			minDist = d
		}
	}
	if math.IsInf(minDist, 1) {
		return 0, false
	}
	return math.Round(minDist*1000) / 1000, minDist > colorScriptDriftThreshold
}

// LockColorScript extracts the project's current Oklab episode color script and
// locks it onto the project so keyframe prompts and continuity indicators stay
// aligned across shots.
func (s *ProjectStore) LockColorScript(id string, rev int) (ProjectDocument, error) {
	current, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if rev < 0 || documentRevision(current) != rev {
		return nil, ErrRevision
	}
	shots, _ := documentShots(current)
	report := extractProjectColorScript(s, current, shots)
	if len(report.Palette) == 0 {
		return nil, fmt.Errorf("Add at least one sketch, keyframe, blocking poster, or visual reference before locking the color script")
	}

	swatches := make([]lockedColorSwatch, 0, len(report.Palette))
	for _, sw := range report.Palette {
		swatches = append(swatches, lockedColorSwatch{
			Hex:   strings.ToLower(sw.Hex),
			Name:  colourName(sw.Hex),
			Share: math.Round(sw.Share*1000) / 1000,
		})
	}
	refTitles := []string{}
	for _, ref := range list(current, "visual_references") {
		if t := strings.TrimSpace(shotText(ref, "title")); t != "" {
			refTitles = append(refTitles, t)
		}
	}

	lock := colorScriptLockData{
		LockedAt:        stamp(),
		Swatches:        swatches,
		ShotColors:      report.ShotColors,
		ReferenceCount:  len(list(current, "visual_references")),
		ReferenceTitles: refTitles,
		SampledCount:    report.SampledCount,
	}
	return s.mutate(id, rev, func(p ProjectDocument) error {
		p["color_script_lock"] = rawValue(lock)
		return nil
	})
}

// ClearColorScriptLock removes the locked episode color script from a project.
func (s *ProjectStore) ClearColorScriptLock(id string, rev int) (ProjectDocument, error) {
	return s.mutate(id, rev, func(p ProjectDocument) error {
		delete(p, "color_script_lock")
		return nil
	})
}

// colorScriptPromptGuide carries a locked Beat Board color script and shared
// visual reference names directly into keyframe composition and enhancement
// prompts. Returns "" when no color script lock is active so legacy projects
// remain byte-identical.
func colorScriptPromptGuide(p, s ProjectDocument) string {
	lock := readColorScriptLock(p)
	if lock == nil {
		return ""
	}
	limit := min(5, len(lock.Swatches))
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		sw := lock.Swatches[i]
		name := sw.Name
		if name == "" {
			name = colourName(sw.Hex)
		}
		pct := int(math.Round(sw.Share * 100))
		parts = append(parts, fmt.Sprintf("%s (%s, %d%%)", name, strings.ToUpper(sw.Hex), pct))
	}
	guide := "EPISODE COLOR SCRIPT (LOCKED): Hold cross-shot color continuity with the locked palette — " + strings.Join(parts, ", ") + "."
	if s != nil {
		if shotHex := lock.ShotColors[shotText(s, "id")]; shotHex != "" {
			guide += fmt.Sprintf(" Target shot color anchor: %s (%s).", colourName(shotHex), strings.ToUpper(shotHex))
		}
	}
	if len(lock.ReferenceTitles) > 0 {
		guide += " Locked appearance references: " + strings.Join(lock.ReferenceTitles, ", ") + "."
	}
	return guide
}

func (w workspacePage) colorScriptLockControls(report colorScriptReport) gosx.Node {
	if w.project == nil {
		return gosx.Fragment()
	}
	lock := readColorScriptLock(w.project)
	lockControls := w.controls("/color-script-lock")
	lockLabel := "Lock color script into keyframe prompts"
	if lock != nil {
		lockLabel = "Refresh color script lock"
	}
	lockBtnAttrs := attrs("type", "submit", "class", "button primary")
	if len(report.Palette) == 0 {
		lockBtnAttrs = append(lockBtnAttrs, attrs("disabled", "disabled")...)
	}
	lockControls = append(lockControls, el("button", lockBtnAttrs, txt(lockLabel)))

	nodes := []any{el("form", append([]any{attrs("class", "continuity-inline-form")}, lockControls...)...)}
	if lock != nil {
		clearControls := w.controls("/color-script-clear")
		clearControls = append(clearControls, el("button", attrs("type", "submit", "class", "button secondary"), txt("Unlock color script")))
		nodes = append(nodes, el("form", append([]any{attrs("class", "continuity-inline-form")}, clearControls...)...))
	}

	var statusLine gosx.Node
	if lock != nil {
		statusLine = cls("p", "fine continuity-lock-note", attrs("data-color-script-locked", "true"),
			txt(fmt.Sprintf("Locked into keyframe prompts (%d swatches · %d visual ref(s)). Every composition and enhancement prompt now carries this palette.", len(lock.Swatches), lock.ReferenceCount)))
	}
	return cls("div", "continuity-lock-bar", statusLine, cls("div", "button-row", fragment(nodes...)))
}

// shotContinuityStrip renders a compact cross-shot continuity & reference-lock
// status strip inside the Shot Editor (zero inline styles).
func shotContinuityStrip(project, shot ProjectDocument, canvasURL, refsURL string) gosx.Node {
	if project == nil || shot == nil {
		return gosx.Fragment()
	}
	lock := readColorScriptLock(project)
	refCount := len(list(project, "visual_references"))
	pills := make([]any, 0, 4)

	if lock != nil {
		pills = append(pills, el("a", attrs("href", canvasURL, "class", "continuity-pill is-locked", "data-continuity-color-lock", "true"),
			txt(fmt.Sprintf("Color script locked · %d swatches", len(lock.Swatches)))))
		if shotHex := lock.ShotColors[shotText(shot, "id")]; shotHex != "" {
			if dist, drifted := shotColorDrift(lock, shotHex); drifted {
				pills = append(pills, cls("span", "continuity-pill is-drift", attrs("data-continuity-color-drift", "true", "title", fmt.Sprintf("Oklab ΔE %.3f from locked episode palette", dist)),
					txt(fmt.Sprintf("Color drift · %s", colourName(shotHex)))))
			} else {
				pills = append(pills, cls("span", "continuity-pill is-aligned", attrs("data-continuity-color-aligned", "true"),
					txt(fmt.Sprintf("Palette aligned · %s", colourName(shotHex)))))
			}
		}
	} else {
		pills = append(pills, el("a", attrs("href", canvasURL, "class", "continuity-pill is-muted", "data-continuity-color-lock", "false"),
			txt("Color script unlocked")))
	}

	if refCount > 0 {
		pills = append(pills, el("a", attrs("href", refsURL, "class", "continuity-pill is-locked", "data-continuity-refs", strconv.Itoa(refCount)),
			txt(fmt.Sprintf("%d ref(s) locked", refCount))))
	} else {
		pills = append(pills, el("a", attrs("href", refsURL, "class", "continuity-pill is-muted", "data-continuity-refs", "0"),
			txt("No visual refs")))
	}

	if spec, err := readBlockingScene(shot); err == nil && len(shot["blocking_scene"]) > 0 {
		label := fmt.Sprintf("3D blocking · %d actor(s)", len(spec.Actors))
		if len(spec.Props) > 0 {
			label += fmt.Sprintf(", %d prop(s)", len(spec.Props))
		}
		pills = append(pills, cls("span", "continuity-pill is-aligned", attrs("data-continuity-blocking", "true"), txt(label)))
	}

	return cls("div", "continuity-strip", attrs("aria-label", "Visual continuity locks", "data-continuity-strip", "true"), fragment(pills...))
}
