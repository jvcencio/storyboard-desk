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
	doc := root.Get("ownerDocument")
	help, result := query(root, "[data-compare-help]"), query(root, "[data-compare-result]")
	anchor, which := query(root, "[data-anchor-cue]"), query(root, "[data-adjust-take]")
	report, rows := query(root, "[data-alignment-preview]"), query(root, "[data-align-rows]")
	apply, undo := query(root, "[data-align-takes]"), query(root, "[data-undo-alignment]")
	download := query(root, "[data-compare-download]")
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
	var target *songTake
	var start, position int64
	var prepared [2]snapshot
	var previous string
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
		previous = pair.A.Label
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
			add(i == j, [4][2]string{{p.A.Label}, {"A · " + audition.Seconds(p.A.At) + " s", positionText(p.A.At - a.offset)}, {"B · " + audition.Seconds(p.B.At) + " s", positionText(p.B.At - b.offset)}, {cueDifference(p.Delta(a.offset, b.offset)), later}})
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
	d.refreshComparison = func() {
		if prior != nil && prior.after != state() {
			prior = nil
		}
		undo.Set("hidden", prior == nil)
		if !root.Get("open").Bool() {
			if pairs != nil {
				clearRows()
			}
			return
		}
		if !result.Get("hidden").Bool() && prepared == state() {
			return
		}
		prepared = state()
		left, e := audition.Parse(a.raw, a.duration)
		right, f := audition.Parse(b.raw, b.duration)
		if e != nil || f != nil || len(left) == 0 || len(right) == 0 {
			clearRows()
			setText(help, "Choose two recordings with valid cues. Use the same label in each take for the moments you want to compare.")
			return
		}
		pairs = audition.MatchCues(left, right)
		n := len(pairs)
		setText(help, fmt.Sprintf("%d matched · %d unpaired in A · %d unpaired in B. Each label must appear once per take. Number repeated sections, such as Chorus 1 and Chorus 2.", n, len(left)-n, len(right)-n))
		if n == 0 {
			clearRows()
			return
		}
		nextLabels := make([]labelRow, n)
		selected := 0
		for i, p := range pairs {
			nextLabels[i] = labelRow{i, p.A.Label}
			if previous == p.A.Label {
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
