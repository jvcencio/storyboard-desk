package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
	"github.com/jvcencio/storyboard-desk/gosx-host/internal/mediafile"
	"m31labs.dev/gosx"
)

type shotProgress struct {
	shot                                         ProjectDocument
	number                                       int
	start                                        float64
	starter, clip                                string
	stillName, clipName                          string
	in, end                                      float64
	rounding                                     float64
	approved, selected, short, unmeasured, stale bool
}

// Read at most one asset array for both selections. Empty slots need no
// lookup. Preserve the distinction between a missing out point and one set
// explicitly to zero or null on an older board.
type progressTake struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Binned   string         `json:"binned_at"`
	Name     string         `json:"original_name"`
	In       float64        `json:"in_seconds"`
	Duration float64        `json:"duration_seconds"`
	Out      jsontext.Value `json:"out_seconds"`
}

func progressSelections(s ProjectDocument) (still, clip *progressTake) {
	starterID, clipID := shotText(s, "selected_keyframe"), shotText(s, "selected_clip")
	if (starterID == "" && clipID == "") || len(s["assets"]) == 0 {
		return
	}
	var takes []progressTake
	if err := jsonv2.Unmarshal(s["assets"], &takes); err != nil {
		// Duplicate keys and non-string values use the legacy reader.
		takes = nil
		for _, a := range list(s, "assets") {
			takes = append(takes, progressTake{ID: shotText(a, "id"), Kind: shotText(a, "kind"), Binned: shotText(a, "binned_at"), Name: shotText(a, "original_name"), In: number(a, "in_seconds"), Duration: number(a, "duration_seconds"), Out: jsontext.Value(a["out_seconds"])})
		}
	}
	for i := range takes {
		t := &takes[i]
		if t.ID == "" || t.Binned != "" {
			continue
		}
		if still == nil && t.ID == starterID && (t.Kind == "" || t.Kind == "keyframe") {
			still = t
		}
		if clip == nil && t.ID == clipID && (t.Kind == "" || t.Kind == "clip") {
			clip = t
		}
	}
	return
}

func measureShot(s, p ProjectDocument, index int) shotProgress {
	r := shotProgress{shot: s, number: (index + 1) * 10, starter: "No starter", clip: "No clip"}
	still, take := progressSelections(s)
	if still != nil {
		r.stillName = still.Name
		r.approved = imageApproved(p, s)
		r.starter = "Review needed"
		if r.approved {
			r.starter = "Approved"
		}
	}
	if take != nil {
		r.selected = true
		r.clipName = take.Name
		r.in, r.end = take.In, take.Duration
		if len(take.Out) > 0 {
			r.end = 0
			_ = json.Unmarshal(take.Out, &r.end)
		}
		available := max(0, r.end-r.in)
		target := number(s, "duration")
		switch {
		case r.end <= 0:
			r.unmeasured = true
			r.clip = "Check duration"
		case r.in < 0 || r.in >= r.end || take.Duration > 0 && r.end > take.Duration+.001:
			r.unmeasured = true
			r.clip = "Check range"
		case mediafile.VisibleGap(target - available):
			r.short = true
			r.clip = sectionSeconds(target-available) + " short"
		default:
			r.clip = sectionSeconds(available) + " available"
			if gap := target - available; gap > 1e-10 {
				r.rounding = gap
				r.clip += " · within 1 ms"
			}
		}
	}
	return r
}

