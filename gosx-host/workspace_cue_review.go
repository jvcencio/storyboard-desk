package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
)

type cueAddition struct {
	audition.Cue
	Existing string
}

type cuePreview struct {
	rows  []cueAddition
	count int
	key   string
}

// Keep song time independent of the audition offset. Preserve an existing
// marker (including a saved range) or section at the same millisecond.
func planCues(p ProjectDocument, rev int, hash, raw string) (cuePreview, error) {
	var plan cuePreview
	if documentRevision(p) != rev {
		return plan, ErrRevision
	}
	track, e := soundtrack(p, nil)
	if e != nil || hash == "" || hash != shotText(track, "sha256") || !sourceKey(track).valid() {
		return plan, fmt.Errorf("Choose the current saved WAV in Song auditions")
	}
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return plan, fmt.Errorf("Use plain UTF-8 timings")
	}
	incoming, e := audition.Parse(strings.ReplaceAll(raw, "\r\n", "\n"), audition.Millis(number(track, "duration_seconds")))
	if e != nil {
		return plan, e
	}
	if len(incoming) == 0 {
		return plan, fmt.Errorf("Enter at least one cue")
	}
	existing := map[int64]string{}
	for _, group := range []struct{ key, time, kind string }{{"music_sections", "start_seconds", "Section"}, {"music_cues", "seconds", "Cue"}} {
		for _, c := range list(p, group.key) {
			if shotText(c, "track_sha256") == hash {
				existing[audition.Millis(number(c, group.time))] = group.kind + " · " + shotText(c, "label")
			}
		}
	}
	for i, c := range incoming {
		keep := existing[c.At]
		if keep == "" {
			if utf8.RuneCountInString(c.Label) > 100 {
				return cuePreview{}, fmt.Errorf("Shorten cue %d to 100 characters or fewer", i+1)
			}
			plan.count++
		}
		plan.rows = append(plan.rows, cueAddition{c, keep})
	}
	plan.key = fmt.Sprintf("%x", sha256.Sum256(rawValue([]any{shotText(p, "id"), rev, hash, plan.rows})))
	return plan, nil
}

func addReviewedCues(p ProjectDocument, rev int, v url.Values) error {
	plan, e := planCues(p, rev, v.Get("track"), v.Get("timings"))
	if e != nil {
		return e
	}
	if plan.key != v.Get("review") || plan.count == 0 {
		return fmt.Errorf("Review new timings before adding cues")
	}
	selected := map[string]bool{}
	for _, key := range v["include"] {
		selected[key] = true
	}
	if len(selected) == 0 {
		return fmt.Errorf("Choose at least one new cue")
	}
	track := object(p, "soundtrack")
	cues := list(p, "music_cues")
	for _, row := range plan.rows {
		key := strconv.FormatInt(row.At, 10)
		if row.Existing != "" || !selected[key] {
			continue
		}
		delete(selected, key)
		cue, e := newSongCue(track, row.Label, float64(row.At)/1000, nil)
		if e != nil {
			return e
		}
		cues = append(cues, cue)
	}
	if len(selected) > 0 {
		return fmt.Errorf("Choose only new cues shown in the review")
	}
	sort.SliceStable(cues, func(i, j int) bool { return number(cues[i], "seconds") < number(cues[j], "seconds") })
	p["music_cues"] = rawValue(cues)
	return nil
}

