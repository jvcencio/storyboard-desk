package main

import (
	"fmt"
	"m31labs.dev/gosx"
	"net/url"
	"strings"
)

type shotProgress struct {
	shot                                         ProjectDocument
	number                                       int
	starter, clip                                string
	approved, selected, short, unmeasured, stale bool
}

func measureShot(s, p ProjectDocument, index int) shotProgress {
	r := shotProgress{shot: s, number: (index + 1) * 10, starter: "No starter", clip: "No clip"}
	if selectedAsset(s, "keyframe") != nil {
		r.approved = imageApproved(p, s)
		r.starter = "Review needed"
		if r.approved {
			r.starter = "Approved"
		}
	}
	if a := selectedAsset(s, "clip"); a != nil {
		r.selected = true
		end := rangeEnd(a)
		available := max(0, end-number(a, "in_seconds"))
		target := number(s, "duration")
		switch {
		case end <= 0:
			r.unmeasured = true
			r.clip = "Check duration"
		case available+0.0001 < target:
			r.short = true
			r.clip = fmt.Sprintf("%.2f s short", target-available)
		default:
			r.clip = fmt.Sprintf("%.2f s available", available)
		}
	}
	return r
}

func (r shotProgress) matches(filter string) bool {
	switch filter {
	case "direction":
		return r.stale
	case "starter":
		return !r.approved
	case "missing":
		return !r.selected
	case "short":
		return r.short
	case "unknown":
		return r.unmeasured
	case "selected":
		return r.selected
	}
	return true
}

func (w workspacePage) readiness() gosx.Node {
	base := pageURL(shotText(w.project, "id"), "readiness", "", "")
	rows := make([]shotProgress, 0, len(w.shots))
	approved, selected, short, unknown, stale := 0, 0, 0, 0, 0
	batch := newDirectionBatch(w.project, w.shots)
	for i, s := range w.shots {
		r := measureShot(s, w.project, i)
		if review := object(s, "direction_review"); review != nil && shotText(review, "current_basis") != batch.basis(s) {
			r.stale = true
			stale++
		}
		rows = append(rows, r)
		if r.approved {
			approved++
		}
		if r.selected {
			selected++
		}
		if r.short {
			short++
		}
		if r.unmeasured {
			unknown++
		}
	}
	total := len(rows)
	counter := func(filter, label string, n int) gosx.Node {
		a := attrs("href", base+"&show="+filter+"#readiness", "class", "readiness-count")
		if w.readinessFilter == filter {
			a = append(a, gosx.Attr("aria-current", "true"))
		}
		return el("a", a, el("span", txt(label)), el("strong", txt(fmt.Sprint(n))))
	}
	header := cls("div", "readiness-head", el("h2", txt("Production readiness")), link("Review sequence", w.href("review", ""), "button secondary"))
	metrics := cls("nav", "readiness-counts", attrs("aria-label", "Filter shots by readiness"),
		counter("", "All shots", total), counter("selected", "Selected clips", selected), counter("missing", "Missing clips", total-selected), counter("short", "Short clips", short), counter("unknown", "Unmeasured", unknown), counter("starter", "Unapproved or missing starters", total-approved))
	summary := fmt.Sprintf("Approved starters · %d of %d     /     Shots with enough footage · %d of %d", approved, total, selected-short-unknown, total)
	items := []any{attrs("class", "readiness", "id", "readiness"), header, metrics, cls("p", "fine", txt(summary)), w.readinessReviews(base, stale), w.fileChecks(base)}
	if boolean(w.project, "music_video") {
		items = append(items, w.sectionProgress())
	}
	if audioFirst(w.project) {
		items = append(items, w.performanceProgress(batch.playback))
	}
	table := []any{cls("div", "readiness-shot readiness-legend", el("span", txt("Shot")), el("span", txt("Starter image")), el("span", txt("Footage")), el("span", txt("Target")))}
	count := 0
	for _, r := range rows {
		if !r.matches(w.readinessFilter) {
			continue
		}
		sid := shotText(r.shot, "id")
		destination := func(kind string) string {
			f := readLibraryQuery(nil)
			f.kind = kind
			if id := shotText(r.shot, "selected_"+kind); id != "" {
				f.focus = sid + ":" + id
			}
			return f.href(shotText(w.project, "id"), sid, "", w.promptProvider)
		}
		clipClass := "ready-link"
		if r.short || r.unmeasured || !r.selected {
			clipClass += " needs-work"
		}
		name := fmt.Sprintf("%03d · %s", r.number, shotText(r.shot, "title"))
		shotLinks := []any{link(name, pageURL(shotText(w.project, "id"), "board", sid, "")+"#shot-editor", "ready-link"), cls("div", "fine", txt(shotText(r.shot, "scene")))}
		if r.stale {
			if w.inspection() {
				shotLinks = append(shotLinks, cls("p", "fine needs-work", txt("Direction review outdated")))
			} else {
				shotLinks = append(shotLinks, el("div", link("Direction review outdated", pageURL(shotText(w.project, "id"), "handoff", sid, ""), "ready-link needs-work")))
			}
		}
		table = append(table, cls("div", "readiness-shot",
			el("div", shotLinks...),
			link(r.starter, destination("keyframe"), "ready-link"), link(r.clip, destination("clip"), clipClass), el("span", txt(fmt.Sprintf("%.2f s", number(r.shot, "duration"))))))
		count++
	}
	if count == 0 {
		table = append(table, el("p", txt("No shots match this filter.")))
	}
	items = append(items, cls("section", "paper", cls("div", "readiness-head", el("h2", txt("Shot list")), link("Show all shots", base+"#readiness", "ready-link")), fragment(table...), cls("p", "fine", txt("Durations use saved selections and trim points. Select a title to see the shot brief, or a status to inspect the media."))))
	return el("section", items...)
}

