package main

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

func (h *workspaceHandler) planningCommand(r *http.Request, id string, rev int) error {
	p, err := h.store.Planning()
	if err != nil {
		return err
	}
	v := r.PostForm
	spec, ok := choosePlanner(v.Get("planner"))
	if !ok {
		return fmt.Errorf("choose Claude or OpenAI for this request")
	}
	if r.URL.Path != "/planning-check" {
		if err = p.recoverProject(id); err != nil {
			return err
		}
	}
	switch r.URL.Path {
	case "/planning-check":
		if _, err = h.store.Load(id); err != nil {
			return err
		}
		return p.check(r.Context(), spec)
	case "/planning-budget":
		return h.store.setPlanningAllowance(id, v.Get("amount"))
	case "/planning-note":
		return h.store.addPlanningNote(id, v.Get("note"), v.Get("source"), v.Get("question"), rev)
	case "/planning-decide":
		return h.store.adoptPlanningNote(id, v.Get("note_id"), rev)
	case "/planning-send":
		return p.submit(spec, id, v.Get("token"), v.Get("kind"), v.Get("prompt"), rev, v.Get("confirm") == "true")
	case "/planning-apply":
		return h.store.acceptPlanning(id, v.Get("task"), rev, v["item"], v.Get("reconciled") == "true")
	case "/planning-stop":
		return p.stop(id, v.Get("task"), false)
	case "/planning-reconcile":
		return p.stop(id, v.Get("task"), true)
	}
	return fmt.Errorf("unknown planning action")
}
func (h *workspaceHandler) planningEvents(w http.ResponseWriter, r *http.Request) {
	id, task := r.URL.Query().Get("project"), r.URL.Query().Get("task")
	if !projectIDPattern.MatchString(id) || !preparedJobID.MatchString(task) {
		http.NotFound(w, r)
		return
	}
	p, err := h.store.Planning()
	if err != nil {
		http.Error(w, "Planning unavailable", 503)
		return
	}
	p.mu.Lock()
	worker, active := p.active[id+"/"+task]
	p.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, ": waiting\n\n")
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if active {
		select {
		case <-worker.done:
		case <-r.Context().Done():
			return
		}
	}
	fmt.Fprint(w, "event: settled\ndata: done\n\n")
}