// Only this explicit lab action receives cue text. No audio or filenames
// from the audition slots are submitted. Check the saved WAV before adding.
func (h *workspaceHandler) reviewSongCues(rw http.ResponseWriter, r *http.Request) {
	if !h.store.lab {
		http.NotFound(rw, r)
		return
	}
	v := r.PostForm
	id := v.Get("project")
	p, e := h.store.Load(id)
	if e != nil {
		http.NotFound(rw, r)
		return
	}
	rev, e := strconv.Atoi(v.Get("revision"))
	if e == nil {
		_, e = planCues(p, rev, v.Get("track"), v.Get("timings"))
	}
	if e == nil && r.URL.Path == "/add-cues" {
		if reason := h.store.checkSource(r.Context(), id, object(p, "soundtrack"), make([]byte, 256<<10)); reason != "" {
			e = fmt.Errorf("Could not verify the current WAV · %s", reason)
		} else {
			_, e = h.store.mutate(id, rev, func(doc ProjectDocument) error { return addReviewedCues(doc, rev, v) })
		}
		if e == nil {
			http.Redirect(rw, r, pageURL(id, "episode", "", "")+"#episode", http.StatusSeeOther)
			return
		}
	}
	r.URL.RawQuery = url.Values{"project": {id}, "view": {"music"}}.Encode()
	sub := action.View{Name: "/review-cues", Status: 200, Result: action.Result{Values: submittedValues(formValues(v))}}
	if e != nil {
		sub.Status = 400
		if errors.Is(e, ErrRevision) {
			sub.Status = 409
		}
		sub.Result.Message = e.Error()
	}
	h.render(rw, r, sub.Status, sub)
}

func (w workspacePage) cueReview() gosx.Node {
	v := w.submission.Result.Values
	rev, e := strconv.Atoi(v["revision"])
	plan, err := planCues(w.project, rev, v["track"], v["timings"])
	items := []any{attrs("id", "cue-review"), el("h2", txt("Review song cues"))}
	if e != nil || err != nil || w.submission.Status != 200 {
		items = append(items, el("p", txt("Nothing was added. Return to your audition tab to check the timings. If the board changed, download its CSV and reopen it against the current WAV.")),
			el("label", txt("Submitted timings"), el("textarea", attrs("rows", "7", "readonly", "readonly"), txt(v["timings"]))))
		return cls("section", "paper cue-review", items...)
	}
	track := object(w.project, "soundtrack")
	items = append(items, el("h3", txt(shotText(track, "original_name")+" · "+countLabel(plan.count, "new cue")+" · "+strconv.Itoa(len(plan.rows)-plan.count)+" skipped")),
		el("p", txt("Only new cue times and labels will be added to this lab board. Existing cues and sections keep their timing. Shot positions use the full song from zero.")))
	var shots []audition.Shot
	clock := 0.
	for _, s := range w.shots {
		start := clock
		clock += number(s, "duration")
		shots = append(shots, audition.Shot{Start: audition.Millis(start), End: audition.Millis(clock), Title: shotText(s, "title")})
	}
	var rows []any
	for _, r := range plan.rows {
		css := "cue-new"
		state := el("label", el("input", attrs("type", "checkbox", "checked", "checked", "name", "include", "value", strconv.FormatInt(r.At, 10), "aria-label", "Add "+r.Label+" at "+audition.Seconds(r.At)+" seconds")), txt("Add"))
		label := []any{txt(r.Label)}
		if r.Existing != "" {
			state, css = txt("Skip"), "cue-skip"
			label = append(label, cls("div", "fine", txt("Keep "+r.Existing)))
		}
		rows = append(rows, cls("li", css, el("span", txt(audition.Seconds(r.At)+" s")), el("strong", label...), el("span", txt(audition.Position(shots, r.At))), el("span", state)))
	}
	list := el("ol", attrs("aria-label", "Proposed cue additions", "tabindex", "0"), fragment(rows...))
	if plan.count > 0 {
		items = append(items, el("form", attrs("method", "post", "action", "/add-cues", "data-cue-batch", ""), hidden("csrf", w.csrf), hidden("project", shotText(w.project, "id")),
			hidden("revision", v["revision"]), hidden("review", plan.key), hidden("track", v["track"]), hidden("timings", v["timings"]),
			list, cls("div", "button-row",
				el("button", attrs("type", "submit"), txt("Add "+countLabel(plan.count, "cue")+" to this lab board")),
				el("button", attrs("class", "button secondary", "type", "button", "data-choose-cues", "all", "hidden", ""), txt("Select all")),
				el("button", attrs("class", "button secondary", "type", "button", "data-choose-cues", "none", "hidden", ""), txt("Clear selection")))))
	} else {
		items = append(items, list)
	}
	items = append(items, cls("p", "fine", txt("Close this tab to leave the board unchanged. The original audition stays open.")))
	return cls("section", "paper cue-review", items...)
}
