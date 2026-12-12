package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

// A section belongs to the exact imported audio bytes. Re-importing the same
// WAV can yield another file path, but the set of matching timings is the same.
type songVersion struct {
	track          ProjectDocument
	cues, sections []ProjectDocument
	current        bool
	ordinal        int
}

func songVersions(p ProjectDocument) []songVersion {
	groups := map[string]*songVersion{}
	for _, key := range []string{"music_cues", "music_sections"} {
		for _, item := range list(p, key) {
			h := shotText(item, "track_sha256")
			if h == "" {
				continue
			}
			if groups[h] == nil {
				groups[h] = &songVersion{}
			}
			if key == "music_cues" {
				groups[h].cues = append(groups[h].cues, item)
			} else {
				groups[h].sections = append(groups[h].sections, item)
			}
		}
	}
	var versions []songVersion
	add := func(track ProjectDocument, version int) {
		if track == nil {
			return
		}
		v := songVersion{track: track, ordinal: version, current: version == 0}
		if g := groups[shotText(track, "sha256")]; g != nil {
			v.sections, v.cues = g.sections, g.cues
		}
		versions = append(versions, v)
	}
	add(object(p, "soundtrack"), 0)
	history := list(p, "soundtrack_history")
	for i := len(history) - 1; i >= 0; i-- {
		add(history[i], i+1)
	}
	return versions
}

func (v songVersion) title() string {
	name := shotText(v.track, "original_name")
	if name == "" {
		name = "Unnamed recording"
	}
	if v.current {
		return "Current · " + name
	}
	return fmt.Sprintf("Earlier %d · %s", v.ordinal, name)
}
func (v songVersion) counts() string {
	return countLabel(len(v.cues), "cue") + " · " + countLabel(len(v.sections), "section")
}

// Keep all labels that start together. The audition uses starts only and
// does not modify the original time ranges or attach cues to another take.
func (v songVersion) starts() []audition.Cue {
	labels := map[int64][]string{}
	duration := audition.Millis(number(v.track, "duration_seconds"))
	add := func(item ProjectDocument, key string) {
		at := audition.Millis(number(item, key))
		label := strings.Join(strings.Fields(shotText(item, "label")), " ")
		if at >= 0 && at < duration && label != "" {
			labels[at] = append(labels[at], label)
		}
	}
	for _, s := range v.sections {
		add(s, "start_seconds")
	}
	for _, c := range v.cues {
		add(c, "seconds")
	}
	var cues []audition.Cue
	for _, at := range slices.Sorted(maps.Keys(labels)) {
		cues = append(cues, audition.Cue{At: at, Label: strings.Join(labels[at], " / ")})
	}
	return cues
}

func (v songVersion) markers() string {
	var lines []string
	for _, cue := range v.starts() {
		lines = append(lines, audition.Seconds(cue.At)+" | "+cue.Label)
	}
	return strings.Join(lines, "\n")
}

func (w workspacePage) canAuditionMaster() bool {
	return w.labMode() && !w.shared && !w.inspection() && len(w.shots) > 0 && boolean(w.project, "music_video") && sourceKey(object(w.project, "soundtrack")).valid()
}

func (w workspacePage) auditionLink() string {
	url := pageURL(shotText(w.project, "id"), "audition", "", "")
	if w.canAuditionMaster() {
		url += "&listen=master"
	}
	return url + "#audition"
}

func (w workspacePage) recordingPicker() gosx.Node {
	options := []any{attrs("data-saved-song", "")}
	for _, v := range songVersions(w.project) {
		if !sourceKey(v.track).valid() {
			continue
		}
		src := mediaURL(shotText(w.project, "id"), shotText(v.track, "path"))
		option := attrs("value", src, "data-name", shotText(v.track, "original_name"), "data-markers", v.markers())
		if w.auditionMaster && v.current {
			option = append(option, gosx.Attr("data-audition-master", ""))
		}
		options = append(options, el("option", option, txt(v.title()+" · "+v.counts())))
	}
	if len(options) == 1 {
		return gosx.Fragment()
	}
	use := func(name string) gosx.Node {
		return el("button", attrs("type", "button", "data-use-recording", name), txt("Use as "+name))
	}
	return cls("details", "audition-recordings", el("summary", txt("Use a saved recording")),
		el("p", txt("This replaces the chosen audition slot and loads that recording’s cue and section starts. Saved timings stay unchanged.")),
		cls("div", "audition-actions", el("label", txt("Recording in this project"), el("select", options...)), use("A"), use("B")))
}

func (w workspacePage) recordingHistory(versions []songVersion) gosx.Node {
	body := []any{attrs("id", "recordings"), el("h2", txt("Soundtrack versions"))}
	pid := shotText(w.project, "id")
	if len(versions) == 0 {
		body = append(body, el("p", txt("No saved soundtrack.")))
	}
	for _, v := range versions {
		track := v.track
		parts := []any{el("summary", txt(v.title()+" · "+sectionSeconds(number(track, "duration_seconds"))+" · "+v.counts()))}
		if v.current {
			parts = append(parts, attrs("open", ""))
		}
		if sourceKey(track).valid() {
			parts = append(parts, el("audio", attrs("controls", "controls", "preload", "none", "aria-label", v.title(), "src", mediaURL(pid, shotText(track, "path")))))
		} else {
			parts = append(parts, el("p", txt("Recording path unavailable.")))
		}
		if w.labMode() && !v.current && boolean(w.project, "music_video") && object(w.project, "soundtrack") != nil {
			u := w.href("music", "") + fmt.Sprintf("&switch=%d&revision=%d#song-switch", v.ordinal, documentRevision(w.project))
			parts = append(parts, el("p", link("Preview as current WAV", u, "button secondary")))
		}
		for _, s := range v.sections {
			u := sectionURL(pid, "", w.scene, shotText(s, "id"))
			parts = append(parts, el("p", link(shotText(s, "label"), u, "ready-link"), txt(" · "+sectionTime(s))))
		}
		if len(v.cues) > 0 && (w.labMode() || w.inspection()) {
			parts = append(parts, w.cueBrowser(v.cues, false))
		} else {
			for _, c := range v.cues {
				parts = append(parts, el("p", txt(cueTimeText(c)+" · "+shotText(c, "label"))))
			}
		}
		body = append(body, el("details", parts...))
	}
	if w.inspection() {
		lyrics := shotText(w.project, "lyrics")
		if strings.TrimSpace(lyrics) == "" {
			lyrics = "No lyrics saved."
		}
		body = append(body, el("h3", txt("Saved lyrics")), cls("div", "plan-text", txt(lyrics)))
	}
	return cls("section", "paper recording-history", body...)
}
