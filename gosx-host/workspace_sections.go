package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
	"m31labs.dev/gosx"
)

// The section editor renders inputs for the active section only. Keep stable
// IDs in return links so changing an earlier boundary cannot move the editor.
func sectionURL(project, shot, scene, id string) string {
	return pageURL(project, "sections", shot, scene) + "&section=" + url.QueryEscape(id) + "#section-" + url.PathEscape(id)
}

func sectionReturnID(p ProjectDocument, action string, values url.Values) string {
	if id := values.Get("section"); id != "" {
		return id
	}
	if action == "/section-save" || action == "/section-split" || action == "/plan-sections" {
		label := strings.TrimSpace(values.Get("label"))
		if action == "/plan-sections" {
			label = strings.TrimSpace(values.Get("label0"))
		}
		if action == "/section-split" {
			label = strings.TrimSpace(values.Get("prefix")) + " 01"
		}
		for _, s := range list(p, "music_sections") {
			if _, err := soundtrack(p, s); err == nil && shotText(s, "label") == label {
				return shotText(s, "id")
			}
		}
	}
	return ""
}

type sectionLookup func([2]string) ProjectDocument

type sectionIndex struct {
	shots  map[string]ProjectDocument
	assets sectionLookup
}

type sectionTake struct {
	raw []byte
	doc ProjectDocument
}

// Retain byte ranges in the immutable request snapshot, so the editor can
// use every original field without copying prompt snapshots from other takes.
func sectionTakes(shot ProjectDocument) map[string]sectionTake {
	raw := shot["assets"]
	if len(raw) == 0 {
		return nil
	}
	legacy := func() map[string]sectionTake {
		takes := map[string]sectionTake{}
		for _, a := range list(shot, "assets") {
			takes[shotText(a, "id")] = sectionTake{doc: a}
		}
		return takes
	}
	// For small take lists a single pass is cheaper than scanning the
	// IDs and then reading almost every item for the open section.
	if len(raw) < 4<<10 {
		return legacy()
	}
	dec := jsontext.NewDecoder(bytes.NewBuffer(raw))
	if tok, e := dec.ReadToken(); e != nil || tok.Kind() != '[' {
		return legacy()
	}
	byID := map[string]sectionTake{}
	for dec.PeekKind() != ']' {
		var header struct {
			ID string `json:"id"`
		}
		from := dec.InputOffset()
		if err := jsonv2.UnmarshalDecode(dec, &header); err != nil {
			return legacy()
		}
		data := bytes.TrimLeft(raw[from:dec.InputOffset()], " ,\t\r\n")
		byID[header.ID] = sectionTake{raw: data}
	}
	if _, e := dec.ReadToken(); e != nil || dec.PeekKind() != 0 {
		return legacy()
	}
	return byID
}

// A song range may refer to a placed clip on a different shot, including
// through several levels of placements. Resolve those shots on demand and
// share their decoded takes across all section rows in this request.
func indexSectionMedia(rows []ProjectDocument) sectionIndex {
	shots := make(map[string]ProjectDocument, len(rows))
	for _, s := range rows {
		shots[shotText(s, "id")] = s
	}
	loaded := map[string]map[string]sectionTake{}
	return sectionIndex{shots: shots, assets: func(key [2]string) ProjectDocument {
		sid, aid := key[0], key[1]
		takes, ok := loaded[sid]
		if !ok {
			takes = sectionTakes(shots[sid])
			loaded[sid] = takes
		}
		take := takes[aid]
		if len(take.raw) > 0 {
			if json.Unmarshal(take.raw, &take.doc) != nil {
				return nil
			}
			take.raw = nil
			takes[aid] = take
		}
		return take.doc
	}}
}

