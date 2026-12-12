package main

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

func (w workspacePage) hasTrial() bool {
	return w.labMode() && w.store.labBaseline.document != nil && shotText(w.store.labBaseline.document, "id") == shotText(w.project, "id")
}

// Reuse the partial shot preview. Only checked fields enter the draft,
// never media, approvals, order or the rest of the starting document.
func (w workspacePage) trialBrief(current map[string]string) gosx.Node {
	if !w.hasTrial() || w.shared || w.shot == nil || w.submission.Name == "/save" {
		return gosx.Fragment()
	}
	var start ProjectDocument
	for _, s := range w.store.labBaseline.shots {
		if shotText(s, "id") == shotText(w.shot, "id") {
			start = s
			break
		}
	}
	if start == nil {
		return gosx.Fragment()
	}
	show := func(text string) string {
		if text == "" {
			return "(empty)"
		}
		return text
	}
	var fields []any
	for _, key := range append([]string{"duration"}, shotFields...) {
		prior, label := shotText(start, key), fieldLabels[key]
		if key == "duration" {
			prior, label = fmt.Sprint(number(start, "duration")), "Target duration (seconds)"
		}
		if sameFormText(prior, current[key]) {
			continue
		}
		fields = append(fields, el("label", el("input", attrs("type", "checkbox", "name", key, "value", prior, "autocomplete", "off", "aria-label", "Use opening value for "+label)),
			el("span", el("strong", txt(label)), el("small", txt("Opening brief")), txt(show(prior)), el("small", txt("Saved trial")), txt(show(current[key])))))
	}
	if len(fields) == 0 {
		return gosx.Fragment()
	}
	f := w.controls("/preview/save")
	f = append(f, fields...)
	f = append(f, button("Preview selected fields"))
	return cls("details", "trial-brief", el("summary", txt("Compare opening brief · "+countLabel(len(fields), "field"))),
		el("p", txt("Select opening values to try in this draft. The preview keeps other saved fields. Only Save shot brief changes this trial.")),
		el("form", f...))
}

// A link addresses only a result from this trial. Verify the open file
// again immediately before sending any of its contents to the browser.
func (h *workspaceHandler) recoveredDownload(rw http.ResponseWriter, r *http.Request) {
	s := h.store
	q := r.URL.Query()
	id := q.Get("project")
	i, e := strconv.Atoi(q.Get("item"))
	if !s.lab || id == "" || id != shotText(s.labBaseline.document, "id") || e != nil || i < 0 || i >= len(s.labRecovered) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.NotFound(rw, r)
		return
	}
	item := s.labRecovered[i].item
	f, e := s.OpenMedia(id, item.Name)
	if e != nil {
		http.Error(rw, "Recovered file unavailable", http.StatusConflict)
		return
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() != item.Size || verifyStream(mediaReader{ctx: r.Context(), file: f}, io.Discard, item) != nil {
		http.Error(rw, "Recovered file changed. Verify the trial media in Readiness.", http.StatusConflict)
		return
	}
	name := path.Base(item.Name)
	rw.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	rw.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(rw, r, name, info.ModTime(), io.NewSectionReader(f, 0, item.Size))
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
	for _, v := range s.labRecovered {
		fmt.Fprintf(rw, "Recovered on opening · %q from %s · SHA-256 %s\n", v.item.Name, v.from, v.item.Hash)
	}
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
	if files := w.store.labRecovered; len(files) > 0 {
		parts = append(parts, el("h3", txt("Recovered media · "+strconv.Itoa(len(files)))),
			cls("p", "fine", txt("These files matched the opening revision’s checksums. Save any copies you need before leaving the temporary lab. Downloads are verified again.")))
		labels := map[string]string{}
		for rec := range sourceRecords(origin.document, origin.shots) {
			labels[shotText(rec.asset, "path")] = rec.label
		}
		for i, v := range files {
			q := url.Values{"project": {shotText(w.project, "id")}, "item": {strconv.Itoa(i)}}
			parts = append(parts, cls("div", "trial-line recovered-file", el("strong", txt(labels[v.item.Name])),
				el("span", txt("From "+v.from+" · "+v.item.Name)),
				el("a", attrs("class", "ready-link", "href", "/download/recovered?"+q.Encode(), "download", path.Base(v.item.Name)), txt("Download copy"))))
		}
	}
	if before, after := shotText(origin.document, "title"), shotText(w.project, "title"); before != after {
		c.project = append([]boardChange{{label: "Title", details: []string{before + " → " + after}}}, c.project...)
	}
	if len(c.project)+len(c.shots)+len(c.sections)+len(c.cues) == 0 {
		parts = append(parts, el("p", txt("No editorial changes since this copy opened.")))
	}
	for _, g := range []struct {
		name    string
		changes []boardChange
	}{
		{"Project and sound", c.project}, {"Shots", c.shots}, {"Song cue changes", c.cues}, {"Song sections", c.sections},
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
			} else if change.cue != "" {
				title = link(change.label, w.href("music", "")+"&cue="+url.QueryEscape(change.cue)+"#song-cues", "ready-link")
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
