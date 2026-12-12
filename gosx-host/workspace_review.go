package main

import (
	"fmt"
	"m31labs.dev/gosx"
)

func (w workspacePage) review() gosx.Node {
	rows := []any{}
	elapsed := 0.0
	playback := playbackForShots(w.project, w.shots)
	action := "Choose a take ↗"
	if w.inspection() {
		action = "View takes ↗"
	}
	for _, s := range w.shots {
		a := selectedAsset(s, "clip", "keyframe", "sketch")
		kind := "gap"
		available := number(s, "duration")
		var preview gosx.Node
		if a == nil {
			preview = cls("div", "review-gap", el("h2", txt("No selected take")), el("p", txt("Choose media for this shot before continuing the sequence.")))
		} else {
			kind = shotText(a, "kind")
			if kind == "clip" {
				available = max(0, rangeEnd(a)-number(a, "in_seconds"))
			}
			preview = w.reviewPreview(a)
		}
		start, sceneSrc := elapsed, ""
		if audioFirst(w.project) {
			timing := playback[shotText(s, "id")]
			master := timing.take
			if master != nil {
				start = timing.start
				sceneSrc = mediaURL(shotText(w.project, "id"), shotText(master, "path"))
				if a == nil {
					kind = "audio"
					preview = cls("div", "review-gap", el("p", txt(shotText(s, "dialogue"))), el("p", txt("Picture pending")))
				}
			}
		}
		rows = append(rows, cls("article", "review-shot", attrs("data-review-shot", "true", "data-scene-src", sceneSrc, "data-duration", fmt.Sprint(number(s, "duration")), "data-song-start", fmt.Sprint(start), "data-start", fmt.Sprint(number(a, "in_seconds")), "data-available", fmt.Sprint(available), "data-kind", kind), el("h2", txt(shotText(s, "title"))), preview, el("p", txt(shotText(s, "purpose"))), link(action, w.href("library", shotText(s, "id")), "button secondary")))
		elapsed += number(s, "duration")
	}
	description := "Playback follows storyboard order and target durations, stops at missing footage, and never stretches a source take. Clips are muted; the original song supplies music."
	if audioFirst(w.project) {
		description = "Hear the locked scene performance across storyboard cuts. Shots awaiting picture show the script. Playback pauses at a scene awaiting audio approval."
	}
	return w.sequenceReview("Review the selected sequence", description, rows)
}
func (w workspacePage) reviewPreview(a ProjectDocument) gosx.Node {
	if shotText(a, "kind") == "clip" {
		preload := "metadata"
		if number(a, "duration_seconds") > 0 {
			preload = "none"
		}
		options := attrs("src", mediaURL(shotText(w.project, "id"), shotText(a, "path")), "muted", "muted", "playsinline", "playsinline", "preload", preload)
		if poster := shotText(a, "poster_path"); poster != "" {
			options = append(options, gosx.Attr("poster", mediaURL(shotText(w.project, "id"), poster)))
		}
		return el("video", options)
	}
	return w.assetPreview(a)
}
func (w workspacePage) sequenceReview(title, description string, rows []any) gosx.Node {
	content := []any{attrs("data-review", "true"), el("h2", txt(title)), el("p", txt(description)), el("div", attrs("class", "button-row"), el("button", attrs("type", "button", "data-review-prev", "true"), txt("← Previous")), el("button", attrs("type", "button", "data-review-play", "true"), txt("Play / pause")), el("button", attrs("type", "button", "data-review-next", "true"), txt("Next →"))), el("p", attrs("role", "status", "data-review-status", "true"), txt("Ready to review"))}
	if audioFirst(w.project) {
		content = append(content, el("audio", attrs("data-review-audio", "true", "data-scene-master", "true", "preload", "metadata")))
	} else if track := object(w.project, "soundtrack"); track != nil && boolean(w.project, "music_video") {
		content = append(content, el("audio", attrs("data-review-audio", "true", "preload", "metadata", "src", mediaURL(shotText(w.project, "id"), shotText(track, "path")))))
	}
	content = append(content, fragment(rows...))
	return cls("section", "paper sequence-review", content...)
}

func (w workspacePage) sectionPreview(section ProjectDocument, idx sectionIndex) gosx.Node {
	rows := []any{}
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
		preview := cls("div", "review-gap", txt("This assembly source is unavailable."))
		if asset, reason := rangeSource(entry, idx.assets); reason == "" {
			preview = w.reviewPreview(asset)
			kind = "clip"
			available = number(entry, "out_seconds") - number(entry, "in_seconds")
		}
		rows = append(rows, cls("article", "review-shot", attrs("data-review-shot", "true", "data-duration", fmt.Sprint(duration), "data-song-start", fmt.Sprint(clock), "data-start", fmt.Sprint(number(entry, "in_seconds")), "data-available", fmt.Sprint(available), "data-kind", kind), preview))
		clock += duration
	}
	if clock < end {
		rows = append(rows, cls("article", "review-shot", attrs("data-review-shot", "true", "data-duration", fmt.Sprint(end-clock), "data-song-start", fmt.Sprint(clock), "data-kind", "gap"), cls("div", "review-gap", txt(fmt.Sprintf("The assembly leaves %.2f seconds uncovered.", end-clock)))))
	}
	return el("details", el("summary", txt("Preview the rough assembly with the song")), w.sequenceReview(shotText(section, "label"), "Preview stops at the section end or missing footage. Sources play at their original speed. Exports retain the full chosen ranges.", rows))
}
