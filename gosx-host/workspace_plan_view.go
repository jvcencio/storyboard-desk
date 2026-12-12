package main

import (
	"fmt"
	"strings"

	"m31labs.dev/gosx"
)

func differenceList(changes []fieldDifference) gosx.Node {
	var rows []any
	value := func(label, value string) gosx.Node { return el("div", el("small", txt(label)), txt(value)) }
	for _, d := range changes {
		rows = append(rows, cls("div", "field-comparison", el("strong", txt(d.Label)), value("Saved", d.Before), value("Proposed", d.After)))
	}
	return cls("div", "draft-values", rows...)
}

func (w workspacePage) reviewLabPlan(c changeImpact) gosx.Node {
	r := c.Plan
	fields := w.controls("/plan")
	fields = append(fields, attrs("id", "plan-review"), hidden("source", r.Source), hidden("selection", r.Selection),
		cls("p", "eyebrow", txt(fmt.Sprintf("Plan preview · revision %d · unsaved", c.Revision))),
		el("h2", txt("Choose plan changes")))
	if len(r.Ignored) > 0 {
		fields = append(fields, cls("p", "needs-work", txt("These fields stay as saved. "+strings.Join(r.Ignored, " / "))))
	}
	if len(r.Groups) == 0 {
		fields = append(fields, el("p", txt("No changes to import. Plans update existing shots by ID and leave their order, takes and project mode alone.")))
	} else {
		previewed := countLabel(r.Projects, "project field") + " and " + countLabel(r.Shots, "shot")
		info := []any{el("strong", txt("In this preview · "+previewed))}
		if r.ShiftedStarts > 0 {
			text := "Different start times · " + countLabel(r.ShiftedStarts, "shot")
			if c.Delta == 0 {
				text += " · total runtime stays the same"
			}
			info = append(info, el("p", txt(text)))
		}
		info = append(info, c.details())
		if r.Recovered {
			info = []any{el("strong", txt("Newer save · no changes selected")), el("p", txt("Compare each proposal with the latest board. Select only the changes you want to keep, then preview the selection."))}
		}
		fields = append(fields, cls("div", "impact", info...),
			el("p", txt("Choose project fields and whole shots. Expand a row to compare values. Long text shows an excerpt around the first change.")),
			cls("div", "move-confirm",
				el("button", attrs("type", "button", "class", "button secondary", "data-choose-plan", "all", "hidden", ""), txt("Select all")),
				el("button", attrs("type", "button", "class", "button secondary", "data-choose-plan", "none", "hidden", ""), txt("Clear selection")),
				cls("span", "fine", attrs("role", "status", "data-plan-status", ""), txt("Preview again after changing the selection."))))
		rows := []any{attrs("tabindex", "0", "aria-label", "Proposed project and shot changes")}
		for _, g := range r.Groups {
			a := attrs("type", "checkbox", "name", g.Key, "value", "yes", "aria-label", "Include "+g.Name, "autocomplete", "off")
			if g.Included {
				a = append(a, attrs("checked", "checked")...)
			}
			var labels []string
			for _, d := range g.Changes {
				labels = append(labels, d.Label)
			}
			info := strings.Join(labels, " · ")
			if len(g.Changes) == 1 && g.Name == g.Changes[0].Label {
				info = "Project"
			}
			row := []any{el("summary", el("strong", txt(g.Name)), cls("span", "fine", txt(info))), differenceList(g.Changes)}
			if len(r.Groups) == 1 {
				row = append(row, attrs("open", ""))
			}
			rows = append(rows, cls("div", "plan-option", el("input", a), el("details", row...)))
		}
		fields = append(fields, cls("div", "plan-options", rows...),
			el("button", attrs("type", "submit", "class", "button secondary", "name", "scope", "value", "checked", "formaction", "/preview/plan"), txt("Preview selection")))
		if r.Fields > 0 {
			fields = append(fields, button("Apply checked changes"))
		}
	}
	fields = append(fields, cls("details", "plan-source", el("summary", txt("Edit original plan JSON")),
		el("p", txt("Rebuild the preview after editing the JSON. A full preview selects every change.")), jsonFileField("plan"),
		w.field("/plan", "Revised plan JSON", "plan", "", "textarea"),
		el("button", attrs("type", "submit", "class", "button secondary", "formaction", "/preview/plan"), txt("Preview full plan"))))
	return cls("section", "paper plan-preview", el("form", fields...))
}
