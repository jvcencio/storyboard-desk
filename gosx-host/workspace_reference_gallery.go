package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"m31labs.dev/gosx"
)

const referencePageSize = 12

type referenceQuery struct {
	query, kind, pair, shot string
	page                    int
	manage                  bool
}

func readReferenceQuery(q url.Values) referenceQuery {
	page, _ := strconv.Atoi(q.Get("page"))
	kind := q.Get("type")
	if kind != "Images" && kind != "Notes" {
		kind = "All references"
	}
	return referenceQuery{query: strings.TrimSpace(q.Get("q")), kind: kind, page: max(1, page), pair: q.Get("compare"), shot: q.Get("shot"), manage: q.Get("manage") == "1"}
}

func (f referenceQuery) href(pid, scene string) string {
	q := url.Values{}
	if f.query != "" {
		q.Set("q", f.query)
	}
	if f.kind != "" && f.kind != "All references" {
		q.Set("type", f.kind)
	}
	if f.page > 1 {
		q.Set("page", strconv.Itoa(f.page))
	}
	anchor := "#references"
	if f.pair != "" {
		q.Set("compare", f.pair)
		anchor = "#reference-match"
	}
	return pageURL(pid, "references", f.shot, scene) + "&" + q.Encode() + anchor
}

// External sources stay as text until the user chooses to open one. The
// preview grid only requests local project images, never remote thumbnails.
func referenceSource(raw, class string) gosx.Node {
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.Contains(raw, "\\") {
		return cls("span", "fine", txt("Source link unavailable"))
	}
	return el("a", attrs("href", raw, "class", class, "target", "_blank", "rel", "noopener noreferrer"), txt("Open "+u.Hostname()+" ↗"))
}

type savedReference struct {
	doc   ProjectDocument
	title string
	index int
	image bool
}

func (r savedReference) validImage() bool {
	return r.image && sourceKey(r.doc).valid() && shareablePreview(shotText(r.doc, "path"))
}

