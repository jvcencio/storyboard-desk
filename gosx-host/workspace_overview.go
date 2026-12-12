package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

// Retain only counts as the index walks each validated project. Never cache
// these results with the sidebar, which has a different freshness contract.
type projectOverview struct {
	revision, shots, missing, short, unknown, approved, stale int
	pendingStarters                                           int
	seconds                                                   float64
	generation, plans, notes                                  int
	planningUnavailable                                       bool
	format, audio, audioAnchor                                string
	saved                                                     time.Time
}

func summarizeBoard(p projectSnapshot) *projectOverview {
	w := workspacePage{project: p.document, shots: p.shots}
	s := &projectOverview{revision: documentRevision(p.document), shots: len(p.shots)}
	s.saved, _ = time.Parse(time.RFC3339Nano, shotText(p.document, "updated_at"))
	batch := newDirectionBatch(w.project, w.shots)
	for _, r := range w.progressRows(batch) {
		s.seconds += number(r.shot, "duration")
		if r.approved {
			s.approved++
		} else if r.matches("starter") {
			s.pendingStarters++
		}
		if r.stale {
			s.stale++
		}
		switch {
		case !r.selected:
			s.missing++
		case r.short:
			s.short++
		case r.unmeasured:
			s.unknown++
		}
	}
	notes, plans, e := w.openProjectItems()
	s.notes, s.plans, s.planningUnavailable = len(notes), len(plans), e != nil
	switch {
	case boolean(p.document, "music_video"):
		s.format = "Music video"
		s.audioAnchor = "#song-coverage"
		if object(p.document, "soundtrack") == nil {
			s.format += " · No master"
			s.audio = "Master recording missing"
		} else {
			s.audio = measureSongSchedule(p.document).boardIssues(s.seconds)
		}
	case audioFirst(p.document):
		s.format = "Audio first"
		if _, pending := w.pendingPerformances(batch.playback); len(pending) > 0 {
			s.audioAnchor = "#performance-locks"
			s.audio = countLabel(len(pending), "scene") + " without a current lock"
		}
	default:
		s.format = "Storyboard"
	}
	return s
}

// Read saved receipts once for the entire workspace. The inspector does not
// construct a cloud worker, recover interrupted jobs or contact providers.
func (w *workspacePage) countGenerationJobs() {
	if w.labMode() && w.store.labBaseline.document != nil {
		return
	}
	jobs, e := w.store.auxDocuments("cloud/jobs")
	if e != nil {
		w.cloudError = "Generation status unavailable"
		return
	}
	for _, j := range jobs {
		if s := w.overview[shotText(j, "project_id")]; s != nil && cloudJobRuleFor(j).unfinished {
			s.generation++
		}
	}
}

func (s projectOverview) open() int { return s.generation + s.plans + s.notes }
func (s projectOverview) matches(key string) bool {
	switch key {
	case "footage":
		return s.missing+s.short+s.unknown > 0
	case "starter":
		return s.pendingStarters > 0
	case "direction":
		return s.stale > 0
	case "activity":
		return s.open() > 0
	case "audio":
		return s.audio != ""
	case "covered":
		return s.shots > 0 && s.missing+s.short+s.unknown == 0
	}
	return true
}

type projectLabel struct{ title, duplicateID string }

func (p projectLabel) link(href, class string) gosx.Node {
	if p.duplicateID == "" {
		return link(p.title, href, class)
	}
	return el("a", attrs("class", class, "href", href), txt(p.title), cls("small", "project-id", txt(" ID "+p.duplicateID)))
}

func projectNames(projects []ProjectDocument) map[string]projectLabel {
	names, counts := make(map[string]projectLabel, len(projects)), map[string]int{}
	for _, p := range projects {
		title := strings.TrimSpace(shotText(p, "title"))
		if title == "" {
			title = "Untitled project"
		}
		names[shotText(p, "id")] = projectLabel{title: title}
		counts[strings.ToLower(title)]++
	}
	for id, name := range names {
		if counts[strings.ToLower(name.title)] > 1 {
			name.duplicateID = id
			names[id] = name
		}
	}
	return names
}

func projectFinder(overview bool) gosx.Node {
	label := "Find a project"
	var order gosx.Node = gosx.Fragment()
	if overview {
		label = "Find in this list"
		order = el("label", txt("Sort by"), el("select", attrs("data-project-sort", "", "autocomplete", "off"),
			el("option", attrs("value", "recent"), txt("Last saved")), el("option", attrs("value", "title"), txt("Title A–Z")),
			el("option", attrs("value", "gaps"), txt("Most footage gaps")), el("option", attrs("value", "open"), txt("Most open items"))))
	}
	return cls("div", "find-project", attrs("data-project-finder", "", "hidden", ""),
		el("label", txt(label), el("input", attrs("type", "search", "placeholder", "Project title", "autocomplete", "off", "maxlength", "160", "spellcheck", "false"))), order,
		el("span", attrs("class", "fine", "role", "status", "data-project-count", "")))
}

