package main

import (
	"fmt"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

// The episode map always spans the full sequence. Clear any earlier scene
// filter when jumping to another scene, including a return to the same set.
func (w workspacePage) episode() gosx.Node {
	id := shotText(w.project, "id")
	items := []any{attrs("id", "episode"), el("h2", txt("The whole episode"))}
	if notes := shotText(w.project, "episode_notes"); notes != "" {
		items = append(items, cls("p", "plan-text", txt(notes)))
	}
	var jumps, rows []any
	var cues []audition.Cue
	var song int64
	var version songVersion
	if boolean(w.project, "music_video") && !w.shared {
		if versions := songVersions(w.project); len(versions) > 0 && versions[0].current {
			version = versions[0]
			if shotText(version.track, "path") != "" {
				song = audition.Millis(number(version.track, "duration_seconds"))
				cues = version.starts()
			}
		}
	}
	play := func(at int64, label string) gosx.Node {
		return el("button", attrs("type", "button", "class", "episode-cue", "data-play-at", audition.Seconds(at), "aria-label", "Play song at "+audition.Seconds(at)+" seconds · "+label), txt("▶ "+label))
	}
	elapsed := 0.0
	lastScene := ""
	for i, s := range w.shots {
		sid, scene := shotText(s, "id"), shotText(s, "scene")
		numberText := fmt.Sprintf("%03d", (i+1)*10)
		anchor := "episode-" + numberText
		start := elapsed
		elapsed += number(s, "duration")
		from, to := audition.Millis(start), audition.Millis(elapsed)
		if scene != "" && scene != lastScene {
			jumps = append(jumps, link(numberText+" · "+scene, "#"+anchor, "ready-link"))
		}
		lastScene = scene
		title := shotText(s, "title")
		details := []any{cls("p", "eyebrow", txt(activityLabel(scene, timingNumber(start)+"–"+sectionSeconds(elapsed)))), el("h2", txt(title))}
		for _, key := range []string{"purpose", "dialogue", "narration", "sound"} {
			if v := strings.TrimSpace(shotText(s, key)); v != "" {
				if key != "purpose" {
					v = fieldLabels[key] + " · " + v
				}
				details = append(details, cls("p", "plan-text", txt(v)))
			}
		}
		var markers []any
		for len(cues) > 0 && cues[0].At < to {
			c := cues[0]
			cues = cues[1:]
			markers = append(markers, play(c.At, audition.Seconds(c.At)+" s · "+c.Label))
		}
		if len(markers) > 0 {
			details = append(details, cls("div", "episode-cues", markers...))
		}
		links := []any{}
		if from < song {
			links = append(links, play(from, "From shot start"))
		}
		links = append(links, link("Open shot ↗", pageURL(id, "board", sid, "")+"#shot-editor", "ready-link"),
			link("Review from here", pageURL(id, "review", sid, "")+"&start=here#sequence", "ready-link"))
		if w.labMode() && !w.shared && i+1 < len(w.shots) {
			links = append(links, link("Adjust next cut…", pageURL(id, "cut", sid, "")+"#adjust-cut", "ready-link"))
		}
		rows = append(rows, cls("article", "episode-row", attrs("id", anchor, "data-end", audition.Seconds(to), "data-number", numberText),
			cls("span", "shot-number", txt(numberText)), el("div", details...), cls("nav", "episode-links", attrs("aria-label", "Shot "+numberText), fragment(links...))))
	}
	if len(jumps) > 1 {
		items = append(items, cls("nav", "episode-scenes", attrs("aria-label", "Jump to scene"), fragment(jumps...)))
	}
	if song > 0 {
		delta := song - audition.Millis(elapsed)
		fit := "Song and picture have the same length"
		if delta > 0 {
			fit = audition.Seconds(delta) + " s of song after picture"
		}
		if delta < 0 {
			fit = audition.Seconds(-delta) + " s of picture after song"
		}
		items = append(items, cls("div", "episode-track", attrs("data-episode-track", ""),
			el("div", el("strong", txt(version.title())), cls("div", "fine", txt(fit))),
			el("audio", attrs("preload", "none", "controls", "", "aria-label", "Current song", "src", mediaURL(id, shotText(version.track, "path")))),
			el("button", attrs("type", "button", "data-find-current", ""), txt("Find current shot")),
			cls("span", "fine", attrs("data-episode-status", "", "role", "status"), txt("Cue times are measured from the start of the current song."))))
	}
	items = append(items, rows...)
	if len(cues) > 0 {
		rest := []any{el("h3", txt("After picture"))}
		for _, c := range cues {
			rest = append(rest, play(c.At, audition.Seconds(c.At)+" s · "+c.Label))
		}
		items = append(items, cls("div", "episode-cues", rest...))
	}
	return cls("section", "paper episode", items...)
}
