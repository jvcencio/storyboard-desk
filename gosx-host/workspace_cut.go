package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

// A rolling edit changes one internal boundary in the full sequence. Clip
// source points, music markers, shot identities and the pair's end stay fixed.
type cutPair struct {
	index          int
	left, right    ProjectDocument
	start, at, end float64
}

func boundaryAfter(rows []ProjectDocument, sid string) (cutPair, error) {
	var start float64
	for i, s := range rows {
		duration := number(s, "duration")
		if shotText(s, "id") == sid {
			if i+1 >= len(rows) {
				break
			}
			next := rows[i+1]
			if duration < 1 || number(next, "duration") < 1 {
				return cutPair{}, fmt.Errorf("Set both shot lengths first.")
			}
			return cutPair{i, s, next, start, start + duration, start + duration + number(next, "duration")}, nil
		}
		start += duration
	}
	return cutPair{}, fmt.Errorf("Choose a shot followed by another shot.")
}

func (p cutPair) limits() (int64, int64) {
	// Only show positions on the millisecond grid that satisfy both bounds.
	return int64(math.Ceil(1000*max(p.start+1, p.end-60) - 1e-7)), int64(math.Floor(1000*min(p.start+60, p.end-1) + 1e-7))
}

func (p cutPair) key() string {
	return fmt.Sprintf("%x", sha256.Sum256(rawValue([]any{p.index, p.start, p.left, p.right})))
}

func cutTime(raw string) (int64, error) {
	n, e := strconv.ParseFloat(raw, 64)
	if e != nil || !finite(n) || n < 0 || n > float64(60*maxShots) || math.Abs(n-roundSeconds(n)) > 1e-9 {
		return 0, fmt.Errorf("Enter the cut in seconds with up to three decimal places.")
	}
	return audition.Millis(n), nil
}

func (p cutPair) adjust(ms int64) error {
	low, high := p.limits()
	if ms < low || ms > high {
		return fmt.Errorf("Keep both shots between 1 and 60 seconds.")
	}
	if ms == audition.Millis(p.at) {
		return fmt.Errorf("The cut is already at this time.")
	}
	// Remove floating-point noise around exact milliseconds. Preserve legacy
	// submillisecond outer boundaries instead of rounding each duration.
	clean := func(n float64) float64 {
		if math.Abs(n-roundSeconds(n)) < 1e-10 {
			return roundSeconds(n)
		}
		return n
	}
	at := float64(ms) / 1000
	a, b := clean(at-p.start), clean(p.end-at)
	if a < 1 || b < 1 || a > 60 || b > 60 || math.Abs(p.start+a+b-p.end) > 1e-9 {
		return fmt.Errorf("Unable to keep the total length unchanged.")
	}
	p.left["duration"] = rawValue(a)
	p.right["duration"] = rawValue(b)
	return nil
}

type cutUndo struct {
	revision    int
	shot, key   string
	left, right json.RawMessage
}

func (h *workspaceHandler) previousCut(pid, sid string, rev int) *cutUndo {
	h.takeUndoMu.Lock()
	defer h.takeUndoMu.Unlock()
	saved := h.cutEdits[pid]
	if saved != nil && saved.shot == sid && saved.revision == rev {
		return saved
	}
	return nil
}

func (h *workspaceHandler) changeCut(pid, sid string, rev int, v url.Values, undo bool) (ProjectDocument, error) {
	if !h.store.lab || h.store.inspect {
		return nil, fmt.Errorf("A cut adjustment requires a temporary lab.")
	}
	var pending *cutUndo
	var restore *cutUndo
	if undo {
		restore = h.previousCut(pid, sid, rev)
	}
	updated, e := h.store.mutate(pid, rev, func(doc ProjectDocument) error {
		rows, err := documentShots(doc)
		if err != nil {
			return err
		}
		p, err := boundaryAfter(rows, sid)
		if err != nil {
			return err
		}
		if p.key() != v.Get("boundary") {
			return ErrRevision
		}
		if undo {
			if restore == nil || restore.key != v.Get("boundary") {
				return ErrRevision
			}
			p.left["duration"], p.right["duration"] = restore.left, restore.right
		} else {
			ms, e := cutTime(v.Get("at"))
			if e != nil {
				return e
			}
			pending = &cutUndo{revision: rev + 1, shot: sid, left: p.left["duration"], right: p.right["duration"]}
			if e = p.adjust(ms); e != nil {
				return e
			}
		}
		stripDerivedShots(rows)
		if pending != nil {
			pending.key = p.key()
		}
		doc["shots"] = rawValue(rows)
		return validateCoverageReservations(doc)
	})
	if e != nil {
		return nil, e
	}
	h.takeUndoMu.Lock()
	defer h.takeUndoMu.Unlock()
	if h.cutEdits == nil {
		h.cutEdits = map[string]*cutUndo{}
	}
	if last := h.cutEdits[pid]; last == nil || last.revision <= rev {
		if pending == nil {
			delete(h.cutEdits, pid)
		} else {
			h.cutEdits[pid] = pending
		}
	}
	return updated, nil
}