func (w workspacePage) readinessReviews(base string, stale int) gosx.Node {
	jobs, open, planning := 0, 0, 0
	for _, j := range list(w.cloudState, "jobs") {
		if cloudJobRuleFor(j).unfinished {
			jobs++
		}
	}
	for _, n := range list(w.project, "cut_notes") {
		if shotText(n, "state") == "Open" {
			open++
		}
	}
	log, e := readPlanning(w.project)
	for _, j := range log.Jobs {
		if activePlanningStatus(j.Status) || j.Status == "unknown" {
			planning++
		}
	}
	jobText := countLabel(jobs, "unfinished generation request")
	if w.cloudError != "" {
		jobText = "Generation status unavailable"
	}
	planText := countLabel(planning, "unsettled planning task")
	if e != nil {
		planText = "Planning status unavailable"
	}
	findings := countLabel(open, "open finding") + " across cuts"
	rows := []any{}
	if w.inspection() {
		rows = append(rows, el("span", txt(jobText)), el("span", txt(planText)), el("span", txt(findings)))
	} else {
		rows = append(rows, link(jobText, w.href("generate", ""), "ready-link"), link(planText, w.href("planning", "")+"#planning-activity", "ready-link"), link(findings, w.href("compare", ""), "ready-link"))
	}
	if stale > 0 {
		rows = append(rows, link(countLabel(stale, "outdated direction review"), base+"&show=direction#readiness", "ready-link needs-work"))
	}
	return cls("div", "readiness-review", rows...)
}

func (w workspacePage) performanceProgress(playback map[string]scenePlayback) gosx.Node {
	seen := map[string]bool{}
	pending := []any{}
	for _, s := range w.shots {
		scene := shotText(s, "scene")
		if seen[scene] {
			continue
		}
		seen[scene] = true
		if playback[shotText(s, "id")].take == nil {
			if scene == "" {
				scene = "Unnamed scene"
			}
			if w.inspection() {
				pending = append(pending, el("span", txt(scene)))
				continue
			}
			pending = append(pending, link(scene, w.href("scene-audio", shotText(s, "id")), "ready-link needs-work"))
		}
	}
	label := fmt.Sprintf("Locked performances · %d of %d scenes", len(seen)-len(pending), len(seen))
	return cls("section", "paper", el("h2", txt(label)), cls("div", "readiness-review", fragment(pending...)))
}