func (w workspacePage) songKickoff() gosx.Node {
	f := w.form("/create")
	return cls("section", "paper plan-kickoff", el("h2", txt("Start a song")), el("form", f.attributes(), hidden("csrf", w.csrf), hidden("view", "planning"), hidden("start", "planning"), hidden("aspect", "16:9"),
		f.field("Song title", "title", "", "text"), f.field("Starting idea", "brief", "", "textarea"),
		el("details", el("summary", txt("Add lyrics")), f.field("Lyrics", "lyrics", "", "textarea")), button("Open song planning")))
}
func planTime(at string) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return at
	}
	return t.Local().Format("Jan 2 · 3:04 PM")
}
func (w workspacePage) planForm(f FormView, children ...any) gosx.Node {
	controls := append(f.controls(), hidden("planner", w.backend.Name))
	return el("form", append(controls, children...)...)
}
func planCheck(kind, name, value, label string) gosx.Node {
	return cls("label", "plan-choice", el("input", attrs("type", kind, "name", name, "value", value)), el("span", txt(label)))
}
func (w workspacePage) planningWorkspace() gosx.Node {
	if w.planningError != "" {
		return cls("section", "paper", el("h2", txt("Song planning")), el("p", attrs("class", "error", "role", "alert"), txt(w.planningError)))
	}
	if w.labMode() {
		return cls("section", "planning-desk", attrs("aria-label", "Song planning"),
			cls("div", "plan-main", w.planningNotes(), w.planningActivity()),
			cls("aside", "plan-aside", attrs("aria-label", "Song context"), w.planningDirection(), w.planningQuestions()))
	}
	return cls("section", "planning-desk", attrs("aria-label", "Song planning"),
		cls("div", "plan-main", w.planningCompose(), w.planningActivity(), w.planningNotes()),
		cls("aside", "plan-aside", attrs("aria-label", "Song context"), w.planningDirection(), w.planningQuestions(), w.planningSettings()))
}
func (w workspacePage) planningCompose() gosx.Node {
	f := w.form("/planning-send")
	state := w.planning
	held := state.committed()
	var pending bool
	for _, j := range state.Jobs {
		if activePlanningStatus(j.Status) || j.Status == "unknown" {
			pending = true
		}
	}
	spec := w.backend
	action := []any{attrs("type", "submit", "class", "button primary"), txt("Send to " + spec.Label)}
	var notice gosx.Node
	switch {
	case pending:
		notice = link("See the current task", "#planning-activity", "plan-link")
	case !w.planningVerified:
		notice = link("Check your "+spec.Label+" connection", "#planning-settings", "plan-link")
	case state.Allowance-held < spec.WritingReserve:
		notice = link("Set a planning allowance", "#planning-settings", "plan-link")
	}
	if pending || !w.planningVerified || state.Allowance-held < spec.WritingReserve {
		action = append(action, attrs("disabled", "disabled"))
	}
	task := planningTasks[0]
	if len(state.Decisions) > 0 {
		task = "Develop treatment"
	}
	if state.currentDirection("Develop treatment").Title != "" {
		task = "Outline shots"
	}
	preview, _ := planningContext(w.project, w.planning, "", "")
	form := w.planForm(f, hidden("token", f.value("token", w.planningToken)),
		f.selectField("Task", "kind", task, planningTasks),
		f.field("What would you like to develop?", "prompt", "", "textarea"),
		el("details", el("summary", txt("Song context sent with this request")), el("pre", txt(jsonText(preview)))),
		cls("p", "fine", txt(fmt.Sprintf("%s · %s. Writing reserves $%.2f. Reference research reserves $%.2f and allows one web search.", spec.Name, spec.Model, float64(spec.WritingReserve)/1e6, float64(spec.SearchReserve)/1e6))),
		planCheck("checkbox", "confirm", "true", "Authorize this paid planning request"),
		cls("div", "button-row", el("button", action...), notice))
	providers := []any{attrs("aria-label", "Planning provider")}
	for _, choice := range []plannerSpec{claudeSpec, openAISpec} {
		current := "false"
		if spec == choice {
			current = "true"
		}
		providers = append(providers, el("a", attrs("href", w.href("planning", "")+"&planner="+choice.Name+"#planning-compose", "aria-current", current), txt(choice.Label)))
	}
	return cls("section", "paper plan-composer", attrs("id", "planning-compose"), cls("nav", "plan-providers", providers...), el("h2", txt("Ask "+spec.Label)), form)
}
func (w workspacePage) planningSettings() gosx.Node {
	status := "Connection unchecked"
	if w.planningVerified {
		status = "Connection verified"
	}
	budget := w.form("/planning-budget")
	amount := fmt.Sprintf("%.2f", float64(w.planning.Allowance)/1e6)
	if w.planning.Allowance == 0 {
		amount = "5.00"
	}
	name := w.backend.Label
	return cls("section", "paper", attrs("id", "planning-settings"), el("h2", txt(name+" & allowance")), cls("p", "plan-state", txt(status)),
		w.planForm(w.form("/planning-check"), button("Check "+name+" connection")),
		el("details", el("summary", txt("Add a key on Mac")), el("p", txt("Run Set Up "+name+" Key.command and paste your "+w.backend.Name+" API key at the hidden prompt. Then check the connection here. The check requests model access and sends no song data."))),
		cls("p", "plan-balance", txt(money(w.planning.committed())+" of "+money(w.planning.Allowance))), cls("p", "fine", txt("Estimated usage and open reservations for this song.")),
		w.planForm(budget, budget.field("Planning allowance (USD)", "amount", amount, "number"), button("Save allowance")))
}
func (w workspacePage) planningDirection() gosx.Node {
	items := []any{attrs("id", "planning-direction"), el("h2", txt("Accepted direction"))}
	for _, d := range w.planning.currentDecisions() {
		origin := link("View original proposal", "#task-"+d.Task, "plan-link")
		if d.Note != "" {
			origin = link("View creator note", "#note-"+d.Note, "plan-link")
		}
		items = append(items, el("h3", txt(d.Title)), cls("p", "plan-text", txt(d.Text)), origin)
	}
	if len(items) == 2 {
		items = append(items, el("p", txt("Choose a creator note or a proposed concept to guide this song.")))
	}
	return cls("section", "paper plan-direction", items...)
}
func (w workspacePage) planningQuestions() gosx.Node {
	items := []any{attrs("id", "planning-questions"), el("h2", txt("Open questions"))}
	for _, input := range []struct{ key, label, view string }{{"lyrics", "Add lyrics when you have them", "music"}, {"brief", "Add the song’s starting idea", "direction"}} {
		if strings.TrimSpace(shotText(w.project, input.key)) == "" {
			items = append(items, el("p", link(input.label, w.href(input.view, ""), "plan-link")))
		}
	}
	open := w.planning.openQuestions()
	for _, id := range questionKeys(w.planning) {
		f := w.scoped("question", id).form("/planning-note")
		items = append(items, el("details", el("summary", txt(open[id])), w.planForm(f, hidden("question", id), f.field("Your answer", "note", "", "textarea"), button("Save answer"))))
	}
	if len(items) == 2 {
		items = append(items, el("p", txt("No open questions.")))
	}
	return cls("section", "paper", items...)
}
func (w workspacePage) planningNotes() gosx.Node {
	f := w.scoped("question", "").form("/planning-note")
	items := []any{attrs("id", "planning-notes"), el("h2", txt("Creator notes")), w.planForm(f, hidden("question", ""), f.field("Idea, constraint or handoff", "note", "", "textarea"), f.field("Source (optional)", "source", "", "text"), button("Save note"))}
	for _, n := range slices.Backward(w.planning.Notes) {
		by := txt("You")
		if sourceURL(n.Source) {
			by = link("Source", n.Source, "plan-link")
		} else if n.Source != "" {
			by = txt(n.Source)
		}
		var question gosx.Node
		if n.Question != "" {
			task, idx, _ := strings.Cut(n.Question, "/")
			i, err := strconv.Atoi(idx)
			j, e := w.planning.job(task)
			if err == nil && e == nil && j.Output != nil && i >= 0 && i < len(j.Output.Questions) {
				question = link(j.Output.Questions[i], "#task-"+task, "plan-link")
			}
		}
		action := w.planForm(w.form("/planning-decide"), hidden("note_id", n.ID), button("Use as direction"))
		if w.planning.currentDirection(planningTasks[0]).Note == n.ID {
			action = cls("p", "plan-state", txt("Current direction"))
		}
		items = append(items, cls("article", "plan-entry", attrs("id", "note-"+n.ID), cls("p", "fine", by, txt(" · "+planTime(n.At))), question, cls("p", "plan-text", txt(n.Text)), action))
	}
	return cls("section", "paper", items...)
}

