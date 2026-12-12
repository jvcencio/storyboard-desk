package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

func (w workspacePage) hasTrial() bool {
	return w.labMode() && w.store.labBaseline.document != nil && shotText(w.store.labBaseline.document, "id") == shotText(w.project, "id")
}

func (h *workspaceHandler) trialReport(rw http.ResponseWriter, r *http.Request) {
	s := h.store
	q := r.URL.Query()
	id := q.Get("project")
	if !s.lab || id == "" || id != shotText(s.labBaseline.document, "id") {
		http.NotFound(rw, r)
		return
	}
	current, err := s.snapshot(id)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	rev := strconv.Itoa(documentRevision(current.document))
	if q.Get("revision") != rev {
		http.Error(rw, ErrRevision.Error(), http.StatusConflict)
		return
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.Header().Set("Content-Disposition", `attachment; filename="storyboard-trial-r`+rev+`.txt"`)
	fmt.Fprintln(rw, "Storyboard Lab · saved changes since the trial opened")
	reportBoardChanges(rw, s.labBaseline, current)
	fmt.Fprintln(rw, "\nThis report compares the saved board records in the trial. The original project remains separate.")
}

// This view never holds or opens the workspace from which the trial started.
func (w workspacePage) trialView() gosx.Node {
	origin := w.store.labBaseline
	c := compareStoredBoards(origin, projectSnapshot{document: w.project, shots: w.shots})
	old, new := c.before, c.after
	start, current := documentRevision(origin.document), documentRevision(w.project)
	query := url.Values{"project": {shotText(w.project, "id")}, "revision": {strconv.Itoa(current)}}
	count := func(label string, before, after any) gosx.Node {
		return el("div", el("dt", txt(label)), el("dd", txt(fmt.Sprint(before)), el("span", txt(" → ")), el("strong", txt(fmt.Sprint(after)))))
	}
	parts := []any{attrs("class", "paper trial-panel", "id", "trial"),
		cls("p", "eyebrow", txt(fmt.Sprintf("Starting copy · revision %d     /     Saved trial · revision %d", start, current))),
		cls("div", "readiness-head", el("h2", txt("Trial changes")), cls("div", "button-row", link("Review sequence", w.href("review", "")+"#sequence", "button secondary"), link("Download report", "/download/trial?"+query.Encode(), "button secondary"))),
		el("p", txt("Only edits saved in this temporary workspace appear here. The original project stays separate.")),
		cls("dl", "trial-totals", count("Shots", len(old.rows), len(new.rows)), count("Running time", sectionSeconds(old.runtime), sectionSeconds(new.runtime)), count("Approved starters", old.approved, new.approved), count("Shots with enough footage", old.ready, new.ready))}
	if before, after := shotText(origin.document, "title"), shotText(w.project, "title"); before != after {
		c.project = append([]boardChange{{label: "Title", details: []string{before + " → " + after}}}, c.project...)
	}
	if len(c.project)+len(c.shots)+len(c.sections) == 0 {
		parts = append(parts, el("p", txt("No editorial changes since this copy opened.")))
	}
	for _, g := range []struct {
		name    string
		changes []boardChange
	}{
		{"Project and sound", c.project}, {"Shots", c.shots}, {"Song sections", c.sections},
	} {
		if len(g.changes) == 0 {
			continue
		}
		parts = append(parts, el("h3", txt(fmt.Sprintf("%s · %d", g.name, len(g.changes)))))
		for _, change := range g.changes {
			title := el("strong", txt(change.label))
			end := []any{}
			if change.shot != "" {
				title = link(change.label, w.href("board", change.shot)+"#shot-editor", "ready-link")
				end = append(end, link("Takes", w.href("library", change.shot)+"#takes", "ready-link"))
			} else if change.section != "" {
				title = link(change.label, sectionURL(shotText(w.project, "id"), "", "", change.section), "ready-link")
			}
			row := []any{title, el("span", txt(strings.Join(change.details, " · ")))}
			parts = append(parts, cls("div", "trial-line", append(row, end...)...))
		}
	}
	parts = append(parts, cls("p", "fine", txt("This compares saved board records. Use Check source files in Readiness to verify media. The starting copy is available only during this session.")), link("Open Readiness", w.href("readiness", "")+"#readiness", "ready-link"))
	return el("section", parts...)
}
