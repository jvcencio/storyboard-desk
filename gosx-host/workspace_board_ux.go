package main

import (
	"fmt"
	"strconv"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"m31labs.dev/gosx"
)

const (
	readinessNeedsArt = "needs-art"
	readinessBlocked  = "blocked"
	readinessSketched = "sketched"
	readinessKeyframe = "keyframe"
	readinessClip     = "clip"
)

// shotReadiness describes the visual production stages present on a single shot
// and its highest readiness state for filtering and episode progress reporting.
type shotReadiness struct {
	State       string
	HasBlocking bool
	HasSketch   bool
	HasKeyframe bool
	HasClip     bool
	Approved    bool
}

// episodeReadinessSummary aggregates readiness counts across every shot in a
// project.
type episodeReadinessSummary struct {
	Total    int
	Covered  int
	Percent  int
	NeedsArt int
	Blocked  int
	Sketched int
	Keyframe int
	Clip     int
	Approved int
}

type readinessTake struct {
	ID       string `json:"id"`
	BinnedAt string `json:"binned_at"`
}

func shotHasBlocking(s ProjectDocument) bool {
	if s == nil {
		return false
	}
	if raw := s["blocking_scene"]; len(raw) > 0 && !nullJSON(raw) {
		return true
	}
	if raw := s["blocking_poster"]; len(raw) > 0 && !nullJSON(raw) {
		if shotText(object(s, "blocking_poster"), "path") != "" {
			return true
		}
	}
	return false
}

func computeShotReadiness(project, shot ProjectDocument) shotReadiness {
	if shot == nil {
		return shotReadiness{State: readinessNeedsArt}
	}
	r := shotReadiness{
		State:       readinessNeedsArt,
		HasBlocking: shotHasBlocking(shot),
	}

	selSketch := shotText(shot, "selected_sketch")
	selKeyframe := shotText(shot, "selected_keyframe")
	selClip := shotText(shot, "selected_clip")

	if raw := shot["assets"]; len(raw) > 0 && (selSketch != "" || selKeyframe != "" || selClip != "") {
		var takes []*readinessTake
		if err := jsonv2.Unmarshal(raw, &takes); err == nil {
			for _, take := range takes {
				if take == nil || take.BinnedAt != "" {
					continue
				}
				if selSketch != "" && take.ID == selSketch {
					r.HasSketch = true
				}
				if selKeyframe != "" && take.ID == selKeyframe {
					r.HasKeyframe = true
				}
				if selClip != "" && take.ID == selClip {
					r.HasClip = true
				}
			}
		} else {
			r.HasSketch = selectedAsset(shot, "sketch") != nil
			r.HasKeyframe = selectedAsset(shot, "keyframe") != nil
			r.HasClip = selectedAsset(shot, "clip") != nil
		}
	}

	if r.HasKeyframe && project != nil {
		if raw := shot["approval"]; len(raw) > 0 && !nullJSON(raw) {
			r.Approved = imageApproved(project, shot)
		}
	}

	switch {
	case r.HasClip:
		r.State = readinessClip
	case r.HasKeyframe:
		r.State = readinessKeyframe
	case r.HasSketch:
		r.State = readinessSketched
	case r.HasBlocking:
		r.State = readinessBlocked
	default:
		r.State = readinessNeedsArt
	}
	return r
}

func summarizeEpisodeReadiness(project ProjectDocument, shots []ProjectDocument) episodeReadinessSummary {
	summary := episodeReadinessSummary{Total: len(shots)}
	for _, s := range shots {
		r := computeShotReadiness(project, s)
		switch r.State {
		case readinessClip:
			summary.Clip++
		case readinessKeyframe:
			summary.Keyframe++
		case readinessSketched:
			summary.Sketched++
		case readinessBlocked:
			summary.Blocked++
		default:
			summary.NeedsArt++
		}
		if r.Approved {
			summary.Approved++
		}
	}
	summary.Covered = summary.Total - summary.NeedsArt
	if summary.Total > 0 {
		summary.Percent = (summary.Covered*100 + summary.Total/2) / summary.Total
		if summary.Percent > 100 {
			summary.Percent = 100
		}
	}
	return summary
}

func shotSearchText(s ProjectDocument) string {
	parts := make([]string, 0, 4)
	for _, field := range []string{"title", "scene", "purpose", "dialogue"} {
		if text := strings.TrimSpace(shotText(s, field)); text != "" {
			parts = append(parts, strings.ToLower(text))
		}
	}
	return strings.Join(parts, " ")
}

func (w workspacePage) shotCardAttrs(s ProjectDocument, index int) gosx.AttrList {
	r := computeShotReadiness(w.project, s)
	return attrs(
		"draggable", "true",
		"tabindex", "0",
		"data-shot-card-id", shotText(s, "id"),
		"data-shot-index", strconv.Itoa(index),
		"data-readiness", r.State,
		"data-search-text", shotSearchText(s),
	)
}