var planningLabels = map[string]string{"queued": "Queued", "running": "Working", "stopping": "Stopping", "cancelled": "Cancelled", "stopped": "Stopped", "unknown": "Check provider activity", "reconciled": "Reconciled", "review": "Ready for review", "failed": "Incomplete", "rejected": "Request declined"}

func (w workspacePage) planningActivity() gosx.Node {
	items := []any{attrs("id", "planning-activity"), el("h2", txt("Conversation & proposals"))}
	if len(w.planning.Jobs) == 0 {
		items = append(items, el("p", txt("Your requests and replies will appear here.")))
	}
	for _, j := range slices.Backward(w.planning.Jobs) {
		items = append(items, w.planningTask(j))
	}
	return cls("section", "paper", items...)
}
func (w workspacePage) planningTask(j planningJob) gosx.Node {
	status := planningLabels[j.Status]
	if j.Status == "review" && len(j.Applied) > 0 {
		status = "Selections saved"
	}
	items := []any{attrs("id", "task-"+j.ID), cls("div", "plan-task-head", el("h3", txt(j.Kind)), cls("span", "plan-state", txt(status))),
		cls("p", "fine", txt("You · "+planTime(j.Created))), cls("p", "plan-text", txt(j.Prompt))}
	if activePlanningStatus(j.Status) {
		q := url.Values{"project": {j.Project}, "task": {j.ID}}
		items = append(items, el("p", attrs("data-planning-events", "/planning-events?"+q.Encode(), "role", "status"), txt("You can work on another song while this task runs.")), link("Refresh task", w.href("planning", "")+"#planning-activity", "plan-link"))
		if j.Status != "stopping" {
			items = append(items, w.planForm(w.form("/planning-stop"), hidden("task", j.ID), button("Stop task")))
		}
	}
	if j.Message != "" {
		items = append(items, el("p", txt(j.Message)))
	}
	if j.Status == "unknown" {
		items = append(items, el("p", txt("The reservation is held. Review this request in your "+j.Provider+" usage history.")), w.planForm(w.form("/planning-reconcile"), hidden("task", j.ID), button("I checked provider activity")))
	}
	if o := j.Output; o != nil {
		from, _ := choosePlanner(j.Provider)
		items = append(items, cls("p", "fine", txt(from.Label+" · "+planTime(j.Completed))), planningReply(*o))
		for _, s := range o.Sources {
			var quote gosx.Node
			if s.Excerpt != "" {
				quote = el("blockquote", txt(s.Excerpt))
			}
			items = append(items, el("details", el("summary", txt(s.Title)), link(s.Title, s.URL, "plan-link"), el("p", txt("Retrieved "+planTime(s.Retrieved))), quote, el("p", txt(s.Finding))))
		}
		if len(o.Options)+len(o.Shots) > 0 {
			items = append(items, w.planningReview(j))
		}
		if len(o.Questions) > 0 {
			q := []any{el("summary", txt("Questions raised in this task"))}
			for _, v := range o.Questions {
				q = append(q, el("p", txt(v)))
			}
			items = append(items, el("details", q...))
		}
	}
	receipt := fmt.Sprintf("%s · %s · input revision %d · reservation %s", j.Provider, j.Model, j.Revision, money(j.Reserved))
	if j.Usage != nil {
		receipt += fmt.Sprintf("\n%d input tokens, %d output tokens, %d searches. Estimated charge %s.", j.Usage.Input, j.Usage.Output, j.Usage.Searches, money(j.Usage.Estimate))
	} else if j.Status == "cancelled" || j.Status == "rejected" {
		receipt += "\nReservation released."
	} else {
		receipt += "\nFinal usage unavailable. Reservation held."
	}
	if j.RequestID != "" {
		receipt += "\nRequest " + j.RequestID
	}
	if j.MessageID != "" {
		receipt += "\nMessage " + j.MessageID
	}
	items = append(items, el("details", el("summary", txt("Task receipt")), cls("p", "plan-text", txt(receipt))))
	return cls("article", "plan-task", items...)
}
func planningReply(out planningOutput) gosx.Node {
	if len(out.Citations) == 0 {
		return cls("p", "plan-text plan-reply", txt(out.Reply))
	}
	content := []rune(out.Reply)
	citations := slices.Clone(out.Citations)
	slices.SortStableFunc(citations, func(a, b planningCitation) int { return cmp.Compare(a.Start, b.Start) })
	var nodes []any
	position := 0
	for _, c := range citations {
		if !sourceURL(c.URL) || c.Start < 0 || c.End < c.Start || c.End > len(content) {
			continue
		}
		if c.Start >= position {
			nodes = append(nodes, txt(string(content[position:c.Start])))
			span := string(content[c.Start:c.End])
			if !strings.Contains(span, c.URL) {
				nodes = append(nodes, txt(span))
			}
		}
		nodes = append(nodes, txt(" "), link(c.Title, c.URL, "plan-link"))
		position = max(position, c.End)
	}
	nodes = append(nodes, txt(string(content[position:])))
	return cls("p", "plan-text plan-reply", nodes...)
}

