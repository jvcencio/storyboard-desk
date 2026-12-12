package main

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"m31labs.dev/gosx"
)

// A correction is restricted to one cue on the current, verified recording.
// Keep its identity, provenance and any additional fields from older editors.
func (s *ProjectStore) editCue(ctx context.Context, id string, rev int, v url.Values) (ProjectDocument, error) {
	if !s.lab {
		return nil, fmt.Errorf("cue editing requires a lab project")
	}
	p, e := s.Load(id)
	if e != nil {
		return nil, e
	}
	if documentRevision(p) != rev {
		return nil, ErrRevision
	}
	track, e := soundtrack(p, nil)
	if e != nil || v.Get("track") == "" || shotText(track, "sha256") != v.Get("track") {
		return nil, fmt.Errorf("choose the current soundtrack")
	}
	raw, e := formDocument(v)
	if e != nil {
		return nil, e
	}
	if v.Get("start_seconds") == "" {
		return nil, fmt.Errorf("enter a start time")
	}
	var end *float64
	if v.Get("end_seconds") != "" {
		n := number(raw, "end_seconds")
		end = &n
	}
	correction, e := newSongCue(track, v.Get("label"), number(raw, "start_seconds"), end)
	if e != nil {
		return nil, e
	}
	if end != nil && number(correction, "end_seconds") <= number(correction, "seconds") {
		return nil, fmt.Errorf("cue end must be at least one millisecond after the start")
	}
	if reason := s.checkSource(ctx, id, track, make([]byte, 256<<10)); reason != "" {
		return nil, fmt.Errorf("could not verify the current WAV · %s", reason)
	}
	return s.mutate(id, rev, func(doc ProjectDocument) error {
		if shotText(object(doc, "soundtrack"), "sha256") != v.Get("track") {
			return ErrRevision
		}
		cues := list(doc, "music_cues")
		c := currentCue(cues, v.Get("track"), v.Get("cue"))
		if c == nil {
			return fmt.Errorf("choose a cue on the current soundtrack")
		}
		c["label"], c["seconds"] = correction["label"], correction["seconds"]
		delete(c, "end_seconds")
		if end != nil {
			c["end_seconds"] = correction["end_seconds"]
		}
		sort.SliceStable(cues, func(i, j int) bool { return number(cues[i], "seconds") < number(cues[j], "seconds") })
		doc["music_cues"] = rawValue(cues)
		return nil
	})
}

func currentCue(cues []ProjectDocument, hash, id string) ProjectDocument {
	if id == "" || hash == "" {
		return nil
	}
	var selected ProjectDocument
	for _, c := range cues {
		if shotText(c, "id") == id && shotText(c, "track_sha256") == hash {
			if selected != nil {
				return nil
			}
			selected = c
		}
	}
	return selected
}

func cueTimeText(c ProjectDocument) string {
	times := sectionSeconds(number(c, "seconds"))
	if end := number(c, "end_seconds"); end > number(c, "seconds") {
		times += " – " + sectionSeconds(end)
	}
	return times
}

func (w workspacePage) cueBrowser(cues []ProjectDocument, editable bool) gosx.Node {
	var rows []any
	base := w.href("music", "") + "&cue="
	for _, c := range cues {
		id := shotText(c, "id")
		a := []any{attrs("data-at", fmt.Sprintf("%.3f", number(c, "seconds")))}
		if end := number(c, "end_seconds"); end > number(c, "seconds") {
			a = append(a, attrs("data-until", fmt.Sprintf("%.3f", end)))
		}
		if editable && id != "" && id == w.cueID {
			a = append(a, attrs("aria-current", "true"))
		}
		a = append(a, el("button", attrs("type", "button"), el("time", txt(cueTimeText(c))), el("span", txt(shotText(c, "label")))))
		if editable && id != "" {
			a = append(a, link("Edit", base+url.QueryEscape(id)+"#song-cues", "ready-link"))
		}
		rows = append(rows, el("li", a...))
	}
	return cls("div", "cue-browser", attrs("data-cue-browser", ""),
		el("label", txt("Find a cue"), el("input", attrs("type", "search", "placeholder", "Label or time", "autocomplete", "off"))),
		el("span", attrs("role", "status", "class", "fine"), txt(countLabel(len(cues), "cue")+" · Choose a cue to listen")),
		el("ul", rows...))
}

func (w workspacePage) cueEditor(v songVersion) gosx.Node {
	hash := shotText(v.track, "sha256")
	p := []any{attrs("id", "song-cues")}
	endpoint, heading, submit, label, start, end := "/music-cue", "Add a cue", "Add song cue", "", "0", ""
	if w.cueID != "" || w.submission.Name == "/edit-cue" {
		c := currentCue(v.cues, hash, w.cueID)
		if c == nil || w.submission.Name == "/edit-cue" && w.submission.Result.Values["track"] != hash {
			return cls("section", "cue-editor", attrs("id", "song-cues"), el("p", txt("This cue is unavailable on the current recording.")), link("See current cues", w.href("music", "")+"#song-cues", "button"))
		}
		endpoint, heading, submit, label = "/edit-cue", "Edit cue", "Save cue", shotText(c, "label")
		start = fmt.Sprintf("%.3f", number(c, "seconds"))
		if number(c, "end_seconds") > number(c, "seconds") {
			end = fmt.Sprintf("%.3f", number(c, "end_seconds"))
		}
	}
	f := w.controls(endpoint)
	f = append(f, el("h3", txt(heading)))
	if endpoint == "/edit-cue" {
		f = append(f, hidden("cue", w.cueID), hidden("track", hash))
	}
	timed := func(name, title, value, caption string) gosx.Node {
		return cls("div", "cue-time", w.field(endpoint, title, name, value, "number"), el("button", attrs("type", "button", "data-use-time", name, "hidden", ""), txt(caption)))
	}
	f = append(f, w.field(endpoint, "Cue / lyric label", "label", label, "text"), timed("start_seconds", "Start (seconds)", start, "Set start"), timed("end_seconds", "End · optional", end, "Set end"), button(submit),
		el("button", attrs("type", "button", "hidden", "", "data-listen-draft", ""), txt("Listen to draft")),
		el("div", attrs("role", "status", "class", "fine", "data-listen-notice", "")))
	left := []any{el("form", f...)}
	if endpoint == "/edit-cue" {
		remove := w.controls("/music-cue")
		remove = append(remove, hidden("cue", w.cueID), hidden("remove", "true"), button("Confirm removal"))
		left = append(left, link("Back to new cue", w.href("music", "")+"#song-cues", "ready-link"), el("details", el("summary", txt("Remove cue")), el("p", txt("Remove “"+strings.TrimSpace(label)+"” from the current song?")), el("form", remove...)))
	}
	p = append(p, el("div", left...), w.cueBrowser(v.cues, true))
	return cls("section", "cue-editor", p...)
}
