package main

import (
	"fmt"

	"m31labs.dev/gosx"
)

// Only the visible row connects to the shared media elements. The rest use
// data attributes so the browser cannot preload hidden clips and posters.
type compactReviewRow struct {
	label, kind, sceneSource       string
	duration, start, in, available float64
	media                          ProjectDocument
	body                           []any
}

func (w workspacePage) compactReview() gosx.Node {
	rows := make([]compactReviewRow, 0, len(w.shots))
	current := 0
	elapsed := 0.0
	playback := playbackForShots(w.project, w.shots)
	action := "Choose a take ↗"
	if w.inspection() {
		action = "View takes ↗"
	}
	for i, s := range w.shots {
		sid := shotText(s, "id")
		if w.reviewFrom != "" && sid == w.reviewFrom {
			current = i
		}
		a := selectedAsset(s, "clip", "keyframe", "sketch")
		row := compactReviewRow{media: a, kind: shotText(a, "kind"), duration: number(s, "duration"), start: elapsed, in: number(a, "in_seconds"), available: number(s, "duration")}
		row.label = fmt.Sprintf("%03d · %s · %s", (i+1)*10, shotText(s, "title"), sectionSeconds(elapsed))
		if row.kind == "clip" {
			row.available = max(0, rangeEnd(a)-row.in)
		}
		if timing := playback[sid]; audioFirst(w.project) && timing.take != nil {
			row.start = timing.start
			row.sceneSource = mediaURL(shotText(w.project, "id"), shotText(timing.take, "path"))
		}
		parts := []any{}
		if a == nil {
			row.kind = "gap"
			empty := cls("div", "review-gap", el("h2", txt("No selected take")), el("p", txt("This shot has no picture yet.")))
			if row.sceneSource != "" {
				row.kind = "audio"
				empty = cls("div", "review-gap", el("p", txt(shotText(s, "dialogue"))), el("p", txt("Picture pending")))
			}
			parts = append(parts, empty)
		}
		if purpose := shotText(s, "purpose"); purpose != "" {
			parts = append(parts, el("p", txt(purpose)))
		}
		parts = append(parts, link(action, w.href("library", sid)+"#takes", "button secondary"))
		row.body = parts
		rows = append(rows, row)
		elapsed += row.duration
	}
	description := "Playback follows target durations and stops at gaps. Clips play muted at their original speed."
	if audioFirst(w.project) {
		description = "Hear the locked scene performance across storyboard cuts. Shots awaiting picture show the script. Playback pauses at a scene awaiting audio approval."
	}
	return w.compactSequenceReview("Review the selected sequence", description, rows, current, "shot")
}

func (w workspacePage) compactSequenceReview(title, description string, rows []compactReviewRow, current int, unit string) gosx.Node {
	content := []any{attrs("data-review", "true", "id", "sequence", "data-unit", unit), el("h2", txt(title)), el("p", txt(description))}
	if len(rows) == 0 {
		return cls("section", "paper sequence-review", append(content, el("p", txt("Add a shot to review the sequence.")))...)
	}
	choices := []any{attrs("data-review-select", "true")}
	items := []any{}
	id := shotText(w.project, "id")
	for i, r := range rows {
		option := attrs("value", fmt.Sprint(i))
		if i == current {
			option = append(option, gosx.Attr("selected", "selected"))
		}
		choices = append(choices, el("option", option, txt(r.label)))
		a := attrs("data-review-shot", "true", "hidden", "hidden", "data-scene-src", r.sceneSource, "data-duration", fmt.Sprint(r.duration), "data-song-start", fmt.Sprint(r.start), "data-start", fmt.Sprint(r.in), "data-available", fmt.Sprint(r.available), "data-kind", r.kind)
		if path := shotText(r.media, "path"); path != "" {
			a = append(a, gosx.Attr("data-review-src", mediaURL(id, path)))
		}
		if path := shotText(r.media, "poster_path"); path != "" {
			a = append(a, gosx.Attr("data-review-poster", mediaURL(id, path)))
		}
		body := append([]any{a}, r.body...)
		items = append(items, cls("article", "review-shot", body...))
	}
	control := func(key, label string) gosx.Node {
		return el("button", attrs("type", "button", "data-review-"+key, "true"), txt(label))
	}
	content = append(content, cls("div", "review-controls",
		el("label", txt("Jump to "+unit), el("select", choices...)),
		cls("div", "button-row", control("prev", "← Previous"), control("play", "Play"), control("next", "Next →"))),
		el("p", attrs("role", "status", "data-review-status", "true"), txt("Ready to review")),
		cls("div", "review-timeline",
			el("input", attrs("type", "range", "min", "0", "max", "0", "step", "0.001", "value", "0", "disabled", "disabled", "data-review-slider", "true", "aria-label", "Position within this "+unit)),
			el("span", attrs("data-review-clock", "true"), txt("0.00 s"))))
	if audioFirst(w.project) {
		content = append(content, el("audio", attrs("data-review-audio", "true", "data-scene-master", "true", "preload", "metadata")))
	} else if track := object(w.project, "soundtrack"); track != nil && boolean(w.project, "music_video") {
		content = append(content, el("audio", attrs("data-review-audio", "true", "preload", "none", "data-review-src", mediaURL(id, shotText(track, "path")))))
	}
	content = append(content, el("video", attrs("data-review-video", "true", "hidden", "hidden", "muted", "muted", "playsinline", "playsinline", "preload", "metadata")), el("img", attrs("data-review-image", "true", "hidden", "hidden", "alt", "Selected take")), fragment(items...))
	return cls("section", "paper sequence-review", content...)
}

func (w workspacePage) compactSectionPreview(section ProjectDocument, idx sectionIndex) gosx.Node {
	var rows []compactReviewRow
	clock, end := number(section, "start_seconds"), number(section, "end_seconds")
	for _, entry := range list(section, "clips") {
		if clock >= end {
			break
		}
		span := number(entry, "out_seconds") - number(entry, "in_seconds")
		duration := min(end-clock, span)
		if duration <= 0 {
			continue
		}
		asset, reason := rangeSource(entry, idx.assets)
		label := shotText(idx.shots[shotText(entry, "source_shot")], "title")
		row := compactReviewRow{kind: "clip", duration: duration, start: clock, in: number(entry, "in_seconds"), available: span, media: asset}
		if reason != "" {
			row.kind = "gap"
			label = reason
			row.body = []any{cls("div", "review-gap", txt(reason+" · "+sectionSeconds(duration)+" missing"))}
		}
		row.label = fmt.Sprintf("%02d · %s · %s", len(rows)+1, label, sectionSeconds(clock))
		rows = append(rows, row)
		clock += duration
	}
	if clock < end {
		rows = append(rows, compactReviewRow{label: fmt.Sprintf("%02d · Gap · %s", len(rows)+1, sectionSeconds(clock)), kind: "gap", duration: end - clock, start: clock, body: []any{cls("div", "review-gap", txt("The assembly leaves "+sectionSeconds(end-clock)+" uncovered."))}})
	}
	return el("details", el("summary", txt("Preview the rough assembly with the song")), w.compactSequenceReview(shotText(section, "label"), "Preview stops at the section end or missing footage. Sources play at their original speed. Exports retain the full chosen ranges.", rows, 0, "range"))
}
