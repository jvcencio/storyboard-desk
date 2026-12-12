package main

import (
	"fmt"
	"math"

	"m31labs.dev/gosx"
)

type reviewRow struct {
	title    string
	kind     string
	duration float64
	start    float64
	node     gosx.Node
}

func formatReviewTimecode(seconds float64) string {
	if seconds < 0 || !finite(seconds) {
		seconds = 0
	}
	totalFrames := int(math.Floor(seconds*24 + 1e-6))
	frames := totalFrames % 24
	totalSec := totalFrames / 24
	mins := totalSec / 60
	secs := totalSec % 60
	return fmt.Sprintf("%02d:%02d.%02d", mins, secs, frames)
}

func (w workspacePage) review() gosx.Node {
	// Long sequences reuse one media element instead of mounting every
	// clip at once. A jump from the board also needs the shot picker.
	const maxInlineReviewShots = 64
	if w.labMode() || w.inspection() || w.reviewFrom != "" || len(w.shots) > maxInlineReviewShots {
		return w.compactReview()
	}
	items := make([]reviewRow, 0, len(w.shots))
	elapsed := 0.0
	projectID := shotText(w.project, "id")
	for i, s := range w.shots {
		duration := number(s, "duration")
		title := shotText(s, "title")
		a := selectedAsset(s, "clip", "keyframe", "sketch")
		kind := "gap"
		available := duration
		inSeconds := 0.0
		var sourceBadge gosx.Node
		hasSourceBadge := false
		var preview gosx.Node
		if a != nil {
			kind = shotText(a, "kind")
			inSeconds = number(a, "in_seconds")
			if kind == "clip" {
				available = max(0, rangeEnd(a)-inSeconds)
			}
			preview = w.reviewPreview(a)
		} else if poster, state := blockingPoster(w.project, s); state == blockingPosterCurrent {
			kind = "blocking_poster"
			available = duration
			sourceBadge = cls("p", "eyebrow", attrs("data-review-source", "blocking_poster"), txt("Blocking study"))
			hasSourceBadge = true
			preview = el("img", attrs("src", mediaURL(projectID, shotText(poster, "path")), "alt", "Blocking study for "+title, "loading", "lazy"))
		} else {
			preview = cls("div", "review-gap", el("h2", txt("No selected take")), el("p", txt("Choose media for this shot before continuing the sequence.")))
		}
		start, sceneSrc := elapsed, ""
		if audioFirst(w.project) {
			timing := timingForScene(w.project, s)
			master := lockedPerformance(w.project, s, timing)
			if master != nil {
				start = timing.start
				sceneSrc = mediaURL(projectID, shotText(master, "path"))
				if a == nil && !hasSourceBadge {
					kind = "audio"
					preview = cls("div", "review-gap", el("p", txt(shotText(s, "dialogue"))), el("p", txt("Picture pending")))
				}
			}
		}
		children := []any{
			attrs(
				"data-review-shot", "true",
				"data-scene-src", sceneSrc,
				"data-shot-index", fmt.Sprint(i),
				"data-shot-title", title,
				"data-duration", fmt.Sprint(duration),
				"data-song-start", fmt.Sprint(start),
				"data-start", fmt.Sprint(inSeconds),
				"data-available", fmt.Sprint(available),
				"data-kind", kind,
			),
			el("h2", txt(title)),
		}
		if hasSourceBadge {
			children = append(children, sourceBadge)
		}
		children = append(children, preview, el("p", txt(shotText(s, "purpose"))), link("Choose a take ↗", w.href("library", shotText(s, "id")), "button secondary"))
		items = append(items, reviewRow{
			title:    title,
			kind:     kind,
			duration: duration,
			start:    elapsed,
			node:     cls("article", "review-shot", children...),
		})
		elapsed += duration
	}
	description := "Playback follows storyboard order and target durations, falls back to current blocking studies when no take is selected, stops at true gaps, and never stretches a source take. Clips are muted; the original song supplies music."
	if audioFirst(w.project) {
		description = "Hear the locked scene performance across storyboard cuts. Shots awaiting picture show the script or blocking study. Playback pauses at a scene awaiting audio approval."
	}
	return w.sequenceReview("Review the selected sequence", description, items)
}

func (w workspacePage) reviewPreview(a ProjectDocument) gosx.Node {
	if shotText(a, "kind") == "clip" {
		return el("video", attrs("src", mediaURL(shotText(w.project, "id"), shotText(a, "path")), "muted", "muted", "playsinline", "playsinline", "preload", "metadata"))
	}
	return w.assetPreview(a)
}

