package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"m31labs.dev/gosx"
)

// Project an asset's references without materializing every prompt snapshot,
// provider receipt and review in the project.
type takeReference struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Take    float64 `json:"take"`
	Binned  string  `json:"binned_at"`
	Starter string  `json:"keyframe_id"`
	Source  *struct {
		Shot  string `json:"shot_id"`
		Asset string `json:"asset_id"`
	} `json:"source_ref"`
}
type takeUse struct {
	label, href string
	section     bool
}

func (w workspacePage) takeLink(sid, aid string) string {
	q := readLibraryQuery(nil)
	q.focus = sid + ":" + aid
	q.pin = w.library.pin
	return q.href(shotText(w.project, "id"), sid, "", w.promptProvider)
}

func (w workspacePage) linkedUses(visible []libraryTake) map[string][]takeUse {
	uses := map[string][]takeUse{}
	var clips, starters bool
	for _, t := range visible {
		switch shotText(t.asset, "kind") {
		case "clip":
			clips = true
		case "keyframe":
			starters = true
		default:
			continue
		}
		uses[t.key()] = nil
	}
	if len(uses) == 0 {
		return uses
	}
	for i, shot := range w.shots {
		raw := shot["assets"]
		if !(clips && bytes.Contains(raw, []byte(`"source_ref"`)) || starters && bytes.Contains(raw, []byte(`"keyframe_id"`))) {
			continue
		}
		var refs []takeReference
		// The normal document reader permits older optional field types.
		// Keep the other links even when one asset has an unknown shape.
		_ = json.Unmarshal(raw, &refs)
		sid := shotText(shot, "id")
		for _, a := range refs {
			if a.Kind != "clip" || a.ID == "" {
				continue
			}
			var key, role string
			switch {
			case a.Source != nil:
				key = a.Source.Shot + ":" + a.Source.Asset
				role = "Placed in"
			case a.Starter != "":
				key = sid + ":" + a.Starter
				role = "Starter listed on"
			default:
				continue
			}
			if _, ok := uses[key]; !ok {
				continue
			}
			label := fmt.Sprintf("%s %03d · %s · clip %g", role, (i+1)*10, shotText(shot, "title"), a.Take)
			if a.Binned != "" {
				label += " · binned"
			} else if shotText(shot, "selected_clip") == a.ID {
				label += " · selected"
			}
			uses[key] = append(uses[key], takeUse{label, w.takeLink(sid, a.ID), false})
		}
	}
	if !clips {
		return uses
	}
	for _, section := range list(w.project, "music_sections") {
		for _, kind := range []string{"coverage", "clips"} {
			for _, row := range list(section, kind) {
				key := shotText(row, "source_shot") + ":" + shotText(row, "source_asset")
				if _, ok := uses[key]; !ok {
					continue
				}
				role := "Rough assembly"
				if kind == "coverage" {
					role = "Coverage"
					if hasFalse(row, "include_in_handoff") {
						role += " (excluded)"
					}
				}
				label := fmt.Sprintf("%s · %s · %.2f–%.2f s", role, shotText(section, "label"), number(row, "in_seconds"), number(row, "out_seconds"))
				href := ""
				if !w.inspection() {
					href = w.href("sections", "") + "#section-" + url.PathEscape(shotText(section, "id"))
				}
				uses[key] = append(uses[key], takeUse{label, href, true})
			}
		}
	}
	return uses
}

func takeUsage(uses []takeUse) gosx.Node {
	rows := []any{el("summary", txt("Where this take is used ("+fmt.Sprint(len(uses))+")"))}
	for _, u := range uses {
		text := el("span", txt(u.label))
		if u.href != "" {
			text = link(u.label, u.href, "ready-link")
		}
		rows = append(rows, el("p", text))
	}
	return cls("details", "take-usage", rows...)
}

func (w workspacePage) binImpact(a ProjectDocument, uses []takeUse) string {
	var notes []string
	kind := shotText(a, "kind")
	if shotText(w.shot, "selected_"+kind) == shotText(a, "id") {
		notes = append(notes, "This removes the shot’s current "+kind+" selection.")
		if (kind == "sketch" || kind == "keyframe") && imageApproved(w.project, w.shot) {
			notes = append(notes, "The starter will need approval again.")
		}
	}
	for _, u := range uses {
		if u.section {
			notes = append(notes, "Song sections still reference this take. Review those ranges before exporting.")
			break
		}
	}
	if len(notes) > 0 {
		notes = append(notes, "Restoring the file to the library does not reselect it.")
	}
	return strings.Join(notes, " ")
}
