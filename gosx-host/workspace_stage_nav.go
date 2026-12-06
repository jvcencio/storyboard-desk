package main

import (
	"m31labs.dev/gosx"
	"m31labs.dev/gosx/command"
)

type studioStageTab struct {
	View  string
	Label string
}

type studioStage struct {
	ID          string
	Number      string
	Label       string
	DefaultView string
	Views       []studioStageTab
}

// studioStageForView maps any workspace view name to its owning director stage.
// Unknown or empty views default to "stage" (matching workspacePage.render's
// fallback to the storyboard board view).
func studioStageForView(view string) string {
	switch view {
	case "direction", "planning", "music", "episode", "references":
		return "story"
	case "board", "canvas", "sketch", "blocking":
		return "stage"
	case "review", "scene-audio", "sections", "compare":
		return "cut"
	case "library", "generate", "scouting":
		return "produce"
	case "exports", "handoff":
		return "ship"
	default:
		return "stage"
	}
}

// studioStages returns the 5 ordered director production stages with mode-aware
// sub-view ordering. Every view remains reachable in every mode.
func studioStages(p ProjectDocument) []studioStage {
	isAudioFirst := audioFirst(p)
	isMusicVideo := boolean(p, "music_video")

	storyViews := []studioStageTab{
		{View: "direction", Label: "Brief & appearance"},
		{View: "planning", Label: "Song planning"},
		{View: "music", Label: "Music & lyrics"},
		{View: "episode", Label: "Episode map"},
		{View: "references", Label: "References"},
	}
	if isMusicVideo && !isAudioFirst {
		storyViews = []studioStageTab{
			{View: "planning", Label: "Song planning"},
			{View: "music", Label: "Music & lyrics"},
			{View: "direction", Label: "Brief & appearance"},
			{View: "episode", Label: "Episode map"},
			{View: "references", Label: "References"},
		}
	}

	cutViews := []studioStageTab{
		{View: "review", Label: "Review sequence"},
		{View: "scene-audio", Label: "Scene audio"},
		{View: "sections", Label: "Song sections"},
		{View: "compare", Label: "Compare cuts"},
	}
	if isAudioFirst {
		cutViews = []studioStageTab{
			{View: "scene-audio", Label: "Scene audio"},
			{View: "review", Label: "Review sequence"},
			{View: "compare", Label: "Compare cuts"},
			{View: "sections", Label: "Song sections"},
		}
	} else if isMusicVideo {
		cutViews = []studioStageTab{
			{View: "sections", Label: "Song sections"},
			{View: "review", Label: "Review sequence"},
			{View: "scene-audio", Label: "Scene audio"},
			{View: "compare", Label: "Compare cuts"},
		}
	}

	return []studioStage{
		{
			ID:          "story",
			Number:      "1",
			Label:       "Story & Plan",
			DefaultView: "direction",
			Views:       storyViews,
		},
		{
			ID:          "stage",
			Number:      "2",
			Label:       "Stage & Draw",
			DefaultView: "board",
			Views: []studioStageTab{
				{View: "board", Label: "Storyboard"},
				{View: "canvas", Label: "Beat board"},
				{View: "sketch", Label: "Sketch pad"},
			},
		},
		{
			ID:          "cut",
			Number:      "3",
			Label:       "Perform & Cut",
			DefaultView: "review",
			Views:       cutViews,
		},
		{
			ID:          "produce",
			Number:      "4",
			Label:       "Produce",
			DefaultView: "library",
			Views: []studioStageTab{
				{View: "library", Label: "Media Library"},
				{View: "generate", Label: "Generate"},
				{View: "scouting", Label: "Scouting library"},
			},
		},
		{
			ID:          "ship",
			Number:      "5",
			Label:       "Ship",
			DefaultView: "exports",
			Views: []studioStageTab{
				{View: "exports", Label: "Exports & release"},
				{View: "handoff", Label: "Plans & handoffs"},
			},
		},
	}
}