func (w workspacePage) planningReview(j planningJob) gosx.Node {
	f := w.scoped("task", j.ID).form("/planning-apply")
	// Reconciliation is against the board displayed now, including after a
	// rejected stale POST. The submitted action cannot silently refresh its basis.
	f.Rejected = nil
	children := []any{hidden("task", j.ID)}
	remaining := 0
	current := w.planning.currentDirection(j.Kind)
	for i, o := range j.Output.Options {
		key := "option-" + strconv.Itoa(i)
		var title gosx.Node
		if current.Task == j.ID && current.Item == key {
			title = el("strong", txt(o.Title+" · current direction"))
		} else {
			title = planCheck("radio", "item", key, o.Title)
			remaining++
		}
		children = append(children, cls("div", "plan-option", title, cls("p", "plan-text", txt(o.Text))))
	}
	stale := j.Revision != documentRevision(w.project)
	for i, s := range j.Output.Shots {
		key := "shot-" + strconv.Itoa(i)
		label := "Add shot · " + s.Title
		if s.Target != "" {
			label = "Update shot · " + s.Title
		}
		if applied := j.Applied[key]; applied != "" {
			children = append(children, el("p", link("On storyboard · "+s.Title, w.href("board", applied), "plan-link")))
			continue
		}
		remaining++
		fields := s.fields()
		var current ProjectDocument
		if s.Target != "" {
			current, _ = findShot(w.project, s.Target)
		}
		parts := []any{planCheck("checkbox", "item", key, label)}
		for _, k := range []string{"title", "scene", "purpose", "action", "camera", "transition"} {
			if value := shotText(fields, k); value != "" {
				label := fieldLabels[k]
				if current != nil {
					parts = append(parts, el("p", el("strong", txt(label)), txt(" · "+shotText(current, k)+" → "+value)))
				} else if k != "title" {
					parts = append(parts, el("p", el("strong", txt(label)), txt(" · "+value)))
				}
			}
		}
		children = append(children, cls("div", "plan-option", parts...))
	}
	if remaining > 0 {
		if stale {
			children = append(children, cls("p", "plan-warning", txt(fmt.Sprintf("This proposal used revision %d. The song is now at revision %d.", j.Revision, documentRevision(w.project)))), planCheck("checkbox", "reconciled", "true", "I reviewed these selections against the current song"))
		}
		children = append(children, button("Apply selected items"))
	}
	return w.planForm(f, children...)
}