func (r shotProgress) matches(filter string) bool {
	switch filter {
	case "direction":
		return r.stale
	case "starter":
		// A selected clip can stand alone. Keep a pending or broken
		// starter selection visible even after a clip has been chosen.
		return !r.approved && (!r.selected || shotText(r.shot, "selected_keyframe") != "")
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

func (w workspacePage) progressRows(batch *directionBatch) []shotProgress {
	rows := make([]shotProgress, 0, len(w.shots))
	elapsed := 0.0
	for i, s := range w.shots {
		start := elapsed
		elapsed += number(s, "duration")
		if w.scene != "" && w.scene != shotText(s, "scene") {
			continue
		}
		r := measureShot(s, w.project, i)
		r.start = start
		if review := object(s, "direction_review"); review != nil && shotText(review, "current_basis") != batch.basis(s) {
			r.stale = true
		}
		rows = append(rows, r)
	}
	return rows
}

func (w workspacePage) readiness() gosx.Node {
	id := shotText(w.project, "id")
	base := pageURL(id, "readiness", "", w.scene)
	all := pageURL(id, "readiness", "", "")
	batch := newDirectionBatch(w.project, w.shots)
	rows := w.progressRows(batch)
	approved, selected, short, unknown, stale := 0, 0, 0, 0, 0
	pendingStarters := 0
	rounded, rounding := 0, 0.0
	for _, r := range rows {
		if r.stale {
			stale++
		}
		if r.approved {
			approved++
		} else if r.matches("starter") {
			pendingStarters++
		}
		if r.selected {
			selected++
		}
		if r.short {
			short++
		}
		if r.rounding > 0 {
			rounded++
			rounding += r.rounding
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
	scenes := []string{""}
	seen := map[string]bool{"": true}
	for _, s := range w.shots {
		name := shotText(s, "scene")
		if !seen[name] {
			seen[name] = true
			scenes = append(scenes, name)
		}
	}
	controls := []any{el("h2", txt("Production readiness"))}
	if len(scenes) > 1 || w.scene != "" {
		controls = append(controls, el("form", attrs("method", "get", "action", "/#readiness", "class", "readiness-scope"), hidden("project", id), hidden("view", "readiness"), hidden("show", w.readinessFilter), w.selectField("", "Scene / sequence", "scene", w.scene, scenes), button("Filter")))
	}
	controls = append(controls, link("Review full sequence", pageURL(id, "review", "", ""), "button secondary"))
	header := cls("div", "readiness-head", controls...)
	metrics := cls("nav", "readiness-counts", attrs("aria-label", "Filter shots by readiness"),
		counter("", "All shots", total), counter("selected", "Selected clips", selected), counter("missing", "Missing clips", total-selected), counter("short", "Short clips", short), counter("unknown", "Unmeasured", unknown), counter("starter", "Starters to review", pendingStarters))
	summary := fmt.Sprintf("Shots with enough footage · %d of %d", selected-short-unknown, total)
	if approved+pendingStarters > 0 {
		summary += fmt.Sprintf("   /   Approved starters · %d of %d", approved, approved+pendingStarters)
	}
	if approved+pendingStarters < total {
		summary += "   /   Starter images are optional for shots with a selected clip."
	}
	items := []any{attrs("class", "readiness", "id", "readiness"), header, metrics, cls("p", "fine", txt(summary))}
	if rounded > 0 {
		items = append(items, cls("p", "fine", txt(fmt.Sprintf("Included in coverage · %s under target by less than 1 ms each (%.3f ms total).", countLabel(rounded, "clip"), rounding*1000))))
	}
	items = append(items, w.readinessReviews(base, stale), w.fileChecks(base+"&show="+url.QueryEscape(w.readinessFilter)))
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
			return f.href(shotText(w.project, "id"), sid, w.scene, w.promptProvider)
		}
		clipClass := "ready-link"
		if r.short || r.unmeasured || !r.selected {
			clipClass += " needs-work"
		}
		name := fmt.Sprintf("%03d · %s", r.number, shotText(r.shot, "title"))
		shotLinks := []any{link(name, pageURL(id, "board", sid, w.scene)+"#shot-editor", "ready-link"), cls("div", "fine", txt(shotText(r.shot, "scene")))}
		if w.inspection() || w.labMode() {
			warning := ""
			if w.files != nil {
				warning = w.files.selected[sid]
			}
			shotLinks = append(shotLinks, cls("div", "fine needs-work", attrs("data-source-warning", sid), txt(warning)))
		}
		if r.stale {
			if w.inspection() {
				shotLinks = append(shotLinks, cls("p", "fine needs-work", txt("Direction review outdated")))
			} else {
				shotLinks = append(shotLinks, el("div", link("Direction review outdated", pageURL(shotText(w.project, "id"), "handoff", sid, ""), "ready-link needs-work")))
			}
		}
		shotLinks = append(shotLinks, el("a", attrs("class", "ready-link review-from", "href", pageURL(id, "review", sid, w.scene)+"&start=here#sequence", "aria-label", "Review from "+name), txt("Review from here")))
		table = append(table, cls("div", "readiness-shot",
			el("div", shotLinks...),
			link(r.starter, destination("keyframe"), "ready-link"), link(r.clip, destination("clip"), clipClass), el("span", txt(sectionSeconds(number(r.shot, "duration"))))))
		if w.options != nil {
			table = append(table, w.footageLinks(r))
		}
		count++
	}
	if count == 0 {
		table = append(table, el("p", txt("No shots match this filter.")))
	}
	listHeader := []any{el("h2", txt("Shot list")), link("Show all shots", all+"#readiness", "ready-link")}
	if (w.inspection() || w.labMode()) && (w.options != nil || (count > 0 && selected-short-unknown < total)) {
		listHeader = append(listHeader, w.footageHeading(base+"&show="+url.QueryEscape(w.readinessFilter)))
	}
	sheet := gosx.Fragment()
	if count > 0 {
		q := url.Values{"project": {id}, "show": {w.readinessFilter}, "scene": {w.scene}, "revision": {fmt.Sprint(documentRevision(w.project))}}
		listHeader = append(listHeader, link("Download "+countLabel(count, "shot")+" · CSV", "/download/readiness?"+q.Encode(), "button secondary"))
		if w.inspection() || w.labMode() {
			sheet = w.sheetForm(q, count)
		}
	}
	items = append(items, cls("section", "paper", cls("div", "readiness-head", listHeader...), sheet, fragment(table...), cls("p", "fine", txt("Durations use saved selections and trim points. The CSV includes only the shots shown, with start times in the full sequence."))))
	return el("section", items...)
}

func (w workspacePage) openProjectItems() ([]ProjectDocument, []planningJob, error) {
	var open []ProjectDocument
	var planning []planningJob
	for _, n := range list(w.project, "cut_notes") {
		if shotText(n, "state") == "Open" {
			open = append(open, n)
		}
	}
	log, e := readPlanning(w.project)
	if e == nil {
		for _, j := range log.Jobs {
			if activePlanningStatus(j.Status) || j.Status == "unknown" {
				planning = append(planning, j)
			}
		}
	}
	return open, planning, e
}

func (w workspacePage) readinessReviews(base string, stale int) gosx.Node {
	open, planning, e := w.openProjectItems()
	jobText := countLabel(len(w.pendingGeneration), "unfinished generation request")
	if w.hasTrial() {
		jobText = "Generation receipts stayed in the original workspace"
	}
	if w.cloudError != "" {
		jobText = "Generation status unavailable"
	}
	planText := countLabel(len(planning), "unsettled planning task")
	if e != nil {
		planText = "Planning status unavailable"
	}
	findings := countLabel(len(open), "open finding") + " across cuts"
	rows := []any{}
	if w.scene != "" {
		rows = append(rows, el("strong", txt("Project activity")))
	}
	if w.inspection() {
		rows = append(rows, el("span", txt(jobText)), el("span", txt(planText)), el("span", txt(findings)))
	} else {
		rows = append(rows, link(jobText, w.href("generate", ""), "ready-link"), link(planText, w.href("planning", "")+"#planning-activity", "ready-link"), link(findings, w.href("compare", ""), "ready-link"))
	}
	if stale > 0 {
		rows = append(rows, link(countLabel(stale, "outdated direction review"), base+"&show=direction#readiness", "ready-link needs-work"))
	}
	return gosx.Fragment(cls("div", "readiness-review", rows...), w.activityPanel(planning, open))
}

func (w workspacePage) pendingPerformances(playback map[string]scenePlayback) (int, []ProjectDocument) {
	seen := map[string]bool{}
	var pending []ProjectDocument
	for _, s := range w.shots {
		scene := shotText(s, "scene")
		if seen[scene] {
			continue
		}
		seen[scene] = true
		if playback[shotText(s, "id")].take == nil {
			pending = append(pending, s)
		}
	}
	return len(seen), pending
}

func (w workspacePage) performanceProgress(playback map[string]scenePlayback) gosx.Node {
	total, pending := w.pendingPerformances(playback)
	var links []any
	for _, s := range pending {
		scene := shotText(s, "scene")
		if scene == "" {
			scene = "Unnamed scene"
		}
		links = append(links, link(scene, pageURL(shotText(w.project, "id"), "scene-audio", shotText(s, "id"), ""), "ready-link needs-work"))
	}
	label := fmt.Sprintf("Locked performances · %d of %d scenes", total-len(pending), total)
	return cls("section", "paper", attrs("id", "performance-locks"), el("h2", txt(label)), cls("div", "readiness-review", fragment(links...)))
}

// The readiness view summarizes stored ranges only. Export still verifies files
// and source hashes, and the rough assembly remains independent of the selects.
func preferredSeconds(section ProjectDocument, assets sectionLookup) (seconds float64, excluded int) {
	seen := map[string]bool{}
	for _, row := range list(section, "coverage") {
		if hasFalse(row, "include_in_handoff") {
			continue
		}
		key := coverageKey(row)
		start, end := number(row, "in_seconds"), number(row, "out_seconds")
		if _, reason := rangeSource(row, assets); seen[key] || reason != "" {
			excluded++
			continue
		}
		seen[key] = true
		seconds += end - start
	}
	return
}

func (w workspacePage) sectionProgress() gosx.Node {
	action := "Edit sections"
	if w.inspection() {
		action = "View sections"
	}
	content := []any{attrs("id", "song-coverage"), cls("div", "readiness-head", el("h2", txt("Song coverage")), link(action, w.href("sections", ""), "ready-link"))}
	track := object(w.project, "soundtrack")
	if track == nil {
		if w.inspection() {
			return cls("section", "paper", content[0], content[1], el("p", txt("No soundtrack attached.")))
		}
		return cls("section", "paper", content[0], content[1], link("Attach a soundtrack", w.href("music", ""), "ready-link"))
	}
	schedule := measureSongSchedule(w.project)
	if schedule.duration > 0 {
		content = append(content, schedule.pictureSummary(w))
	}
	if schedule.shotOnly() {
		if w.canAuditionMaster() {
			content = append(content, link("Plan sections", w.href("sections", "")+"&gap="+gapKey(w.project, 0)+"#gap-plan", "ready-link"))
		}
		return cls("section", "paper", content...)
	}
	content = append(content, schedule.summary(w))
	data := ProjectDocument{"music_sections": w.project["music_sections"]}
	prepareCoverage(data)
	sections := list(data, "music_sections")
	if len(sections) == 0 {
		return cls("section", "paper", content...)
	}
	var earlier []any
	assets := indexSectionMedia(w.shots).assets
	for _, s := range sections {
		name := strings.TrimSpace(shotText(s, "label"))
		href := sectionURL(shotText(w.project, "id"), "", w.scene, shotText(s, "id"))
		sectionName := link(name, href, "ready-link")
		if shotText(s, "track_sha256") != shotText(track, "sha256") {
			earlier = append(earlier, sectionName)
			continue
		}
		start, end := number(s, "start_seconds"), number(s, "end_seconds")
		duration := roundSeconds(roundSeconds(end) - roundSeconds(start))
		assembly := measureAssembly(s, assets)
		assemblyText := "Rough assembly · " + assembly.description()
		secs, excluded := preferredSeconds(s, assets)
		secs = roundSeconds(secs)
		label := sectionSeconds(secs) + " / " + sectionSeconds(duration)
		status := sectionSeconds(secs-duration) + " extra"
		if secs < duration {
			status = "Need " + sectionSeconds(duration-secs)
		} else if secs == duration {
			status = "On target"
		}
		if excluded > 0 {
			status += fmt.Sprintf(" · %d invalid", excluded)
		}
		if !(songBounds{Start: start, End: end}).validFor(schedule.duration) {
			assemblyText = "Check the soundtrack and section boundaries before using this cut."
			label, status = "Check timing", "Review soundtrack"
			secs = 0
		}
		content = append(content, cls("div", "coverage-line", sectionName, el("progress", attrs("aria-label", name+" footage", "max", fmt.Sprint(max(.001, duration)), "value", fmt.Sprint(min(secs, max(0, duration))))), el("span", txt(label)), el("strong", txt(status))))
		content = append(content, cls("p", "assembly-info", txt(assemblyText)))
	}
	content = append(content, cls("p", "fine", txt("Preferred ranges included in the handoff, measured against section length. Extra footage gives you alternatives for the edit.")))
	if len(earlier) > 0 {
		content = append(content, el("details", el("summary", txt("Review soundtrack · earlier sections")), cls("div", "readiness-review", earlier...)))
	}
	return cls("section", "paper", content...)
}
