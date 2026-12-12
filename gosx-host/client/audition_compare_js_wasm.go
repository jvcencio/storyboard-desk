//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func cueDifference(ms int64) string {
	switch {
	case ms == 0:
		return "Together"
	case ms < 0:
		return "B " + audition.Seconds(-ms) + " s earlier"
	default:
		return "B " + audition.Seconds(ms) + " s later"
	}
}

func (d *songDesk) bindComparison() {
	root := query(d.root, "[data-compare-cues]")
	if len(d.takes) != 2 || !root.Truthy() {
		d.refreshComparison = func() {}
		return
	}
	a, b := d.takes[0], d.takes[1]
	duplicate := query(d.root, "[data-same-recording]")
	doc := root.Get("ownerDocument")
	help, result := query(root, "[data-compare-help]"), query(root, "[data-compare-result]")
	anchor, which := query(root, "[data-anchor-cue]"), query(root, "[data-adjust-take]")
	report, rows := query(root, "[data-alignment-preview]"), query(root, "[data-align-rows]")
	apply, undo := query(root, "[data-align-takes]"), query(root, "[data-undo-alignment]")
	download := query(root, "[data-compare-download]")
	editor := query(root, "[data-manual-pairs]")
	pickers := query(editor, "[data-pair-selectors]")
	pickA, pickB := query(editor, "[data-pair-a]"), query(editor, "[data-pair-b]")
	pairButton, removePair := query(editor, "[data-pair-add]"), query(editor, "[data-pair-remove]")
	pairStatus := query(editor, "[data-pair-status]")
	type snapshot struct {
		source, raw     string
		start, duration int64
	}
	state := func() [2]snapshot {
		return [2]snapshot{{a.source, a.raw, a.offset, a.duration}, {b.source, b.raw, b.offset, b.duration}}
	}
	type change struct {
		take           *songTake
		start, picture int64
		after          [2]snapshot
	}
	var prior *change
	var pairs []audition.CuePair
	var manual []audition.CuePair
	var matching audition.Comparison
	rebuild := true
	var target *songTake
	var start, position int64
	var prepared [2]snapshot
	var previous audition.CuePair
	if attr(d.root, "data-example-start") == "songs" {
		previous.A.Label = "Chorus"
	}
	// Waveform moves and their undo are order-preserving. Carry manual
	// matches by cue index, including repeated labels. Arbitrary text edits
	// and file swaps still invalidate manual pairs.
	d.retimePairs = func(t *songTake, raw string) {
		if len(manual) == 0 {
			return
		}
		index := 0
		if t == b {
			index = 1
		}
		if prepared[index].raw != t.raw || prepared[index].source != t.source {
			return
		}
		next, err := audition.Parse(raw, t.duration)
		if err != nil || len(next) != len(t.cues) {
			return
		}
		changes := make(map[audition.Cue]audition.Cue, len(next))
		for i, c := range t.cues {
			if next[i].Label != c.Label {
				return
			}
			changes[c] = next[i]
		}
		update := func(pair *audition.CuePair) {
			c := &pair.A
			if index == 1 {
				c = &pair.B
			}
			if replacement, ok := changes[*c]; ok {
				*c = replacement
			}
		}
		for i := range manual {
			update(&manual[i])
		}
		update(&previous)
		prepared[index].raw = raw
		rebuild = true
	}
	type deltaRow struct {
		active  bool
		columns [4][2]string
	}
	type labelRow struct {
		index int
		label string
	}
	var shown []deltaRow
	var labels []labelRow
	positionText := func(ms int64) string {
		idx := audition.Locate(d.shots, ms)
		if idx < 0 || idx >= len(d.shots) {
			return audition.Position(d.shots, ms)
		}
		return fmt.Sprintf("Shot %03d +%s s", (idx+1)*10, audition.Seconds(ms-d.shots[idx].Start))
	}
	preview := func() {
		if result.Get("hidden").Bool() {
			return
		}
		i := anchor.Get("selectedIndex").Int()
		if i < 0 || i >= len(pairs) {
			return
		}
		pair := pairs[i]
		previous = pair
		moveB := which.Get("value").String() == "B"
		nextA, nextB := pair.Align(a.offset, b.offset, moveB)
		target, start = a, nextA
		if moveB {
			target, start = b, nextB
		}
		position = pair.A.At - nextA
		valid := start >= 0 && start < target.duration
		apply.Set("disabled", !valid || target.offset == start)
		setText(apply, "Apply to "+target.name)
		together := 0
		lines := make([]deltaRow, 0, len(pairs)+1)
		add := func(key bool, cols [4][2]string) {
			lines = append(lines, deltaRow{key, cols})
		}
		render := func(_ int, item deltaRow) js.Value {
			row := doc.Call("createElement", "div")
			if item.active {
				row.Call("setAttribute", "data-anchor", "")
			}
			for _, cell := range item.columns {
				span := doc.Call("createElement", "span")
				setText(span, cell[0])
				if cell[1] != "" {
					small := doc.Call("createElement", "small")
					setText(small, cell[1])
					span.Call("appendChild", small)
				}
				row.Call("appendChild", span)
			}
			return row
		}
		add(false, [4][2]string{{"Matched cue"}, {"Take A now"}, {"Take B now"}, {"Difference"}})
		for j, p := range pairs {
			later := ""
			if valid {
				delta := p.Delta(nextA, nextB)
				if delta == 0 {
					together++
				}
				if start != target.offset {
					later = "After · " + cueDifference(delta)
				}
			}
			name := [2]string{p.A.Label}
			if matching.Manual[p] {
				name = [2]string{"A · " + p.A.Label, "B · " + p.B.Label + " · manual"}
			}
			add(i == j, [4][2]string{name, {"A · " + audition.Seconds(p.A.At) + " s", positionText(p.A.At - a.offset)}, {"B · " + audition.Seconds(p.B.At) + " s", positionText(p.B.At - b.offset)}, {cueDifference(p.Delta(a.offset, b.offset)), later}})
		}
		updateCueRows(rows, &shown, lines, render)
		if active := query(rows, "[data-anchor]"); active.Truthy() {
			top := active.Call("getBoundingClientRect").Get("top").Float() - rows.Call("getBoundingClientRect").Get("top").Float()
			rows.Set("scrollTop", rows.Get("scrollTop").Float()+top-rows.Get("clientHeight").Float()/2)
		}
		if !valid {
			setText(report, "That match needs a picture start outside take "+target.name+". Try adjusting the other take or choose another cue.")
			return
		}
		coverage := target.duration - start - d.shots[len(d.shots)-1].End
		fit := "covers the whole board"
		if coverage < 0 {
			fit = "ends " + audition.Seconds(-coverage) + " s before the board ends"
		}
		verb := "would start"
		if start == target.offset {
			verb = "starts"
		}
		setText(report, fmt.Sprintf("Picture %s at %s s in %s. %s · %d of %d pairs together. Take %s %s.", verb, audition.Seconds(start), target.name, positionText(position), together, len(pairs), target.name, fit))
	}
	clearRows := func() {
		hideDownload(download)
		result.Set("hidden", true)
		setText(rows, "")
		setText(anchor, "")
		pairs, labels, shown = nil, nil, nil
	}
	refreshPicks := func(js.Value) {
		pairButton.Set("disabled", pickA.Get("selectedIndex").Int() < 1 || pickB.Get("selectedIndex").Int() < 1)
	}
	var optionsA, optionsB []audition.Cue
	choices := func(input js.Value, prior *[]audition.Cue, cues []audition.Cue) {
		choices := append([]audition.Cue{{At: -1}}, cues...)
		updateCueRows(input, prior, choices, func(i int, c audition.Cue) js.Value {
			opt := doc.Call("createElement", "option")
			if i == 0 {
				setText(opt, "Choose a cue")
			} else {
				setText(opt, audition.Seconds(c.At)+" s · "+c.Label)
			}
			opt.Set("value", strconv.FormatInt(c.At, 10))
			return opt
		})
		input.Set("selectedIndex", 0)
	}
	showPairs := func() {
		available := len(matching.FreeA) > 0 && len(matching.FreeB) > 0
		editor.Set("hidden", !available && len(manual) == 0)
		pickers.Set("hidden", !available)
		removePair.Set("hidden", len(manual) == 0)
		if available {
			choices(pickA, &optionsA, matching.FreeA)
			choices(pickB, &optionsB, matching.FreeB)
			refreshPicks(js.Undefined())
		} else if len(optionsA) > 0 {
			setText(pickA, "")
			setText(pickB, "")
			optionsA, optionsB = nil, nil
		}
		note := ""
		if n := len(manual); n > 0 {
			last := manual[n-1]
			note = fmt.Sprintf("Paired by hand · %d. Last pair · A %s s and B %s s.", n, audition.Seconds(last.A.At), audition.Seconds(last.B.At))
		}
		setText(pairStatus, note)
	}
	refreshSession := d.bindSession(func() []audition.CuePair { return manual }, func(s audition.Session) {
		d.stopRehearsal()
		for i, t := range d.takes {
			t.player.Call("pause")
			data := []audition.TakeState{s.A, s.B}[i]
			t.raw, t.offset = data.Timings, data.Start
			t.cues, _ = audition.Parse(t.raw, t.duration)
			t.measure(d.shots[len(d.shots)-1].End)
		}
		prior, manual = nil, s.Manual
		previous = audition.CuePair{}
		prepared = state()
		rebuild = true
		d.timings.Set("value", d.active.raw)
		d.applyOffset(d.active.offset, d.picture)
	})
	d.refreshComparison = func() {
		duplicate.Set("hidden", a.fingerprint == "" || a.fingerprint != b.fingerprint)
		now := state()
		if len(manual) > 0 {
			for i, track := range now {
				if prepared[i].source != track.source || prepared[i].raw != track.raw {
					manual = nil
					break
				}
			}
		}
		refreshSession()
		if prior != nil && prior.after != now {
			prior = nil
		}
		undo.Set("hidden", prior == nil)
		if !root.Get("open").Bool() {
			matching = audition.Comparison{}
			showPairs()
			rebuild = true
			if pairs != nil {
				clearRows()
			}
			return
		}
		// Async fingerprint results do not change cue matches.
		// Keep a partially chosen manual pair even before the first match.
		if !rebuild && prepared == now {
			return
		}
		prepared = now
		rebuild = false
		left, e := audition.Parse(a.raw, a.duration)
		right, f := audition.Parse(b.raw, b.duration)
		if e != nil || f != nil || len(left) == 0 || len(right) == 0 {
			matching = audition.Comparison{}
			manual = nil
			showPairs()
			clearRows()
			setText(help, "Choose two recordings and add cues on each side. Match unique names automatically or choose two moments by hand.")
			return
		}
		matching = audition.Compare(left, right, manual)
		pairs = matching.Pairs
		showPairs()
		n := len(pairs)
		setText(help, fmt.Sprintf("%d matched · %d unpaired in A · %d unpaired in B. Automatic matches use labels that appear once in each take.", n, len(left)-n, len(right)-n))
		if n == 0 {
			clearRows()
			return
		}
		nextLabels := make([]labelRow, n)
		selected := 0
		for i, p := range pairs {
			name := p.A.Label
			if matching.Manual[p] {
				name = fmt.Sprintf("A %s s · %s ↔ B %s s · %s", audition.Seconds(p.A.At), p.A.Label, audition.Seconds(p.B.At), p.B.Label)
			}
			nextLabels[i] = labelRow{i, name}
			if previous == p || (!matching.Manual[p] && previous.A.Label == p.A.Label) {
				selected = i
			}
		}
		updateCueRows(anchor, &labels, nextLabels, func(i int, label labelRow) js.Value {
			item := doc.Call("createElement", "option")
			item.Set("value", strconv.Itoa(i))
			setText(item, label.label)
			return item
		})
		anchor.Set("selectedIndex", selected)
		hideDownload(download)
		csv := audition.ComparisonCSV(a.file, b.file, a.offset, b.offset, pairs, d.shots)
		offerDownload(download, js.Global().Get("Blob").New([]any{csv}, map[string]any{"type": "text/csv;charset=utf-8"}), "cue-comparison.csv")
		result.Set("hidden", false)
		preview()
	}
	d.on(root, "toggle", func(js.Value) { d.refreshComparison() })
	for _, picker := range []js.Value{pickA, pickB} {
		d.on(picker, "change", refreshPicks)
	}
	d.on(pairButton, "click", func(js.Value) {
		i, j := pickA.Get("selectedIndex").Int()-1, pickB.Get("selectedIndex").Int()-1
		if !root.Get("open").Bool() || state() != prepared || i < 0 || i >= len(matching.FreeA) || j < 0 || j >= len(matching.FreeB) {
			return
		}
		previous = audition.CuePair{A: matching.FreeA[i], B: matching.FreeB[j]}
		manual = append(manual, previous)
		rebuild = true
		d.refreshComparison()
	})
	d.on(removePair, "click", func(js.Value) {
		if !root.Get("open").Bool() || state() != prepared || len(manual) == 0 {
			return
		}
		manual = manual[:len(manual)-1]
		rebuild = true
		d.refreshComparison()
	})
	for _, sel := range []js.Value{which, anchor} {
		d.on(sel, "change", func(js.Value) { preview() })
	}
	set := func(t *songTake, ms, at int64) {
		if d.active == t {
			d.applyOffset(ms, at)
			return
		}
		t.offset = ms
		t.measure(d.shots[len(d.shots)-1].End)
		d.jump(at)
		d.refreshComparison()
	}
	d.on(apply, "click", func(js.Value) {
		if !root.Get("open").Bool() || result.Get("hidden").Bool() || prepared != state() || apply.Get("disabled").Bool() || target == nil {
			return
		}
		d.stopRehearsal()
		entry := &change{take: target, start: target.offset, picture: d.picture}
		set(target, start, position)
		entry.after = state()
		prior = entry
		undo.Set("hidden", false)
	})
	d.on(undo, "click", func(js.Value) {
		if prior == nil || prior.after != state() {
			return
		}
		entry := prior
		prior = nil
		set(entry.take, entry.start, entry.picture)
	})
}