func (w workspacePage) referenceGallery() gosx.Node {
	pid, sid := shotText(w.project, "id"), shotText(w.shot, "id")
	f := w.referenceFilter
	refs, notes := list(w.project, "visual_references"), list(w.project, "references")
	var cards []savedReference
	terms := strings.Fields(strings.ToLower(f.query))
	for _, group := range []struct {
		kind string
		rows []ProjectDocument
	}{{"Images", refs}, {"Notes", notes}} {
		if f.kind != "All references" && f.kind != "" && f.kind != group.kind {
			continue
		}
		for i, r := range group.rows {
			title := strings.TrimSpace(shotText(r, "title"))
			if title == "" {
				title = shotText(r, "original_name")
			}
			if title == "" {
				title = fmt.Sprintf("Reference %02d", i+1)
			}
			if len(terms) > 0 {
				text := strings.ToLower(strings.Join([]string{title, shotText(r, "notes"), shotText(r, "url"), shotText(r, "original_name")}, " "))
				ok := true
				for _, term := range terms {
					if !strings.Contains(text, term) {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
			}
			cards = append(cards, savedReference{r, title, i, group.kind == "Images"})
		}
	}
	n := len(cards)
	pages := max(1, (n+referencePageSize-1)/referencePageSize)
	f.page = min(max(1, f.page), pages)
	from := (f.page - 1) * referencePageSize
	cards = cards[from:min(n, from+referencePageSize)]
	heading := []any{el("h2", txt("References")), el("span", txt(countLabel(len(refs), "image")+" · "+countLabel(len(notes), "note")))}
	manage := w.href("references", sid) + "&manage=1"
	if w.labMode() && !w.inspection() {
		heading = append(heading, link("Add or edit references", manage, "button secondary"))
	}
	filter := el("form", attrs("method", "get", "action", "/#references", "class", "reference-search"), hidden("project", pid), hidden("view", "references"), hidden("shot", sid), hidden("scene", w.scene),
		el("label", txt("Find references"), el("input", attrs("name", "q", "type", "search", "value", f.query, "placeholder", "Title, filename, link or notes"))),
		w.selectField("", "Show", "type", f.kind, []string{"All references", "Images", "Notes"}), button("Search"), link("Clear", w.href("references", sid)+"#references", "ready-link"))
	content := []any{attrs("id", "references"), cls("div", "paper", cls("div", "readiness-head", heading...), filter)}
	if f.pair != "" {
		content = append(content, w.compareReference(f, cards))
	}
	if n == 0 {
		msg := "No matches. Try a shorter search or clear the filters."
		if len(refs)+len(notes) == 0 {
			msg = "This project has no saved images or source notes."
		}
		content = append(content, cls("p", "paper", txt(msg)))
		return el("section", content...)
	}
	f.pair = ""
	pager := []any{el("strong", txt(fmt.Sprintf("%d–%d of %d", from+1, from+len(cards), n)))}
	if f.page > 1 {
		prev := f
		prev.page--
		pager = append(pager, link("Previous", prev.href(pid, w.scene), "button secondary"))
	}
	if f.page < pages {
		next := f
		next.page++
		pager = append(pager, link("Next", next.href(pid, w.scene), "button secondary"))
	}
	content = append(content, cls("nav", "library-count", attrs("aria-label", "Reference results"), fragment(pager...)))
	var tiles []any
	for _, r := range cards {
		row := []any{}
		var actions []any
		if r.image {
			if r.validImage() {
				src := mediaURL(pid, shotText(r.doc, "path"))
				row = append(row, el("a", attrs("class", "reference-thumb", "href", src, "target", "_blank", "rel", "noopener", "aria-label", "Open original · "+r.title),
					el("img", attrs("loading", "lazy", "decoding", "async", "alt", r.title, "src", src+"?preview=grid"))))
				pair := f
				pair.pair = referenceKey(w.project, r.index)
				actions = append(actions, link("Compare with a shot", pair.href(pid, w.scene), "ready-link"))
			} else {
				row = append(row, cls("div", "reference-thumb", txt("Image unavailable")))
			}
			if original := shotText(r.doc, "original_name"); original != r.title && original != "" {
				row = append(row, cls("span", "fine", txt(original)))
			}
		} else {
			row = append(row, cls("p", "eyebrow", txt("Source note")))
			actions = append(actions, referenceSource(shotText(r.doc, "url"), "ready-link"))
			if w.labMode() && !w.inspection() {
				actions = append(actions, link("Edit note", manage+"#reference-note-"+strconv.Itoa(r.index), "ready-link"))
			}
		}
		row = append(row, el("h3", txt(r.title)))
		if note := strings.TrimSpace(shotText(r.doc, "notes")); note != "" {
			row = append(row, cls("p", "plan-text", txt(note)))
		}
		if len(actions) > 0 {
			row = append(row, cls("div", "button-row", actions...))
		}
		tiles = append(tiles, cls("article", "paper", row...))
	}
	return el("section", append(content, cls("div", "reference-gallery", tiles...))...)
}

func referenceKey(p ProjectDocument, index int) string {
	return fmt.Sprintf("%d-%d", documentRevision(p), index+1)
}

// Skip large generation snapshots when building the shot picker. Only the
// displayed starter needs its full document.
func comparableStarter(s ProjectDocument) bool {
	id := shotText(s, "selected_keyframe")
	if id == "" {
		return false
	}
	var assets []boardTake
	if jsonv2.Unmarshal(s["assets"], &assets) != nil {
		a := selectedAsset(s, "keyframe")
		assets = []boardTake{{ID: shotText(a, "id"), Kind: shotText(a, "kind"), Path: shotText(a, "path")}}
	}
	for _, a := range assets {
		if a.ID == id && a.BinnedAt == "" {
			return (a.Kind == "" || a.Kind == "keyframe") && (sourceID{path: a.Path}).valid() && shareablePreview(a.Path)
		}
	}
	return false
}

func (w workspacePage) compareReference(f referenceQuery, rows []savedReference) gosx.Node {
	id := shotText(w.project, "id")
	var ref savedReference
	for _, r := range rows {
		if r.validImage() && f.pair == referenceKey(w.project, r.index) {
			ref = r
			break
		}
	}
	closeQuery := f
	closeQuery.pair = ""
	closeLink := link("Close comparison", closeQuery.href(id, w.scene), "ready-link")
	message := func(label string) gosx.Node {
		return cls("section", "paper", attrs("id", "reference-match"), el("p", txt(label)), closeLink)
	}
	if ref.doc == nil {
		return message("This reference is no longer on the current page. Choose it again from the gallery.")
	}
	type starter struct {
		sid, title string
		shot       ProjectDocument
	}
	var shots []starter
	selected := 0
	for i, s := range w.shots {
		if !comparableStarter(s) {
			continue
		}
		sid := shotText(s, "id")
		if sid == f.shot {
			selected = len(shots)
		}
		shots = append(shots, starter{sid, fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title")), s})
	}
	if len(shots) == 0 {
		return message("Choose a starter image on a shot to compare it with this reference.")
	}
	active := shots[selected]
	options := []any{attrs("name", "shot")}
	for i, s := range shots {
		a := attrs("value", s.sid)
		if i == selected {
			a = append(a, gosx.Attr("selected", ""))
		}
		options = append(options, el("option", a, txt(s.title)))
	}
	form := el("form", attrs("method", "get", "action", "/#reference-match", "class", "reference-search"), hidden("project", id), hidden("view", "references"), hidden("scene", w.scene), hidden("compare", f.pair), hidden("type", f.kind), hidden("q", f.query), hidden("page", strconv.Itoa(f.page)),
		el("label", txt("Shot starter · full storyboard"), el("select", options...)), button("Compare"))
	a := comparisonStill{ref.doc, ref.title, mediaURL(id, shotText(ref.doc, "path"))}
	asset := selectedAsset(active.shot, "keyframe")
	b := comparisonStill{asset, active.title, w.takeLink(active.sid, shotText(asset, "id"))}
	return el("div", attrs("id", "reference-match"), form, w.stillPair("Reference and starter", a, b, closeLink, gosx.Fragment()))
}