var workbenchShortcutViews = []studioStageTab{
	{View: "board", Label: "Storyboard"},
	{View: "review", Label: "Review sequence"},
	{View: "library", Label: "Media Library"},
	{View: "generate", Label: "Generate"},
	{View: "music", Label: "Music & lyrics"},
	{View: "sections", Label: "Song sections"},
}

func (w workspacePage) stageSubTabLink(view, label, shotID, extraClass string, active bool) gosx.Node {
	class := "tab stage-subtab"
	if extraClass != "" {
		class += " " + extraClass
	}
	if active {
		class += " active"
	}
	pairs := []string{
		"href", w.href(view, shotID),
		"class", class,
		"data-studio-view", view,
		"data-view-tab", view,
	}
	if active {
		pairs = append(pairs, "aria-current", "page")
	}
	if chord := workbenchViewShortcut(view); chord != "" {
		if shortcuts := command.KeyShortcuts(chord); shortcuts != "" {
			pairs = append(pairs, "aria-keyshortcuts", shortcuts)
		}
	}
	return el("a", attrs(pairs...), txt(label))
}

// studioStageNav renders the calm two-tier director navigation:
// 1. Primary 5-stage production bar (nav.stage-tabs)
// 2. Active stage's sub-view pill bar (nav.tabs.stage-subtabs)
// Plus visually hidden shortcut anchors so Alt+1..Alt+6 work from any stage.
func (w workspacePage) studioStageNav() gosx.Node {
	activeView := w.view
	if activeView == "" {
		activeView = "board"
	}
	activeStageID := studioStageForView(activeView)
	stages := studioStages(w.project)

	var activeStage studioStage
	stageNodes := make([]any, 0, len(stages))
	for _, st := range stages {
		isCurrent := st.ID == activeStageID
		if isCurrent {
			activeStage = st
		}
		class := "stage-tab"
		pairs := []string{
			"href", w.href(st.DefaultView, ""),
			"class", class,
			"data-stage", st.ID,
		}
		if isCurrent {
			pairs[3] = "stage-tab active"
			pairs = append(pairs, "aria-current", "page")
		}
		stageNodes = append(stageNodes, el("a",
			attrs(pairs...),
			cls("span", "stage-step", attrs("aria-hidden", "true"), txt(st.Number)),
			cls("span", "stage-label", txt(st.Label)),
		))
	}

	renderedViews := make(map[string]bool, len(activeStage.Views)+1)
	subNodes := make([]any, 0, len(activeStage.Views)+1)
	for _, sub := range activeStage.Views {
		renderedViews[sub.View] = true
		subNodes = append(subNodes, w.stageSubTabLink(sub.View, sub.Label, "", "", activeView == sub.View))
	}
	if activeStage.ID == "stage" && w.shot != nil && !w.shared {
		renderedViews["blocking"] = true
		subNodes = append(subNodes, w.stageSubTabLink(
			"blocking",
			"3D Blocking",
			shotText(w.shot, "id"),
			"stage-blocking-link blocking-open",
			activeView == "blocking",
		))
	}

	// Keep Alt+1..Alt+6 targets present in the DOM for workbenchClient.openView
	// regardless of which stage is currently active.
	shortcutNodes := make([]any, 0, len(workbenchShortcutViews))
	for _, sc := range workbenchShortcutViews {
		if renderedViews[sc.View] {
			continue
		}
		shortcutNodes = append(shortcutNodes, w.viewTabLink(sc.View, sc.Label, "tab stage-shortcut-anchor"))
	}

	children := []any{
		cls("nav", "stage-tabs",
			attrs("aria-label", "Production stages", "data-stage-nav", "true"),
			fragment(stageNodes...),
		),
		cls("nav", "tabs stage-subtabs",
			attrs("aria-label", "Workspace views", "data-stage-subnav", "true", "data-active-stage", activeStage.ID),
			fragment(subNodes...),
		),
	}
	if len(shortcutNodes) > 0 {
		children = append(children, cls("div", "stage-shortcut-anchors", attrs("aria-hidden", "true"), fragment(shortcutNodes...)))
	}
	return cls("div", "studio-stage-nav", attrs("data-studio-stage-nav", "true"), fragment(children...))
}