func (w workspacePage) projectOverview(names map[string]projectLabel) gosx.Node {
	filters := [][2]string{{"", "All projects"}, {"footage", "Footage gaps"}, {"starter", "Starters to review"}, {"direction", "Outdated direction"}, {"audio", "Song & scene audio"}, {"activity", "Open items"}, {"covered", "Full shot coverage"}}
	var counts, rows []any
	selected := ""
	for _, filter := range filters {
		n := 0
		for _, s := range w.overview {
			if s.matches(filter[0]) {
				n++
			}
		}
		a := attrs("class", "readiness-count", "href", "/?view=overview&show="+filter[0]+"#overview")
		if filter[0] == w.readinessFilter {
			a = append(a, gosx.Attr("aria-current", "true"))
			selected = filter[0]
		}
		counts = append(counts, el("a", a, el("span", txt(filter[1])), el("strong", txt(fmt.Sprint(n)))))
	}
	var warnings []any
	if w.cloudError != "" {
		warnings = append(warnings, cls("p", "error", txt("Generation status unavailable. Open items include only known planning tasks and findings.")))
	}
	if w.labMode() && w.store.labBaseline.document != nil {
		warnings = append(warnings, cls("p", "fine", txt("Generation receipts stayed in the original workspace.")))
	}
	var ids []string
	for _, p := range w.projects {
		id := shotText(p, "id")
		s := w.overview[id]
		if s == nil || !s.matches(selected) {
			continue
		}
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool { return w.overview[ids[i]].saved.After(w.overview[ids[j]].saved) })
	for _, id := range ids {
		rows = append(rows, w.overview[id].row(id, names[id]))
	}
	finder := gosx.Fragment()
	if len(rows) > 1 {
		finder = projectFinder(true)
	}
	if len(rows) == 0 {
		if len(w.overview) == 0 {
			return cls("section", "paper", el("h1", txt("No readable projects found")), w.spacePanel(names))
		}
		rows = append(rows, cls("div", "overview-row", el("p", txt("No projects match this filter.")), link("Show all projects", "/?view=overview", "ready-link")))
	}
	return el("section", attrs("id", "overview"),
		cls("div", "project-heading", el("h1", txt("Project overview")), el("p", txt("Each count is a number of projects. Choose a group, then follow a link to see the work."))),
		w.spacePanel(names), fragment(warnings...),
		cls("nav", "readiness-counts", attrs("aria-label", "Filter projects"), fragment(counts...)),
		cls("div", "paper overview-list", finder, fragment(rows...)),
		cls("p", "fine", txt("Based on saved revisions. Refresh to see newer saves. Coverage uses selected clip durations and trim points. Check sources and song sections in each project before export.")))
}

func (s projectOverview) row(id string, name projectLabel) gosx.Node {
	ready := pageURL(id, "readiness", "", "")
	title := name.title
	saved := gosx.Fragment()
	if !s.saved.IsZero() {
		saved = el("time", attrs("class", "fine", "datetime", s.saved.Format(time.RFC3339Nano)), txt("Saved "+s.saved.Local().Format("Jan 2, 2006 · 3:04 PM MST")))
	}
	details := el("div", cls("p", "eyebrow", txt(s.format)), el("h2", name.link(pageURL(id, "board", "", ""), "")), cls("span", "fine", txt(fmt.Sprintf("Revision %d · %s · %s", s.revision, countLabel(s.shots, "shot"), sectionSeconds(s.seconds)))), saved, link("Open readiness", ready+"#readiness", "ready-link"))
	covered := s.shots - s.missing - s.short - s.unknown
	footage := []any{cls("p", "eyebrow", txt("Footage")), el("strong", txt(fmt.Sprintf("%d of %d shots covered", covered, s.shots))),
		el("progress", attrs("aria-label", title+" shot coverage", "value", fmt.Sprint(covered), "max", fmt.Sprint(max(1, s.shots))))}
	for _, v := range []struct {
		n          int
		label, key string
	}{{s.missing, "missing clip", "missing"}, {s.short, "short clip", "short"}, {s.unknown, "unmeasured clip", "unknown"}} {
		if v.n > 0 {
			footage = append(footage, link(countLabel(v.n, v.label), ready+"&show="+v.key+"#readiness", "ready-link needs-work"))
		}
	}
	starterStatus := "No starters to review"
	if n := s.pendingStarters + s.approved; n > 0 {
		starterStatus = fmt.Sprintf("%d of %d starters approved", s.approved, n)
	}
	review := []any{cls("p", "eyebrow", txt("Approvals & audio")), el("strong", txt(starterStatus))}
	if n := s.pendingStarters; n > 0 {
		review = append(review, link(countLabel(n, "starter")+" to review", ready+"&show=starter#readiness", "ready-link"))
	}
	if s.stale > 0 {
		review = append(review, link(countLabel(s.stale, "outdated direction review"), ready+"&show=direction#readiness", "ready-link needs-work"))
	}
	work := []any{cls("p", "eyebrow", txt("Open items"))}
	if s.open() > 0 {
		work = append(work, link("Review "+countLabel(s.open(), "open item"), ready+"&open=activity#open-items", "ready-link"))
		for _, v := range []struct {
			n     int
			label string
		}{{s.generation, "generation request"}, {s.plans, "planning task"}, {s.notes, "cut finding"}} {
			if v.n > 0 {
				work = append(work, cls("span", "fine", txt(countLabel(v.n, v.label))))
			}
		}
	} else {
		work = append(work, cls("span", "fine", txt("No known open items")))
	}
	if s.audio != "" {
		review = append(review, link(s.audio, ready+s.audioAnchor, "ready-link needs-work"))
	}
	if s.planningUnavailable {
		work = append(work, cls("span", "needs-work", txt("Planning status unavailable")))
	}
	return cls("article", "overview-row", attrs("data-gaps", fmt.Sprint(s.shots-covered), "data-open", fmt.Sprint(s.open())), details, el("div", footage...), el("div", review...), el("div", work...))
}
