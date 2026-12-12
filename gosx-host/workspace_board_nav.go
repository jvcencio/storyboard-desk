package main

import (
	"fmt"

	"m31labs.dev/gosx"
)

// Keep links in the visible scene but use the same full-sequence numbers
// and target times as Review and the shot list, even for revisited scenes.
func (w workspacePage) briefNavigation() gosx.Node {
	if w.shared || w.shot == nil {
		return gosx.Fragment()
	}
	sid := shotText(w.shot, "id")
	previous, current, next := -1, -1, -1
	elapsed := 0.0
	for i, s := range w.shots {
		if shotText(s, "id") == sid {
			current = i
			continue
		}
		if current < 0 {
			elapsed += number(s, "duration")
		}
		if w.scene != "" && shotText(s, "scene") != w.scene {
			continue
		}
		if current < 0 {
			previous = i
		} else {
			next = i
			break
		}
	}
	if current < 0 {
		return gosx.Fragment()
	}
	parts := []any{attrs("aria-label", "Shot navigation"), el("strong", txt(fmt.Sprintf("Shot %03d · %s into sequence", (current+1)*10, sectionSeconds(elapsed))))}
	if w.scene != "" && shotText(w.shot, "scene") != w.scene {
		parts = append(parts, el("span", txt("This shot is outside the scene filter.")), link("Show in whole episode", pageURL(shotText(w.project, "id"), "board", sid, "")+"#active-shot", "ready-link"))
	} else {
		adjacent := func(i int, label string) gosx.Node {
			return el("a", attrs("class", "ready-link", "title", shotText(w.shots[i], "title"), "href", w.href("board", shotText(w.shots[i], "id"))+"#shot-editor"), txt(fmt.Sprintf("%s %03d", label, (i+1)*10)))
		}
		if previous >= 0 {
			parts = append(parts, adjacent(previous, "Previous"))
		}
		if next >= 0 {
			parts = append(parts, adjacent(next, "Next"))
		}
		parts = append(parts, link("Show card", "#active-shot", "ready-link"),
			el("span", attrs("data-outside-search", "", "hidden", ""), txt("This brief is outside your search. Show card clears the search.")))
	}
	if w.labMode() && len(w.shots) > 1 {
		parts = append(parts, link("Move shot…", w.href("order", sid)+"#move-shot", "ready-link"))
		if current+1 < len(w.shots) {
			parts = append(parts, link("Adjust next cut…", w.href("cut", sid)+"#adjust-cut", "ready-link"))
		}
	}
	parts = append(parts, link("Takes", w.href("library", sid)+"#takes", "ready-link"), link("Review from here", w.href("review", sid)+"&start=here#sequence", "ready-link"))
	return cls("nav", "brief-nav", parts...)
}

func (w workspacePage) boardTools(form gosx.Node, count int) gosx.Node {
	if w.shared {
		return form
	}
	if count == 0 {
		return cls("div", "board-tools", form, el("p", txt("No shots in this scene. "), link("Show whole episode", pageURL(shotText(w.project, "id"), "board", "", ""), "ready-link")))
	}
	find := cls("div", "board-find", attrs("hidden", "", "data-find-tools", ""),
		el("label", txt("Find a shot"), el("input", attrs("type", "search", "placeholder", "#020, title, scene or purpose", "data-find-shot", "", "autocomplete", "off", "maxlength", "160"))),
		el("button", attrs("data-board-list", "", "aria-pressed", "false", "type", "button"), txt("Compact list")),
		el("span", attrs("data-find-count", "", "role", "status"), txt(countLabel(count, "shot"))))
	return cls("div", "board-tools", form, find)
}