func (w workspacePage) cutView() gosx.Node {
	pid, sid := shotText(w.project, "id"), shotText(w.shot, "id")
	rev := strconv.Itoa(documentRevision(w.project))
	back := link("Back to board", w.href("board", sid)+"#active-shot", "ready-link")
	body := []any{attrs("id", "adjust-cut"), cls("div", "readiness-head", el("h2", txt("Adjust the cut")), back)}
	wrap := func() gosx.Node { return cls("section", "paper cut-tool", body...) }
	p, e := boundaryAfter(w.shots, sid)
	if e != nil {
		body = append(body, el("p", txt(e.Error())))
		return wrap()
	}
	low, high := p.limits()
	key := p.key()
	post := func(route, label, at string) gosx.Node {
		return el("form", attrs("method", "post", "action", route, "class", "move-confirm"), hidden("csrf", w.csrf), hidden("project", pid), hidden("shot", sid), hidden("revision", rev), hidden("boundary", key), hidden("at", at), hidden("view", "cut"), hidden("scene_filter", w.scene), button(label))
	}
	if undo := w.lastCut; undo != nil && undo.key == key {
		body = append(body, cls("div", "take-undo", el("div", el("strong", txt("Cut saved at "+sectionSeconds(p.at))), cls("span", "fine", txt("Undo until the next save on this board."))), post("/undo-cut", "Undo cut", "")))
	}
	body = append(body, el("p", txt(fmt.Sprintf("The pair runs from %s to %s in the full sequence. Later shots stay in place. Clip in and out points stay unchanged.", sectionSeconds(p.start), sectionSeconds(p.end)))))
	if w.scene != "" && (shotText(p.left, "scene") != w.scene || shotText(p.right, "scene") != w.scene) {
		body = append(body, cls("p", "needs-work", txt("This cut crosses the scene filter. Check both shots before applying.")))
	}
	var preview ProjectDocument
	var next cutPair
	current := audition.Millis(p.at)
	at := current
	var problem error
	if w.cutAt != "" {
		at, problem = cutTime(w.cutAt)
		if w.cutRevision != rev {
			problem = fmt.Errorf("This board changed. Preview the cut again.")
		}
		if problem == nil {
			preview = cloneDocument(w.project)
			rows := list(preview, "shots")
			next, problem = boundaryAfter(rows, sid)
			if problem == nil {
				problem = next.adjust(at)
			}
			if problem == nil {
				stripDerivedShots(rows)
				preview["shots"] = rawValue(rows)
				problem = validateCoverageReservations(preview)
			}
		}
	}
	changed := w.cutAt != "" && problem == nil
	if !changed {
		next = p
		at = current
	}
	card := func(n int, old, new ProjectDocument) gosx.Node {
		label := fmt.Sprintf("%03d · %s", n*10, activityLabel(shotText(old, "scene"), shotText(old, "title")))
		timing := sectionSeconds(number(old, "duration"))
		if changed {
			timing += " → " + sectionSeconds(number(new, "duration"))
		}
		note := "No clip selected"
		if clip := selectedAsset(old, "clip"); clip != nil {
			note = pairTakeNote(w.project, libraryTake{new, clip}, true)
		}
		return cls("article", "cut-shot", w.cardArt(old, pid, w.href("library", shotText(old, "id"))+"#takes", label), el("div", el("h3", txt(label)), el("strong", txt(timing)), cls("p", "fine", txt(note))))
	}
	body = append(body, cls("div", "cut-pair", card(p.index+1, p.left, next.left), card(p.index+2, p.right, next.right)))
	if low >= high {
		body = append(body, el("p", txt("Both shot lengths are at their limits. No other cut fits here.")))
		return wrap()
	}
	if problem != nil {
		body = append(body, cls("p", "error", txt(problem.Error())))
	}
	seconds := audition.Seconds
	if changed {
		body = append(body, w.rehearseCut(p, current, at), cls("div", "cut-preview", cls("p", "move-summary", txt(fmt.Sprintf("Preview only · %s → %s s · Total unchanged · Revision %s", seconds(current), seconds(at), rev))), compareImpact(w.project, preview).details(),
			cls("div", "move-confirm", post("/adjust-cut", "Apply cut", seconds(at)), link("Change time", w.href("cut", sid)+"#adjust-cut", "ready-link"))))
		return wrap()
	}
	base := func() []any {
		return []any{attrs("method", "get", "action", "/#adjust-cut"), hidden("project", pid), hidden("view", "cut"), hidden("shot", sid), hidden("scene", w.scene), hidden("revision", rev)}
	}
	input := append(base(), el("label", txt("Cut at · sequence seconds"), el("input", attrs("name", "at", "type", "number", "min", seconds(low), "max", seconds(high), "step", "0.001", "required", "", "value", seconds(at)))), button("Preview cut"))
	body = append(body, cls("div", "cut-controls", el("form", input...), cls("span", "fine", txt("Allowed range · "+seconds(low)+"–"+seconds(high)+" s"))))
	if boolean(w.project, "music_video") {
		if versions := songVersions(w.project); len(versions) > 0 && versions[0].current {
			var marks []any
			for _, cue := range versions[0].starts() {
				if cue.At < low || cue.At > high || cue.At == current {
					continue
				}
				marks = append(marks, el("option", attrs("value", seconds(cue.At)), txt(seconds(cue.At)+" s · "+cue.Label)))
			}
			if len(marks) > 0 {
				options := append([]any{attrs("name", "at")}, marks...)
				pick := append(base(), el("label", txt("Current song cues and sections"), el("select", options...)), button("Preview at cue"))
				body = append(body, cls("div", "cut-controls", el("form", pick...)))
			}
		}
	}
	return wrap()
}

