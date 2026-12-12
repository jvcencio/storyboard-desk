package main

import (
	"fmt"
	"maps"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/mediafile"
	"m31labs.dev/gosx"
)

// A local shortcut never replaces an existing pin or changes a selection.
// The selected take can be on a different page or hidden by the filters.
func (w workspacePage) compareSelection(t libraryTake) gosx.Node {
	f := w.library
	kind := shotText(t.asset, "kind")
	current := shotText(t.shot, "selected_"+kind)
	if !(w.labMode() || w.inspection()) || f.pin != "" || current == "" || current == shotText(t.asset, "id") || shotText(t.asset, "binned_at") != "" {
		return gosx.Fragment()
	}
	f.pin = shotText(t.shot, "id") + ":" + current
	f.pair = t.key()
	href := f.href(shotText(w.project, "id"), f.origin, w.scene, w.promptProvider)
	return link("Compare with selected", strings.TrimSuffix(href, "#takes")+"#compare-takes", "compare-selected ready-link")
}

// Only show quick choices when the two takes serve the same shot and role.
// Each button still uses the normal revision, reservation and undo checks.
func (w workspacePage) pairChoice(a, b libraryTake) gosx.Node {
	sid := shotText(a.shot, "id")
	kind := shotText(a.asset, "kind")
	if !w.labMode() || w.inspection() || sid != shotText(b.shot, "id") || kind != shotText(b.asset, "kind") || !containsField([]string{"clip", "keyframe", "sketch"}, kind) {
		return gosx.Fragment()
	}
	n := 0
	for i, s := range w.shots {
		if shotText(s, "id") == sid {
			n = (i + 1) * 10
			break
		}
	}
	if n == 0 {
		return gosx.Fragment()
	}
	w.shot = a.shot
	selected := selectedAsset(a.shot, kind)
	caption := fmt.Sprintf("%03d · %s", n, shotText(a.shot, "title"))
	if selected != nil {
		caption += fmt.Sprintf(" · %s take %g selected", kind, number(selected, "take"))
	} else {
		caption += " · No " + kind + " selected"
	}
	action := func(letter string, t libraryTake) gosx.Node {
		aid := shotText(t.asset, "id")
		label := fmt.Sprintf("%s · Take %g", letter, number(t.asset, "take"))
		if shotText(t.asset, "binned_at") != "" {
			return cls("div", "pair-choice", el("strong", txt(label)), txt("In bin · Restore before selecting"))
		}
		chosen := shotText(t.shot, "selected_"+kind) == aid
		note := pairTakeNote(w.project, t, chosen)
		fields := append(w.controls("/select"), hidden("asset", aid), hidden("kind", kind))
		if chosen {
			fields = append(fields, el("strong", txt(label+" · Selected")))
		} else {
			fields = append(fields, button("Select "+letter))
		}
		if kind == "keyframe" && !(chosen && imageApproved(w.project, t.shot)) {
			text := "Select & approve " + letter
			if chosen {
				text = "Approve " + letter
			}
			fields = append(fields, el("button", attrs("name", "approve", "value", "true", "class", "secondary"), txt(text)))
		}
		return cls("div", "pair-choice", el("form", fields...), cls("span", "fine", txt(note)))
	}
	return cls("section", "pair-decision", el("h3", txt(caption)), cls("div", "pair-choices", action("A", a), action("B", b)))
}

func pairTakeNote(p ProjectDocument, t libraryTake, chosen bool) string {
	kind := shotText(t.asset, "kind")
	if kind == "clip" {
		note := "Length unknown"
		available := rangeEnd(t.asset) - number(t.asset, "in_seconds")
		if available > 0 {
			delta := available - number(t.shot, "duration")
			note = sectionSeconds(available) + " available"
			if mediafile.VisibleGap(-delta) {
				note += " · " + sectionSeconds(-delta) + " short"
			} else {
				note += " · Covers this shot"
			}
		}
		if review := shotText(object(t.asset, "editorial_review"), "status"); review != "" {
			note += " · " + review
		}
		return note
	}
	// Both the selected sketch and the selected keyframe participate in approval.
	next := maps.Clone(t.shot)
	next["selected_"+kind] = rawValue(shotText(t.asset, "id"))
	if imageApproved(p, next) {
		if chosen {
			return "Starter approved"
		}
		return "Restores starter approval"
	}
	if !chosen && imageApproved(p, t.shot) {
		return "Selecting alone clears starter approval"
	}
	if shotText(next, "selected_keyframe") == "" {
		return "No starter selected"
	}
	return "Starter needs approval"
}
