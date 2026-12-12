package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

// Readiness only needs pending job labels. Never use the generation form's
// full status snapshot, which also loads the project, prompts and model list.
type generationSummary struct {
	shot, model, kind, status, created string
}

// Inspection and lab copies display durable statuses exactly as recorded.
// Constructing a provider service would apply interruption recovery rules.
func (w *workspacePage) savedGenerationReceipts() []ProjectDocument {
	if w.hasTrial() {
		return nil
	}
	all, e := w.store.auxDocuments("cloud/jobs")
	if e != nil {
		w.cloudError = e.Error()
		return nil
	}
	id := shotText(w.project, "id")
	var jobs []ProjectDocument
	for _, j := range all {
		if shotText(j, "project_id") == id {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

func (w *workspacePage) readGenerationActivity() {
	if w.hasTrial() {
		return
	}
	id := shotText(w.project, "id")
	add := func(j ProjectDocument) {
		if shotText(j, "project_id") == id && cloudJobRuleFor(j).unfinished {
			w.pendingGeneration = append(w.pendingGeneration, generationSummary{shotText(j, "shot_id"), shotText(j, "model"), shotText(j, "kind"), shotText(j, "status"), shotText(j, "created_at")})
		}
	}
	if w.inspection() || w.labMode() {
		for _, j := range w.savedGenerationReceipts() {
			add(j)
		}
	} else {
		cloud, e := w.store.Cloud()
		if e != nil {
			w.cloudError = e.Error()
			return
		}
		cloud.mu.Lock()
		e = cloud.load()
		if e == nil {
			for _, j := range cloud.jobs {
				add(j)
			}
		}
		cloud.mu.Unlock()
		if e != nil {
			w.cloudError = e.Error()
			return
		}
	}
	jobs := w.pendingGeneration
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].created != jobs[j].created {
			return jobs[i].created > jobs[j].created
		}
		if jobs[i].shot != jobs[j].shot {
			return jobs[i].shot < jobs[j].shot
		}
		return jobs[i].model < jobs[j].model
	})
}

func activityTime(v string) string {
	if when, e := time.Parse(time.RFC3339Nano, v); e == nil {
		return when.Local().Format("2 Jan 2006 · 15:04 MST")
	}
	return v
}

func activityLabel(values ...string) string {
	var labels []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			labels = append(labels, v)
		}
	}
	return strings.Join(labels, " · ")
}

func (w workspacePage) activityPanel(planning []planningJob, notes []ProjectDocument) gosx.Node {
	total := len(w.pendingGeneration) + len(planning) + len(notes)
	if total == 0 {
		return gosx.Fragment()
	}
	rows := []any{}
	names := map[string]string{}
	for i, s := range w.shots {
		names[shotText(s, "id")] = fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title"))
	}
	add := func(label, detail, sid string) {
		var body []any
		if name := names[sid]; name != "" {
			body = append(body, link(name, pageURL(shotText(w.project, "id"), "board", sid, "")+"#shot-editor", "ready-link"))
		} else if sid != "" {
			body = append(body, cls("span", "fine", txt("Shot unavailable")))
		}
		body = append(body, el("p", txt(detail)))
		rows = append(rows, cls("div", "activity-item", el("strong", txt(label)), el("div", body...)))
	}
	for _, j := range w.pendingGeneration {
		status := j.status
		if status == "" {
			status = "status unavailable"
		}
		desc := activityLabel(j.kind, j.model, activityTime(j.created))
		if status == "unknown" || status == "submitting" {
			desc = activityLabel(desc, "Check provider activity before retrying.")
		}
		add(activityLabel("Generation", strings.ReplaceAll(status, "_", " ")), desc, j.shot)
	}
	for _, job := range planning {
		add(activityLabel("Planning", job.Status), activityLabel(job.Kind, job.Provider, job.Model, activityTime(job.Created)), "")
	}
	if len(notes) > 0 {
		byBasis := map[string]cutComparison{}
		for _, passage := range savedPassages(w.project) {
			byBasis[passage.basis()] = passage
		}
		for _, n := range notes {
			c, found := byBasis[shotText(n, "basis")]
			frame := int(number(n, "frame"))
			title := c.Title
			at := fmt.Sprintf("Frame %d", frame)
			if !found || title == "" {
				title = "Saved cut"
			}
			if c.FPS > 0 && frame >= 0 {
				at += " · " + comparisonTime(frame, c.FPS)
			}
			add(activityLabel("Finding", shotText(n, "reviewer"), at), title+" · "+shotText(n, "note"), c.ShotID)
		}
	}
	note := "These items cover the whole project. Refresh for updated status."
	if w.labMode() {
		note = "Saved details in this copy. No requests run in the lab."
	} else if w.inspection() {
		note = "Saved details for this project only. Refresh to see status changes in the editor."
	}
	attributes := attrs("id", "open-items")
	if w.showActivity {
		attributes = append(attributes, gosx.Attr("open", "open"))
	}
	return cls("details", "readiness-activity", attributes, el("summary", txt("Review "+countLabel(total, "open item"))), cls("p", "fine", txt(note)), cls("div", "activity-list", attrs("tabindex", "0", "aria-label", "Open project items"), fragment(rows...)))
}
