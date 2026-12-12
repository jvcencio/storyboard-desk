package main

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

func (w workspacePage) gapPlanner() gosx.Node {
	key, marks := w.gapQuery.Get("gap"), w.gapQuery["split"]
	id := shotText(w.project, "id")
	back := link("Return to song coverage", w.href("readiness", "")+"#song-coverage", "ready-link")
	plan, err := planSongGap(w.project, key, marks)
	items := []any{attrs("id", "gap-plan")}
	if err != nil || w.submission.Name == "/plan-sections" && w.submission.Result.Values["review"] != plan.fingerprint {
		message := "The preview changed. Choose the range again."
		if err != nil {
			message = err.Error()
		}
		items = append(items, el("h2", txt("No sections added")), el("p", txt(message)), back)
		return cls("section", "paper gap-plan", items...)
	}
	preview := w.gapQuery.Get("preview") == "1" || len(plan.options) == 0
	heading := "Choose section starts"
	if preview {
		heading = "Preview " + countLabel(len(plan.selected), "new section")
	}
	items = append(items, cls("div", "readiness-head", el("h2", txt(heading)), back),
		cls("p", "fine", txt("Unassigned range · "+timingNumber(plan.interval.start)+"–"+sectionSeconds(plan.interval.end)+" · "+sectionSeconds(plan.interval.end-plan.interval.start))))
	var fields []any
	var cues []ProjectDocument
	playback := func(b plannedBoundary, end float64) {
		cues = append(cues, ProjectDocument{"label": rawValue(b.Label), "seconds": rawValue(b.At), "end_seconds": rawValue(end)})
	}
	if !preview {
		fields = []any{attrs("method", "get", "action", "/#gap-plan"), hidden("project", id), hidden("view", "sections"), hidden("gap", key), hidden("preview", "1"), hidden("scene", w.scene),
			el("strong", txt("Start at "+sectionSeconds(plan.interval.start)+" · "+plan.selected[0].Label)),
			el("p", txt("Choose up to 99 cues to start additional sections. Leave them clear for one continuous section."))}
		options := []any{}
		starts := append([]plannedBoundary{plan.selected[0]}, plan.options...)
		for i, b := range starts {
			end := plan.interval.end
			if i+1 < len(starts) {
				end = starts[i+1].At
			}
			playback(b, end)
			if i == 0 {
				continue
			}
			a := attrs("type", "checkbox", "name", "split", "value", b.key())
			if slices.Contains(marks, b.key()) {
				a = append(a, gosx.Attr("checked", ""))
			}
			options = append(options, el("label", el("input", a), el("time", txt(sectionSeconds(b.At))), el("span", txt(b.Label))))
		}
		fields = append(fields, cls("div", "gap-options", options...), button("Preview sections"))
	} else {
		f := w.form("/plan-sections")
		fields = f.controls()
		fields = append(fields, hidden("gap", key), hidden("marks", strings.Join(marks, ",")), hidden("review", plan.fingerprint),
			el("strong", txt("Name each section")), el("p", txt("These ranges fill the gap. Existing sections, cues and shots keep their timing. Undo the group in Song sections.")))
		var rows []any
		for i, b := range plan.selected {
			end := plan.end(i)
			suffix := strconv.Itoa(i)
			b.Label = f.value("label"+suffix, b.Label)
			playback(b, end)
			rows = append(rows, cls("div", "gap-section", el("strong", txt(timingNumber(b.At)+"–"+sectionSeconds(end)+" · "+sectionSeconds(end-b.At))),
				f.field("Section name", "label"+suffix, b.Label, "text"), f.selectField("Musical tag", "kind"+suffix, "none", musicKinds)))
		}
		fields = append(fields, cls("div", "gap-sections", rows...), button("Add "+countLabel(len(plan.selected), "section")+" to this lab board"))
		if len(plan.options) > 0 {
			fields = append(fields, link("Change boundaries", w.href("sections", "")+"&"+url.Values{"gap": {key}, "split": marks}.Encode()+"#gap-plan", "ready-link"))
		}
	}
	listen := "Listen between cues"
	if preview {
		listen = "Listen to proposed sections"
	}
	player := el("div", el("strong", txt(listen)), cls("div", "fine", txt(shotText(plan.track, "original_name"))),
		el("audio", attrs("controls", "", "preload", "none", "src", mediaURL(id, shotText(plan.track, "path")), "aria-label", "Current recording")),
		w.cueBrowser(cues, false))
	items = append(items, cls("div", "gap-plan-layout", player, el("form", fields...)))
	return cls("section", "paper gap-plan", items...)
}