func (w workspacePage) readinessStrip() gosx.Node {
	summary := summarizeEpisodeReadiness(w.project, w.shots)
	progressMax := summary.Total
	if progressMax <= 0 {
		progressMax = 1
	}
	badges := []gosx.Node{
		cls("span", "readiness-badge readiness-badge-needs-art", attrs("data-readiness-count", readinessNeedsArt), txt(fmt.Sprintf("Needs art %d", summary.NeedsArt))),
		cls("span", "readiness-badge readiness-badge-blocked", attrs("data-readiness-count", readinessBlocked), txt(fmt.Sprintf("3D %d", summary.Blocked))),
		cls("span", "readiness-badge readiness-badge-sketched", attrs("data-readiness-count", readinessSketched), txt(fmt.Sprintf("Sketched %d", summary.Sketched))),
		cls("span", "readiness-badge readiness-badge-keyframe", attrs("data-readiness-count", readinessKeyframe), txt(fmt.Sprintf("Keyframe %d", summary.Keyframe))),
		cls("span", "readiness-badge readiness-badge-clip", attrs("data-readiness-count", readinessClip), txt(fmt.Sprintf("Clip %d", summary.Clip))),
	}
	if summary.Approved > 0 {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-approved", attrs("data-readiness-count", "approved"), txt(fmt.Sprintf("Approved %d", summary.Approved))))
	}
	summaryText := fmt.Sprintf("%d of %d shots covered (%d%%)", summary.Covered, summary.Total, summary.Percent)
	return cls("section", "readiness-strip", attrs("aria-label", "Episode readiness", "data-readiness-strip", "true"),
		cls("div", "readiness-strip-header",
			cls("span", "eyebrow", txt("EPISODE READINESS")),
			cls("strong", "readiness-summary", attrs("data-readiness-summary", "true"), txt(summaryText)),
		),
		el("progress", attrs(
			"class", "readiness-progress",
			"value", strconv.Itoa(summary.Covered),
			"max", strconv.Itoa(progressMax),
			"aria-label", "Episode visual coverage",
		), txt(fmt.Sprintf("%d%%", summary.Percent))),
		cls("div", "readiness-breakdown", gosx.Fragment(badges...)),
	)
}

func (w workspacePage) boardFilterBar() gosx.Node {
	visibleTotal := 0
	for _, s := range w.shots {
		if w.scene != "" && shotText(s, "scene") != w.scene {
			continue
		}
		visibleTotal++
	}
	pills := []struct {
		status string
		label  string
	}{
		{"all", "All"},
		{readinessNeedsArt, "Needs art"},
		{readinessBlocked, "3D blocked"},
		{readinessSketched, "Sketched"},
		{readinessKeyframe, "Keyframe"},
		{readinessClip, "Clip"},
	}
	pillNodes := make([]gosx.Node, 0, len(pills))
	for _, pill := range pills {
		className := "filter-pill"
		pressed := "false"
		if pill.status == "all" {
			className = "filter-pill active"
			pressed = "true"
		}
		pillNodes = append(pillNodes, el("button", attrs(
			"type", "button",
			"class", className,
			"data-board-status", pill.status,
			"aria-pressed", pressed,
		), txt(pill.label)))
	}
	return cls("div", "board-filter-bar", attrs("data-board-filter", "true", "role", "search", "aria-label", "Filter storyboard shots"),
		cls("div", "board-filter-search",
			el("input", attrs(
				"type", "search",
				"class", "board-search-input",
				"data-board-search", "true",
				"data-find-shot", "true",
				"title", "Enter #020 to find a shot by number. Press Enter to jump to the first match.",
				"placeholder", "Filter shots by title, scene, purpose…",
				"aria-label", "Filter shots by title, scene, purpose, or dialogue",
				"autocomplete", "off",
			)),
		),
		cls("div", "filter-pills", attrs("role", "group", "aria-label", "Filter shots by readiness"), gosx.Fragment(pillNodes...)),
		cls("span", "board-filter-count fine", attrs("data-board-filter-count", "true", "role", "status", "aria-live", "polite"),
			txt(fmt.Sprintf("Showing %d of %d shots", visibleTotal, visibleTotal))),
	)
}

func (w workspacePage) shotCardBadges(s ProjectDocument) gosx.Node {
	r := computeShotReadiness(w.project, s)
	badges := make([]gosx.Node, 0, 5)
	if r.HasBlocking {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-blocked", attrs("data-badge", "3d"), txt("3D")))
	}
	if r.HasSketch {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-sketched", attrs("data-badge", "sketch"), txt("Sketch")))
	}
	if r.HasKeyframe {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-keyframe", attrs("data-badge", "keyframe"), txt("Keyframe")))
	}
	if r.HasClip {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-clip", attrs("data-badge", "clip"), txt("Clip")))
	}
	if r.Approved {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-approved", attrs("data-badge", "approved"), txt("Approved")))
	}
	if len(badges) == 0 {
		badges = append(badges, cls("span", "readiness-badge readiness-badge-needs-art", attrs("data-badge", "needs-art"), txt("Needs art")))
	}
	return cls("div", "readiness-badges", attrs("aria-label", "Shot readiness"), gosx.Fragment(badges...))
}

func (w workspacePage) shotQuickActions(s ProjectDocument) gosx.Node {
	if w.shared {
		return gosx.Fragment()
	}
	projectID := shotText(w.project, "id")
	shotID := shotText(s, "id")
	return cls("div", "card-quick-actions", attrs("aria-label", "Quick actions"),
		link("Block", pageURL(projectID, "blocking", shotID, w.scene), "button secondary quick-action"),
		link("Sketch", pageURL(projectID, "sketch", shotID, w.scene), "button secondary quick-action"),
		link("Review", pageURL(projectID, "review", shotID, w.scene), "button secondary quick-action"),
	)
}