func (w workspacePage) rehearseCut(p cutPair, before, after int64) gosx.Node {
	// Both auditions cover the exact same excerpt. The switch occurs at
	// each candidate boundary, including when a song starts partway through a scene.
	start := max(audition.Millis(p.start), min(before, after)-1500)
	end := min(audition.Millis(p.end), max(before, after)+1500)
	label := "Silent timing preview"
	audio := gosx.Fragment()
	if boolean(w.project, "music_video") {
		track := object(w.project, "soundtrack")
		length := audition.Millis(number(track, "duration_seconds"))
		if length > max(before, after) && sourceKey(track).valid() {
			end = min(end, length)
			label = "Current song · " + shotText(track, "original_name")
			audio = el("audio", attrs("preload", "none", "src", mediaURL(shotText(w.project, "id"), shotText(track, "path"))))
		} else if track != nil {
			label = "Silent timing preview · The current song does not cover both cuts"
		}
	}
	seconds := audition.Seconds
	return cls("div", "rehearse-cut", attrs("hidden", "", "data-cut-player", "", "data-start", seconds(start), "data-end", seconds(end), "data-first", strconv.Itoa((p.index+1)*10)),
		audio, cls("p", "fine", txt(label+" · Watch the highlighted shot from "+seconds(start)+" to "+seconds(end)+" s.")),
		cls("div", "pair-controls",
			el("button", attrs("type", "button", "data-cut-time", seconds(before), "aria-pressed", "false"), txt("Play saved cut")),
			el("button", attrs("type", "button", "data-cut-time", seconds(after), "aria-pressed", "true"), txt("Play proposed cut")),
			el("button", attrs("type", "button", "data-cut-stop", "", "disabled", ""), txt("Stop")),
			el("input", attrs("type", "range", "min", seconds(start), "max", seconds(end), "step", "0.001", "value", seconds(start), "aria-label", "Scrub the cut")),
			el("output", attrs("aria-live", "off"))),
		cls("span", "fine", attrs("role", "status", "data-cut-note", "")))
}