// The readiness view summarizes stored ranges only. Export still verifies files
// and source hashes, and the rough assembly remains independent of the selects.
func preferredSeconds(section ProjectDocument, assets map[[2]string]ProjectDocument) (seconds float64, excluded int) {
	seen := map[string]bool{}
	for _, row := range list(section, "coverage") {
		if hasFalse(row, "include_in_handoff") {
			continue
		}
		key := coverageKey(row)
		asset := assets[[2]string{shotText(row, "source_shot"), shotText(row, "source_asset")}]
		start, end := number(row, "in_seconds"), number(row, "out_seconds")
		_, err := sectionRange(asset, start, end, number(row, "source_duration_seconds"))
		hash := shotText(row, "source_sha256")
		if seen[key] || err != nil || shotText(asset, "kind") != "clip" || shotText(asset, "binned_at") != "" || hash != "" && hash != shotText(asset, "sha256") {
			excluded++
			continue
		}
		seen[key] = true
		seconds += end - start
	}
	return
}

func (w workspacePage) sectionProgress() gosx.Node {
	content := []any{cls("div", "readiness-head", el("h2", txt("Song coverage")), link("Edit sections", w.href("sections", ""), "ready-link"))}
	if w.inspection() {
		content[0] = el("h2", txt("Song coverage"))
	}
	if object(w.project, "soundtrack") == nil {
		if w.inspection() {
			return cls("section", "paper", content[0], el("p", txt("No soundtrack attached.")))
		}
		return cls("section", "paper", content[0], link("Attach a soundtrack", w.href("music", ""), "ready-link"))
	}
	data := ProjectDocument{"music_sections": w.project["music_sections"]}
	prepareCoverage(data)
	sections := list(data, "music_sections")
	if len(sections) == 0 {
		return cls("section", "paper", content[0], el("p", txt("Add sections to compare preferred footage with song timing.")))
	}
	assets := map[[2]string]ProjectDocument{}
	for _, s := range w.shots {
		for _, a := range list(s, "assets") {
			assets[[2]string{shotText(s, "id"), shotText(a, "id")}] = a
		}
	}
	for _, s := range sections {
		duration := number(s, "end_seconds") - number(s, "start_seconds")
		secs, excluded := preferredSeconds(s, assets)
		label := fmt.Sprintf("%.1f s / %.1f s", secs, duration)
		status := fmt.Sprintf("%.1f s extra", secs-duration)
		if secs < duration {
			status = fmt.Sprintf("Need %.1f s", duration-secs)
		} else if secs == duration {
			status = "On target"
		}
		if excluded > 0 {
			status += fmt.Sprintf(" · %d invalid", excluded)
		}
		if _, err := soundtrack(w.project, s); err != nil || duration <= 0 {
			label, status = "Check timing", "Review soundtrack"
			secs = 0
		}
		name := strings.TrimSpace(shotText(s, "label"))
		href := w.href("sections", "") + "#section-" + url.PathEscape(shotText(s, "id"))
		var sectionName gosx.Node = link(name, href, "ready-link")
		if w.inspection() {
			sectionName = el("span", txt(name))
		}
		content = append(content, cls("div", "coverage-line", sectionName, el("progress", attrs("aria-label", name+" footage", "max", fmt.Sprint(max(.001, duration)), "value", fmt.Sprint(min(secs, max(0, duration))))), el("span", txt(label)), el("strong", txt(status))))
	}
	content = append(content, cls("p", "fine", txt("Preferred ranges included in the handoff, measured against section length. Extra footage gives you alternatives for the edit.")))
	return cls("section", "paper", content...)
}
