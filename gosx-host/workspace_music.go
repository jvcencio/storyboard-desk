package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"m31labs.dev/gosx"
)

func formDocument(values url.Values) (ProjectDocument, error) {
	p := ProjectDocument{}
	numeric := []string{"start", "end", "start_seconds", "end_seconds", "part_seconds", "in_seconds", "out_seconds", "duration_seconds", "delta"}
	for k, v := range values {
		if len(v) == 0 {
			continue
		}
		if containsField(numeric, k) {
			if v[0] == "" {
				continue
			}
			n, err := strconv.ParseFloat(v[0], 64)
			if err != nil || !finite(n) {
				return nil, fmt.Errorf("enter a valid finite time")
			}
			p[k] = rawValue(n)
		} else {
			p[k] = rawValue(v[0])
		}
	}
	return p, nil
}
func (h *workspaceHandler) musicCommand(path, id string, rev int, values url.Values) (ProjectDocument, string, error) {
	raw, err := formDocument(values)
	if err != nil {
		return nil, "", err
	}
	sid := values.Get("section")
	switch path {
	case "/music-cue":
		var end *float64
		if values.Get("end_seconds") != "" {
			n := number(raw, "end_seconds")
			end = &n
		}
		p, err := h.store.MusicCue(id, rev, values.Get("label"), number(raw, "start_seconds"), end, values.Get("cue"), values.Get("remove") == "true")
		return p, "", err
	case "/section-save":
		raw["id"] = rawValue(sid)
		p, err := h.store.SaveSection(id, rev, raw)
		return p, "", err
	case "/section-split":
		p, err := h.store.SplitSections(id, rev, number(raw, "start_seconds"), number(raw, "end_seconds"), number(raw, "part_seconds"), values.Get("prefix"), values.Get("kind"))
		return p, "", err
	case "/coverage-add":
		raw["operation"] = rawValue("add")
		p, err := h.store.SectionEdit(id, sid, rev, raw, true)
		return p, "", err
	case "/coverage-edit":
		if values.Get("operation") == "update" {
			raw["exclusive"], raw["include_in_handoff"] = rawValue(values.Get("exclusive") == "true"), rawValue(values.Get("include_in_handoff") == "true")
		}
		p, err := h.store.SectionEdit(id, sid, rev, raw, true)
		return p, "", err
	case "/section-edit":
		p, err := h.store.SectionEdit(id, sid, rev, raw, false)
		return p, "", err
	case "/section-undo":
		p, err := h.store.UndoSection(id, rev)
		return p, "", err
	case "/section-reel":
		rel, err := h.store.ExportReel(id, sid, rev, values.Get("scope"))
		return nil, rel, err
	case "/section-export":
		rel, err := h.store.ExportSection(id, sid, rev, values.Get("include_coverage") == "true")
		return nil, rel, err
	case "/cicada-save":
		p, err := h.store.SaveCicadaScore(id, rev, values.Get("cicada_score"), values.Get("starter"))
		return p, "", err
	case "/cicada-sync":
		p, err := h.store.SyncCicadaScore(id, rev, values.Get("cicada_score"), values.Get("starter_fallback"))
		return p, "", err
	case "/cicada-render":
		p, err := h.store.SynthesizeCicadaSoundtrack(context.Background(), id, rev, values.Get("cicada_score"), values.Get("starter_fallback"))
		return p, "", err
	}
	return nil, "", fmt.Errorf("unknown music operation")
}
func (w workspacePage) sectionSelector(endpoint string, sections []ProjectDocument) gosx.Node {
	options := []any{attrs("name", "section")}
	selected := w.form(endpoint).value("section", "")
	found := false
	for _, s := range sections {
		a := attrs("value", shotText(s, "id"))
		if selected != "" && selected == shotText(s, "id") {
			a = append(a, gosx.Attr("selected", "selected"))
			found = true
		}
		options = append(options, el("option", a, txt(shotText(s, "label")+" · "+sectionTime(s))))
	}
	if selected != "" && !found {
		options = append(options, el("option", attrs("value", selected, "selected", "selected"), txt("Unavailable section")))
	}
	return el("label", txt("Song section"), el("select", options...))
}
func (w workspacePage) music() gosx.Node {
	if w.labMode() && w.submission.Name == "/review-cues" {
		return w.cueReview()
	}
	versions := songVersions(w.project)
	if w.inspection() {
		return w.recordingHistory(versions)
	}
	if w.labMode() && w.switchSong != "" {
		return w.switchPreview(versions)
	}
	track := object(w.project, "soundtrack")
	content := []any{el("h2", txt("Music & lyrics")), el("p", txt("Keep the original PCM WAV as the soundtrack. Footage is reviewed and exported as silent picture."))}
	if w.labMode() {
		content = append(content, attrs("id", "music-editor"), w.undoSongForm())
		content = append(content, link("Compare recordings in Song auditions", w.auditionLink(), "ready-link"))
	}
	if track != nil {
		content = append(content, cls("div", "recording-impact", el("strong", txt("Before changing the song")), el("p", txt(versions[0].title()+" · "+versions[0].counts())), txt("A different WAV becomes the current song. This file and its timings stay with the earlier version. Check the saved lyrics and shot lengths against the new recording.")))
	}
	content = append(content, w.uploadForm("soundtrack"))
	if track != nil {
		timing := musicTiming(w.project)
		if !w.labMode() {
			content = append(content, el("h3", txt(shotText(track, "original_name"))), el("audio", attrs("controls", "controls", "preload", "metadata", "data-soundtrack-player", "true", "src", mediaURL(shotText(w.project, "id"), shotText(track, "path")))), el("p", txt(fmt.Sprintf("Song %.1fs · planned %.1fs · covered %.1fs · gaps %.1fs", number(timing, "track_seconds"), number(timing, "planned_seconds"), number(timing, "covered_seconds"), number(timing, "gap_seconds")))), w.waveformHUD())
		} else {
			content = append(content, el("h3", txt(shotText(track, "original_name"))), el("audio", attrs("controls", "controls", "preload", "metadata", "src", mediaURL(shotText(w.project, "id"), shotText(track, "path")))), el("p", txt(fmt.Sprintf("Song %s · planned %s · covered %s · gaps %s", sectionSeconds(number(timing, "track_seconds")), sectionSeconds(number(timing, "planned_seconds")), sectionSeconds(number(timing, "covered_seconds")), sectionSeconds(number(timing, "gap_seconds"))))))
		}
		if w.labMode() {
			content = append(content, w.cueEditor(versions[0]))
		} else {
			cue := w.controls("/music-cue")
			cue = append(cue, w.field("/music-cue", "Cue / lyric label", "label", "", "text"), w.field("/music-cue", "Song start (seconds)", "start_seconds", "0", "number"), w.field("/music-cue", "Song end · optional", "end_seconds", "", "number"), button("Add song cue"))
			content = append(content, el("h3", txt("Cues on the original song")), el("form", cue...))
			for _, c := range list(w.project, "music_cues") {
				if shotText(c, "track_sha256") != shotText(track, "sha256") {
					continue
				}
				f := w.controls("/music-cue")
				f = append(f, hidden("cue", shotText(c, "id")), hidden("remove", "true"), el("span", txt(fmt.Sprintf("%s · %.3f–%.3fs", shotText(c, "label"), number(c, "seconds"), max(number(c, "seconds"), number(c, "end_seconds"))))), button("Remove cue"))
				content = append(content, el("form", f...))
			}
		}
	}
	f := w.controls("/project")
	f = append(f, hidden("music_video", "true"), w.field("/project", "Exact original lyrics", "lyrics", shotText(w.project, "lyrics"), "textarea"), button("Save lyrics"))
	if !w.labMode() {
		content = append(content, w.cicadaPanel())
	}
	content = append(content, el("form", f...))
	if len(versions) > 1 {
		return gosx.Fragment(cls("section", "paper", content...), w.recordingHistory(versions[1:]))
	}
	return cls("section", "paper", content...)
}
func (w workspacePage) sections() gosx.Node {
	if w.labMode() && w.gapQuery != nil {
		return w.gapPlanner()
	}
	data := ProjectDocument{"music_sections": w.project["music_sections"]}
	prepareCoverage(data)
	sections := list(data, "music_sections")
	content := []any{el("h2", txt("Song sections")), el("p", txt("Coverage holds alternative takes. The rough assembly shows how much of each section is filled in playback order."))}
	if w.inspection() {
		return el("section", append(content, w.sectionNavigator(sections, indexSectionMedia(w.shots)))...)
	}
	if w.labMode() && object(w.project, "soundtrack") != nil {
		content = append(content, measureSongSchedule(w.project).summary(w))
	}
	if !w.labMode() && object(w.project, "soundtrack") != nil {
		content = append(content, w.waveformHUD())
	}
	create := w.scoped("section", "")
	f := append(create.controls("/section-save"), hidden("section", ""))
	f = append(f, create.field("/section-save", "Section label", "label", "", "text"), create.selectField("/section-save", "Musical tag", "kind", "none", musicKinds), create.field("/section-save", "Song start (s)", "start_seconds", "0", "number"), create.field("/section-save", "Song end (s)", "end_seconds", "", "number"), create.field("/section-save", "Section notes", "note", "", "textarea"), button("Create song section"))
	createAttrs := attrs("class", "paper section-create")
	if len(sections) == 0 || create.submission.Name == "/section-save" {
		createAttrs = append(createAttrs, gosx.Attr("open", "open"))
	}
	content = append(content, el("details", createAttrs, el("summary", txt("Add a song section")), el("form", f...)))
	f = w.controls("/section-split")
	f = append(f, w.field("/section-split", "Label prefix", "prefix", "Part", "text"), w.field("/section-split", "Range start", "start_seconds", "0", "number"), w.field("/section-split", "Range end", "end_seconds", "", "number"), w.field("/section-split", "Seconds per portion", "part_seconds", "15", "number"), w.selectField("/section-split", "Initial tag", "kind", "none", musicKinds), button("Create working portions"))
	split := attrs("class", "paper")
	if w.submission.Name == "/section-split" {
		split = append(split, gosx.Attr("open", "open"))
	}
	content = append(content, el("details", split, el("summary", txt("Split a time range into portions")), el("form", f...)))
	undo := w.controls("/section-undo")
	undo = append(undo, hidden("section", w.sectionID), button("Undo last section edit across the song"))
	content = append(content, el("form", undo...))
	content = append(content, w.sectionNavigator(sections, indexSectionMedia(w.shots)))
	return el("section", content...)
}
func sectionTime(s ProjectDocument) string {
	text := fmt.Sprintf("%.3f–%.3f s", number(s, "start_seconds"), number(s, "end_seconds"))
	if tag := shotText(s, "kind"); tag != "" && tag != "none" {
		text += " · " + tag
	}
	return text
}
func (w workspacePage) sectionCard(s ProjectDocument, idx sectionIndex) gosx.Node {
	w = w.scoped("section", shotText(s, "id"))
	sid := shotText(s, "id")
	content := []any{attrs("id", "section-"+sid), el("h2", txt(shotText(s, "label"))), el("p", txt(sectionTime(s)))}
	_, trackErr := soundtrack(w.project, s)
	if trackErr != nil {
		content = append(content, cls("p", "needs-work", txt("This section is from an earlier soundtrack. Its saved ranges are available for reference. Preview and export require the original song.")))
	} else {
		content = append(content, cls("p", "assembly-info", txt(measureAssembly(s, idx.assets).description())))
		if w.labMode() || w.inspection() || w.sectionID != "" {
			content = append(content, w.compactSectionPreview(s, idx))
		} else {
			content = append(content, w.sectionPreview(s))
		}
	}
	if w.inspection() || trackErr != nil {
		if note := shotText(s, "note"); note != "" {
			content = append(content, cls("p", "plan-text", txt(note)))
		}
	} else {
		edit := w.controls("/section-save")
		edit = append(edit, hidden("section", sid), w.field("/section-save", "Label", "label", shotText(s, "label"), "text"), w.selectField("/section-save", "Tag", "kind", shotText(s, "kind"), musicKinds), w.field("/section-save", "Song start", "start_seconds", fmt.Sprint(number(s, "start_seconds")), "number"), w.field("/section-save", "Song end", "end_seconds", fmt.Sprint(number(s, "end_seconds")), "number"), w.field("/section-save", "Story scene for reservations", "story_scene", shotText(s, "story_scene"), "text"), w.field("/section-save", "Section note", "note", shotText(s, "note"), "textarea"), button("Save section"))
		options := attrs("class", "section-timing")
		if w.submission.Name == "/section-save" {
			options = append(options, gosx.Attr("open", "open"))
		}
		content = append(content, el("details", options, el("summary", txt("Section timing & notes")), el("form", edit...)))
	}
	for _, kind := range []string{"coverage", "clips"} {
		heading := "Coverage options"
		if kind == "clips" {
			heading = "Rough assembly"
		}
		ranges := list(s, kind)
		content = append(content, el("h3", txt(fmt.Sprintf("%s · %d", heading, len(ranges)))))
		if len(ranges) == 0 {
			content = append(content, cls("p", "fine", txt("No ranges saved.")))
			continue
		}
		cards := []any{}
		for _, e := range ranges {
			source, aid := shotText(e, "source_shot"), shotText(e, "source_asset")
			ss, a := idx.shots[source], idx.assets([2]string{source, aid})
			c := w
			if ss != nil {
				c.shot = ss
			}
			label := shotText(ss, "title")
			if label == "" {
				label = "Missing source shot"
			}
			if angle := shotText(e, "angle"); angle != "" {
				label += " · " + angle
			}
			card := []any{el("h3", txt(label))}
			if rowLabel, binned := sectionRowLabel(w.project, e); binned {
				card = append(card, cls("p", "error", attrs("role", "alert", "data-binned-warning", "true"),
					txt(fmt.Sprintf("Section %q references binned clip %q. Restore it in Media Library or remove this row before exporting.", shotText(s, "label"), rowLabel))))
			}
			if _, reason := rangeSource(e, idx.assets); reason != "" {
				card = append(card, cls("p", "needs-work", txt(reason)))
			}
			if a != nil {
				card = append(card, link("View source take", w.takeLink(source, aid), "ready-link"), c.assetPreview(a))
			}
			card = append(card, cls("p", "range-time", txt(fmt.Sprintf("Source %.3f–%.3f s", number(e, "in_seconds"), number(e, "out_seconds")))))
			// Earlier coverage may still need to release an exclusive reservation.
			if w.inspection() || (trackErr != nil && kind == "clips") {
				if kind == "coverage" {
					handoff := "Included in handoff"
					if hasFalse(e, "include_in_handoff") {
						handoff = "Excluded from handoff"
					}
					if boolean(e, "exclusive") {
						handoff += " · Reserved"
					}
					if tag := shotText(e, "music_tag"); tag != "" && tag != "none" {
						handoff += " · " + tag
					}
					card = append(card, cls("p", "fine", txt(handoff)))
					if note := shotText(e, "note"); note != "" {
						card = append(card, cls("p", "plan-text", txt(note)))
					}
				}
			} else {
				card = append(card, c.rangeControls(sid, kind, e, a != nil))
			}
			cards = append(cards, cls("article", "paper take-card", card...))
		}
		content = append(content, cls("div", "media-grid section-ranges", cards...))
	}
	if w.inspection() || trackErr != nil {
		return cls("section", "paper", content...)
	}
	reel := w.controls("/section-reel")
	reel = append(reel, hidden("section", sid), w.selectField("/section-reel", "Reel source ranges", "scope", "preferred", []string{"preferred", "coverage", "assembly"}), button("Export silent selects reel MP4"))
	pack := w.controls("/section-export")
	pack = append(pack, hidden("section", sid), w.field("/section-export", "Include full coverage options", "include_coverage", "true", "checkbox"), button("Export editor package ZIP"))
	content = append(content, el("form", reel...), el("form", pack...))
	return cls("section", "paper", content...)
}
func (w workspacePage) rangeControls(section, kind string, e ProjectDocument, exists bool) gosx.Node {
	action, scope := "/coverage-edit", "coverage"
	if kind == "clips" {
		action, scope = "/section-edit", "entry"
	}
	id := shotText(e, "id")
	w = w.scoped(scope, id)
	form := func(operation string) ([]any, workspacePage) {
		c := w.scoped("operation", operation)
		return append(c.controls(action), hidden("section", section), hidden(scope, id), hidden("operation", operation)), c
	}
	remove, r := form("remove")
	remove = append(remove, button("Remove range"))
	if !exists {
		return el("form", remove...)
	}
	move, m := form("move")
	move = append(move, el("button", attrs("name", "delta", "value", "-1"), txt("Earlier")), el("button", attrs("name", "delta", "value", "1"), txt("Later")))
	f, c := form("update")
	f = append(f, c.field(action, "Source in", "in_seconds", fmt.Sprint(number(e, "in_seconds")), "number"), c.field(action, "Source out", "out_seconds", fmt.Sprint(number(e, "out_seconds")), "number"))
	if kind == "coverage" {
		f = append(f, c.selectField(action, "Musical tag", "music_tag", shotText(e, "music_tag"), musicKinds), c.field(action, "Angle", "angle", shotText(e, "angle"), "text"), c.field(action, "Option note", "note", shotText(e, "note"), "textarea"), c.field(action, "Reserve for this section", "exclusive", strconv.FormatBool(boolean(e, "exclusive")), "checkbox"), c.field(action, "Include in handoff", "include_in_handoff", strconv.FormatBool(!hasFalse(e, "include_in_handoff")), "checkbox"))
	}
	f = append(f, button("Save source option"))
	options := attrs("class", "range-controls")
	if c.submission.Name == action || m.submission.Name == action || r.submission.Name == action {
		options = append(options, gosx.Attr("open", "open"))
	}
	return el("details", options, el("summary", txt("Edit range or order")), el("form", f...), el("form", move...), el("form", remove...))
}
func hasFalse(p ProjectDocument, k string) bool { _, ok := p[k]; return ok && !boolean(p, k) }
func (w workspacePage) collectForm(a ProjectDocument) gosx.Node {
	var current []ProjectDocument
	for _, s := range list(w.project, "music_sections") {
		if _, err := soundtrack(w.project, s); err == nil {
			current = append(current, s)
		}
	}
	if len(current) == 0 && w.submission.Name != "/coverage-add" && w.submission.Name != "/section-edit" {
		return link("Set up sections for the current song", w.href("sections", shotText(w.shot, "id")), "ready-link")
	}
	f := w.controls("/coverage-add")
	f = append(f, hidden("source_shot", shotText(w.shot, "id")), hidden("source_asset", shotText(a, "id")), hidden("duration_seconds", fmt.Sprint(number(a, "duration_seconds"))), w.sectionSelector("/coverage-add", current), w.field("/coverage-add", "Preferred source in", "in_seconds", fmt.Sprint(number(a, "in_seconds")), "number"), w.field("/coverage-add", "Preferred source out", "out_seconds", fmt.Sprint(rangeEnd(a)), "number"), button("Collect in coverage bin"))
	assembly := w.controls("/section-edit")
	assembly = append(assembly, hidden("operation", "add"), hidden("source_shot", shotText(w.shot, "id")), hidden("source_asset", shotText(a, "id")), hidden("duration_seconds", fmt.Sprint(number(a, "duration_seconds"))), hidden("position", "end"), w.sectionSelector("/section-edit", current), w.field("/section-edit", "Source in", "in_seconds", fmt.Sprint(number(a, "in_seconds")), "number"), w.field("/section-edit", "Source out", "out_seconds", fmt.Sprint(rangeEnd(a)), "number"), button("Append to rough assembly"))
	return w.takeDetails("/coverage-add", "Collect for a song section", el("form", f...), el("form", assembly...))
}
