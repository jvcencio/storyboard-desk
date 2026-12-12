package main

import (
	"fmt"

	"m31labs.dev/gosx"
)

// Inspect only the saved performances for the chosen scene. Use scene-relative
// time for auditions even when another scene interrupts the storyboard.
func (w workspacePage) inspectPerformances() gosx.Node {
	pid, scene := shotText(w.project, "id"), shotText(w.shot, "scene")
	timing := timingForScene(w.project, w.shot)
	lock := object(object(w.project, "scene_audio_locks"), scene)
	takes := list(w.project, "scene_audio_takes")
	counts := map[string]int{}
	for _, a := range takes {
		counts[shotText(a, "scene")]++
	}
	seen := map[string]bool{}
	opts := []any{attrs("name", "shot")}
	var rows []any
	clock := 0.
	for i, s := range w.shots {
		sid, key := shotText(s, "id"), shotText(s, "scene")
		if !seen[key] {
			seen[key] = true
			name := key
			if name == "" {
				name = "Unassigned scene"
			}
			a := attrs("value", sid)
			if key == scene {
				a = append(a, gosx.Attr("selected", "selected"))
			}
			opts = append(opts, el("option", a, txt(name+" · "+countLabel(counts[key], "take"))))
		}
		if key != scene {
			continue
		}
		start := clock
		clock += number(s, "duration")
		title := fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title"))
		forShot := []any{link(title, pageURL(pid, "board", sid, scene)+"#shot-editor", "ready-link")}
		for _, field := range []string{"dialogue", "narration", "sound"} {
			if text := shotText(s, field); text != "" {
				forShot = append(forShot, cls("div", "plan-text", txt(text)))
			}
		}
		row := []any{el("span", txt(timingNumber(start)+"–"+sectionSeconds(clock))), el("div", forShot...)}
		if counts[scene] > 0 {
			row = append(row, el("button", attrs("type", "button", "class", "button secondary", "data-scene-start", timingNumber(start), "aria-label", "Set cue for "+title), txt("Set cue")))
		}
		rows = append(rows, cls("li", "scene-inspect-shot", row...))
	}
	status := "No performance locked"
	locked := ""
	switch {
	case lock == nil:
	case shotText(lock, "basis") != timing.basis:
		status = "Script or timing has changed since the lock"
	case sceneTake(w.project, scene, shotText(lock, "take")) == nil:
		status = "Locked take unavailable"
	default:
		locked = shotText(lock, "take")
		status = "Locked for these cuts"
	}
	mode := "Audio-first production"
	if boolean(w.project, "music_video") {
		mode = "Song sets the timing"
	} else if !audioFirst(w.project) {
		mode = "Audio-first production is off"
	}
	choose := el("form", attrs("method", "get", "action", "/#scene-performances", "class", "inspect-scene-picker"), hidden("view", "scene-audio"), hidden("project", pid), el("label", txt("Scene"), el("select", opts...)), button("Open scene"))
	top := cls("div", "paper", el("h2", txt("Scene audio")), choose, cls("p", "fine", txt(mode+" · "+sectionSeconds(timing.duration)+" in this scene · "+status)),
		el("ol", attrs("class", "scene-inspect-cuts", "aria-label", "Cuts in scene seconds"), fragment(rows...)))
	items := []any{attrs("data-scene-performances", "", "id", "scene-performances"), top}
	if counts[scene] == 0 {
		return el("section", append(items, el("p", txt("No saved takes in this scene.")))...)
	}
	items = append(items, cls("div", "inspect-cue", el("label", txt("Scene second"), el("input", attrs("type", "number", "min", "0", "step", "0.001", "value", timingNumber(timing.start), "data-audition-cue", "", "autocomplete", "off"))), el("p", attrs("data-audition-status", "", "role", "status"), txt("Choose Play from cue on any take."))))
	var cards []any
	for _, a := range takes {
		if shotText(a, "scene") != scene {
			continue
		}
		nodes := w.performancePlayer(a)
		if locked != "" && locked == shotText(a, "id") {
			nodes = append(nodes, cls("p", "status", txt("Locked performance")))
		}
		if gap := roundSeconds(timing.duration - number(a, "duration_seconds")); gap > 0 {
			nodes = append(nodes, cls("p", "needs-work", txt(sectionSeconds(gap)+" short of the last cut")))
		}
		if note := shotText(a, "notes"); note != "" {
			nodes = append(nodes, cls("p", "plan-text", txt(note)))
		}
		cards = append(cards, cls("article", "paper take-card", nodes...))
	}
	return el("section", append(items, cls("div", "media-grid", cards...))...)
}