// Mirror the source chain used by export without opening any media files.
func rangeSource(row ProjectDocument, assets sectionLookup) (ProjectDocument, string) {
	sid, aid := shotText(row, "source_shot"), shotText(row, "source_asset")
	seen := map[[2]string]bool{}
	for range maxShots {
		key := [2]string{sid, aid}
		asset := assets(key)
		if seen[key] {
			return nil, "Circular source link"
		}
		if asset == nil || shotText(asset, "kind") != "clip" {
			return nil, "Source unavailable"
		}
		if shotText(asset, "binned_at") != "" {
			return nil, "Source in bin"
		}
		if ref := object(asset, "source_ref"); ref != nil {
			seen[key] = true
			sid, aid = shotText(ref, "shot_id"), shotText(ref, "asset_id")
			continue
		}
		if hash := shotText(row, "source_sha256"); hash != "" && hash != shotText(asset, "sha256") {
			return nil, "Source changed"
		}
		if _, e := sectionRange(asset, number(row, "in_seconds"), number(row, "out_seconds"), number(row, "source_duration_seconds")); e != nil {
			return nil, "Check source range"
		}
		return asset, ""
	}
	return nil, "Source link too deep"
}

type assemblyProgress struct {
	covered, gap, over float64
	invalid            int
}

// Unavailable rows still occupy their intended slots. Later footage cannot
// silently move earlier to fill a hole in the middle of a cut.
func measureAssembly(section ProjectDocument, assets sectionLookup) assemblyProgress {
	duration := max(0, number(section, "end_seconds")-number(section, "start_seconds"))
	var p assemblyProgress
	cursor := 0.0
	for _, row := range list(section, "clips") {
		span := max(0, number(row, "out_seconds")-number(row, "in_seconds"))
		if _, reason := rangeSource(row, assets); reason != "" {
			p.invalid++
		} else {
			p.covered += min(span, max(0, duration-cursor))
		}
		cursor += span
	}
	p.gap = roundSeconds(max(0, duration-p.covered))
	p.covered = roundSeconds(p.covered)
	p.over = roundSeconds(max(0, cursor-duration))
	return p
}

func timingNumber(n float64) string {
	// Keep a millisecond when rounding to hundredths would hide a gap.
	return strings.TrimSuffix(fmt.Sprintf("%.3f", roundSeconds(n)), "0")
}

func sectionSeconds(n float64) string { return timingNumber(n) + " s" }

func timingDelta(n float64) string {
	if n > 0 {
		return "+" + sectionSeconds(n)
	}
	return sectionSeconds(n)
}

func (p assemblyProgress) description() string {
	text := sectionSeconds(p.covered) + " in cut"
	if p.gap > 0 {
		text += " · " + sectionSeconds(p.gap) + " gap"
	}
	if p.over > 0 {
		text += " · " + sectionSeconds(p.over) + " past end"
	}
	if p.invalid > 0 {
		text += " · " + countLabel(p.invalid, "unavailable range")
	}
	return text
}

func (w workspacePage) sectionNavigator(sections []ProjectDocument, idx sectionIndex) gosx.Node {
	if len(sections) == 0 {
		if w.inspection() {
			return el("p", txt("No song sections saved."))
		}
		return el("p", txt("Add a section or split a time range to begin collecting footage."))
	}
	active := w.sectionID
	if active == "" {
		active = shotText(sections[0], "id")
		for _, s := range sections {
			if _, err := soundtrack(w.project, s); err == nil {
				active = shotText(s, "id")
				break
			}
		}
	}
	var selected ProjectDocument
	links := []any{attrs("class", "section-picker", "id", "section-index", "aria-label", "Choose song section")}
	for _, section := range sections {
		id := shotText(section, "id")
		a := attrs("href", sectionURL(shotText(w.project, "id"), shotText(w.shot, "id"), w.scene, id))
		if id == active {
			a = append(a, gosx.Attr("aria-current", "page"))
			selected = section
		}
		summary := measureAssembly(section, idx.assets).description()
		if _, err := soundtrack(w.project, section); err != nil {
			summary = "Earlier soundtrack"
		}
		links = append(links, el("a", a, el("strong", txt(shotText(section, "label"))), el("span", txt(summary))))
	}
	table := el("nav", links...)
	if selected == nil {
		return gosx.Fragment(table, cls("p", "error", txt("That section is unavailable. Choose another section.")))
	}
	return gosx.Fragment(table, w.sectionCard(selected, idx), link("Back to section list", "#section-index", "ready-link"))
}
