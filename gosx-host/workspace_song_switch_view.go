package main

import (
	"fmt"
	"maps"
	"strconv"

	"m31labs.dev/gosx"
)

func (w workspacePage) songSwitchForm(action string, slot int, key, label string) gosx.Node {
	f := w.controls(action)
	f = append(f, hidden("slot", strconv.Itoa(slot)), hidden("switch_key", key), button(label))
	return el("form", f...)
}

func (w workspacePage) undoSongForm() gosx.Node {
	if last := w.lastSong; last != nil {
		return cls("div", "recording-impact", el("strong", txt("Return to "+last.previous+" until the next save.")), w.songSwitchForm("/undo-song", last.slot, last.key, "Undo soundtrack switch"))
	}
	return gosx.Fragment()
}

func (w workspacePage) switchPreview(versions []songVersion) gosx.Node {
	back := link("Keep current WAV", w.href("music", "")+"#recordings", "ready-link")
	unavailable := func() gosx.Node {
		return cls("section", "paper", attrs("id", "song-switch"), el("p", txt("The recording list changed or the song is unavailable. Open a fresh preview.")), back)
	}
	slot, e := strconv.Atoi(w.switchSong)
	if e != nil || slot < 1 || w.switchRevision != w.formScope().Revision || !boolean(w.project, "music_video") || len(versions) < 2 || !versions[0].current {
		return unavailable()
	}
	next := songVersion{}
	for _, v := range versions[1:] {
		if v.ordinal == slot {
			next = v
			break
		}
	}
	now := versions[0]
	if next.track == nil || !sourceKey(next.track).valid() || !sourceKey(now.track).valid() {
		return unavailable()
	}
	card := func(label string, v songVersion) gosx.Node {
		candidate := maps.Clone(w.project)
		candidate["soundtrack"] = rawValue(v.track)
		schedule := measureSongSchedule(candidate)
		timing := musicTiming(candidate)
		runtime := "Picture and song end together"
		if n := number(timing, "unallocated_seconds"); n > 0 {
			runtime = "Song continues " + sectionSeconds(n) + " past the picture"
		}
		if n := number(timing, "overrun_seconds"); n > 0 {
			runtime = "Picture continues " + sectionSeconds(n) + " past the song"
		}
		src := mediaURL(shotText(candidate, "id"), shotText(v.track, "path"))
		return el("article", cls("p", "eyebrow", txt(label)), el("h3", txt(shotText(v.track, "original_name"))),
			el("audio", attrs("controls", "controls", "preload", "metadata", "src", src, "aria-label", v.title())),
			el("strong", txt(sectionSeconds(schedule.duration)+" · "+v.counts())),
			el("p", txt(scheduleSummary(schedule))), el("p", txt(runtime)),
			el("p", txt("Selected clips cover "+sectionSeconds(number(timing, "covered_seconds"))+" of this song.")))
	}
	delta := roundSeconds(number(next.track, "duration_seconds") - number(now.track, "duration_seconds"))
	difference := "The recordings have the same length."
	if delta > 0 {
		difference = "The proposed recording is " + sectionSeconds(delta) + " longer."
	}
	if delta < 0 {
		difference = "The proposed recording is " + sectionSeconds(-delta) + " shorter."
	}
	if sourceKey(now.track).checksum == sourceKey(next.track).checksum {
		difference = "These paths have the same saved fingerprint and share their timings."
	}
	return cls("section", "paper", attrs("id", "song-switch"),
		cls("p", "eyebrow", txt("Preview only · revision "+w.switchRevision)),
		el("h2", txt("Switch the current soundtrack")),
		el("p", txt(difference+" Each recording keeps its own cues and sections. The shot lengths, selected takes and lyrics stay as saved.")),
		cls("div", "song-switch-cards", card("Current", now), card(fmt.Sprintf("Proposed · earlier %d", next.ordinal), next)),
		el("p", txt("Switching verifies both WAVs and moves the current one to Soundtrack versions. No audio is copied or deleted. You can undo the switch until the next save.")),
		cls("div", "move-confirm", w.songSwitchForm("/switch-song", slot, songSwitchKey(w.project, slot), "Use this saved WAV"), back))
}
