package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

// Compute the destination against the full sequence and stable IDs, never
// the filtered card order. The same edit runs inside the revision guard.
func relocateShot(shot, target, side string) func(ProjectDocument) error {
	return func(p ProjectDocument) error {
		if shot == target || (side != "before" && side != "after") {
			return fmt.Errorf("choose another shot and a position")
		}
		rows, err := documentShots(p)
		if err != nil {
			return err
		}
		from, to := -1, -1
		for i, s := range rows {
			switch shotText(s, "id") {
			case shot:
				from = i
			case target:
				to = i
			}
		}
		if from < 0 || to < 0 {
			return fmt.Errorf("choose two shots on this board")
		}
		if to > from {
			to--
		}
		if side == "after" {
			to++
		}
		if from == to {
			return fmt.Errorf("this shot is already in that position")
		}
		moving := rows[from]
		rows = slices.Delete(rows, from, from+1)
		rows = slices.Insert(rows, to, moving)
		stripDerivedShots(rows)
		p["shots"] = rawValue(rows)
		return nil
	}
}

type shotPosition struct {
	index int
	start float64
	title string
}

func orderPositions(rows []ProjectDocument) map[string]shotPosition {
	pos := make(map[string]shotPosition, len(rows))
	start := 0.0
	for i, s := range rows {
		pos[shotText(s, "id")] = shotPosition{i, start, activityLabel(shotText(s, "scene"), shotText(s, "title"))}
		start += number(s, "duration")
	}
	return pos
}

func (p shotPosition) label() string { return fmt.Sprintf("%03d · %s", (p.index+1)*10, p.title) }

func (w workspacePage) orderView() gosx.Node {
	id, sid := shotText(w.project, "id"), shotText(w.shot, "id")
	before := orderPositions(w.shots)
	source := before[sid]
	cancel := link("Back to board", w.href("board", sid)+"#active-shot", "ready-link")
	body := []any{attrs("id", "move-shot"), cls("p", "eyebrow", txt("Move shot · full sequence")), cls("div", "readiness-head", el("h2", txt(source.label())), cancel)}
	if len(w.shots) < 2 {
		return cls("section", "paper", append(body, el("p", txt("Add another shot before moving this one.")))...)
	}
	after := cloneDocument(w.project)
	err := relocateShot(sid, w.moveTarget, w.moveSide)(after)
	if w.moveTarget == "" || err != nil {
		if w.moveTarget != "" {
			body = append(body, cls("p", "error", txt(err.Error())))
		}
		choices := []any{attrs("name", "target", "required", ""), el("option", attrs("value", ""), txt("Choose another shot"))}
		for _, s := range w.shots {
			key := shotText(s, "id")
			if key != sid {
				choices = append(choices, el("option", attrs("value", key), txt(before[key].label())))
			}
		}
		body = append(body, el("p", txt("Choose where this shot belongs in the full sequence. It keeps its scene, brief and media.")),
			el("form", attrs("method", "get", "action", "/#move-shot", "class", "order-picker"), hidden("project", id), hidden("view", "order"), hidden("scene", w.scene), hidden("shot", sid),
				el("label", txt("Position"), el("select", attrs("name", "side"), el("option", attrs("value", "before"), txt("Before")), el("option", attrs("value", "after"), txt("After")))),
				el("label", txt("Destination"), el("select", choices...)), button("Preview move")))
		return cls("section", "paper", body...)
	}
	rows := list(after, "shots")
	positions := orderPositions(rows)
	dest := positions[sid]
	body = append(body, cls("p", "move-summary", txt(fmt.Sprintf("Shot %03d → %03d · Start %s → %s · Revision %d · Preview only", (source.index+1)*10, (dest.index+1)*10, sectionSeconds(source.start), sectionSeconds(dest.start), documentRevision(w.project)))),
		el("p", txt("Move "+w.moveSide+" "+before[w.moveTarget].label()+".")))
	table := []any{attrs("tabindex", "0", "aria-label", "Proposed sequence"),
		cls("div", "move-row move-header", txt("New"), el("span", txt("Scene and shot")), el("span", txt("Was")), el("span", txt("Start")))}
	lo, hi := min(source.index, dest.index), max(source.index, dest.index)
	for _, s := range rows[max(0, lo-1):min(len(rows), hi+2)] {
		key := shotText(s, "id")
		old, next := before[key], positions[key]
		class := "move-row"
		if key == sid {
			class += " moved-shot"
		}
		start := sectionSeconds(next.start)
		if old.start != next.start {
			start = timingNumber(old.start) + " → " + start
		}
		table = append(table, cls("div", class, el("strong", txt(fmt.Sprintf("%03d", (next.index+1)*10))), el("span", txt(next.title)), el("span", txt(fmt.Sprintf("%03d", (old.index+1)*10))), el("span", txt(start))))
	}
	body = append(body, cls("div", "move-table", table...), compareImpact(w.project, after).details())
	body = append(body, el("form", attrs("method", "post", "action", "/move-to", "class", "move-confirm"),
		hidden("csrf", w.csrf), hidden("view", "board"), hidden("project", id), hidden("shot", sid), hidden("target", w.moveTarget), hidden("side", w.moveSide), hidden("revision", strconv.Itoa(documentRevision(w.project))),
		button("Apply move"), link("Change destination", w.href("order", sid)+"#move-shot", "ready-link")))
	return cls("section", "paper move-preview", body...)
}

func movedCues(p ProjectDocument, before, next []ProjectDocument) []string {
	if !boolean(p, "music_video") {
		return nil
	}
	versions := songVersions(p)
	if len(versions) == 0 || !versions[0].current {
		return nil
	}
	timings := func(rows []ProjectDocument) []audition.Shot {
		shots := make([]audition.Shot, len(rows))
		var at float64
		for i, s := range rows {
			at += number(s, "duration")
			shots[i].End = audition.Millis(at)
		}
		return shots
	}
	a, b := timings(before), timings(next)
	var changes []string
	where := func(rows []ProjectDocument, i int) (string, string) {
		if i < 0 || i >= len(rows) {
			return "", "After picture"
		}
		return shotText(rows[i], "id"), fmt.Sprintf("%03d %s", 10*(i+1), shotText(rows[i], "title"))
	}
	for _, c := range versions[0].starts() {
		oldID, old := where(before, audition.Locate(a, c.At))
		newID, now := where(next, audition.Locate(b, c.At))
		if oldID != newID {
			changes = append(changes, fmt.Sprintf("%s s · %s · %s → %s", audition.Seconds(c.At), c.Label, old, now))
		}
	}
	return changes
}