func (w workspacePage) sequenceReview(title, description string, items []reviewRow) gosx.Node {
	totalDuration := 0.0
	rows := make([]any, 0, len(items))
	for _, item := range items {
		totalDuration += max(0, item.duration)
		rows = append(rows, item.node)
	}

	speedControls := el("div", attrs("class", "button-row", "role", "group", "aria-label", "Playback speed"),
		cls("span", "fine", txt("Speed")),
		el("button", attrs("type", "button", "class", "button secondary", "data-review-speed", "0.5", "aria-pressed", "false"), txt("0.5x")),
		el("button", attrs("type", "button", "class", "button primary", "data-review-speed", "1", "aria-pressed", "true"), txt("1x")),
		el("button", attrs("type", "button", "class", "button secondary", "data-review-speed", "1.5", "aria-pressed", "false"), txt("1.5x")),
	)

	scrubber := el("label",
		el("span", attrs("class", "fine", "data-review-timecode", "true"), txt(formatReviewTimecode(0)+" / "+formatReviewTimecode(totalDuration))),
		el("input", attrs(
			"type", "range",
			"data-review-scrub", "true",
			"min", "0",
			"max", fmt.Sprintf("%.3f", totalDuration),
			"step", "0.01",
			"value", "0",
			"aria-label", "Sequence timeline scrubber",
		)),
	)

	content := []any{
		attrs("data-review", "true"),
		el("h2", txt(title)),
		el("p", txt(description)),
		el("div", attrs("class", "button-row"),
			el("button", attrs("type", "button", "data-review-prev", "true"), txt("← Previous")),
			el("button", attrs("type", "button", "data-review-play", "true"), txt("Play / pause")),
			el("button", attrs("type", "button", "data-review-next", "true"), txt("Next →")),
		),
		speedControls,
		scrubber,
	}

	if len(items) > 0 {
		markerChildren := make([]any, 0, len(items)+1)
		markerChildren = append(markerChildren, attrs("class", "button-row", "role", "group", "aria-label", "Jump to shot", "data-review-markers", "true"))
		for i, item := range items {
			label := fmt.Sprintf("%02d · %s", i+1, truncateLabel(item.title, 22))
			if item.kind == "blocking_poster" {
				label += " · Blocking study"
			} else if item.kind == "gap" {
				label += " · Gap"
			}
			class := "button secondary"
			ariaCurrent := "false"
			if i == 0 {
				class = "button primary"
				ariaCurrent = "step"
			}
			markerChildren = append(markerChildren, el("button", attrs(
				"type", "button",
				"class", class,
				"data-review-jump", fmt.Sprint(i),
				"data-shot-start", fmt.Sprintf("%.3f", item.start),
				"data-shot-kind", item.kind,
				"aria-current", ariaCurrent,
				"title", fmt.Sprintf("%s (%.1fs)", item.title, item.duration),
			), txt(label)))
		}
		content = append(content, el("div", markerChildren...))
	}

	content = append(content, el("p", attrs("role", "status", "data-review-status", "true"), txt("Ready to review")))
	if audioFirst(w.project) {
		content = append(content, el("audio", attrs("data-review-audio", "true", "data-scene-master", "true", "preload", "metadata")))
	} else if track := object(w.project, "soundtrack"); track != nil && boolean(w.project, "music_video") {
		content = append(content, el("audio", attrs("data-review-audio", "true", "preload", "metadata", "src", mediaURL(shotText(w.project, "id"), shotText(track, "path")))))
	}
	content = append(content, fragment(rows...))
	return cls("section", "paper sequence-review", content...)
}

func (w workspacePage) sectionPreview(section ProjectDocument) gosx.Node {
	items := []reviewRow{}
	start, end := number(section, "start_seconds"), number(section, "end_seconds")
	clock := start
	for _, entry := range list(section, "clips") {
		if clock >= end {
			break
		}
		duration := min(end-clock, number(entry, "out_seconds")-number(entry, "in_seconds"))
		if duration <= 0 {
			continue
		}
		kind, available := "gap", 0.0
		label := "Unavailable source"
		preview := cls("div", "review-gap", txt("This assembly source is unavailable."))
		if shot, err := findShot(w.project, shotText(entry, "source_shot")); err == nil {
			label = shotText(shot, "title")
			if asset, err := findAsset(shot, shotText(entry, "source_asset")); err == nil && shotText(asset, "binned_at") == "" {
				preview = w.reviewPreview(asset)
				kind = "clip"
				available = max(0, min(number(entry, "out_seconds"), number(asset, "duration_seconds"))-number(entry, "in_seconds"))
			}
		}
		idx := len(items)
		node := cls("article", "review-shot", attrs(
			"data-review-shot", "true",
			"data-shot-index", fmt.Sprint(idx),
			"data-shot-title", label,
			"data-duration", fmt.Sprint(duration),
			"data-song-start", fmt.Sprint(clock),
			"data-start", fmt.Sprint(number(entry, "in_seconds")),
			"data-available", fmt.Sprint(available),
			"data-kind", kind,
		), preview)
		items = append(items, reviewRow{
			title:    label,
			kind:     kind,
			duration: duration,
			start:    clock - start,
			node:     node,
		})
		clock += duration
	}
	if clock < end {
		gapDuration := end - clock
		idx := len(items)
		node := cls("article", "review-shot", attrs(
			"data-review-shot", "true",
			"data-shot-index", fmt.Sprint(idx),
			"data-shot-title", "Uncovered gap",
			"data-duration", fmt.Sprint(gapDuration),
			"data-song-start", fmt.Sprint(clock),
			"data-kind", "gap",
		), cls("div", "review-gap", txt(fmt.Sprintf("The assembly leaves %.2f seconds uncovered.", gapDuration))))
		items = append(items, reviewRow{
			title:    "Uncovered gap",
			kind:     "gap",
			duration: gapDuration,
			start:    clock - start,
			node:     node,
		})
	}
	return el("details", el("summary", txt("Preview the rough assembly with the song")), w.sequenceReview(shotText(section, "label"), "Preview stops at the section end or missing footage. Sources play at their original speed. Exports retain the full chosen ranges.", items))
}
