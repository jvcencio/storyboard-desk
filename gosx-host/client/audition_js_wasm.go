//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx/game/host"
)

func mountCueChoices(ctx context.Context, form js.Value) func() {
	scope := newEventScope(ctx)
	add := query(form, "button[type=submit]")
	refresh := func(js.Value) {
		n := form.Call("querySelectorAll", "[name=include]:checked").Length()
		add.Set("disabled", n == 0)
		word := "cues"
		if n == 1 {
			word = "cue"
		}
		setText(add, fmt.Sprintf("Add %d %s to this lab board", n, word))
	}
	each(form, "[data-choose-cues]", func(btn js.Value) {
		btn.Set("hidden", false)
		scope.on(btn, "click", func(js.Value) {
			all := attr(btn, "data-choose-cues") == "all"
			each(form, "[name=include]", func(input js.Value) { input.Set("checked", all) })
			refresh(js.Undefined())
		})
	})
	scope.on(form, "change", refresh)
	refresh(js.Undefined())
	return scope.Dispose
}

type songTake struct {
	name, file, source, raw                 string
	fingerprint                             string
	checking                                bool
	duration, offset                        int64
	slot, player, button, clear, input, fit js.Value
	cues                                    []audition.Cue
	wave                                    takeWave
	barPlan                                 barInputs
}

func (t *songTake) reset() {
	t.player.Call("pause")
	if t.source != "" {
		t.player.Call("removeAttribute", "src")
		t.player.Call("load")
		releaseObjectURL(t.source)
	}
	t.file, t.source, t.raw = "", "", ""
	t.checking, t.fingerprint = false, ""
	t.cues = nil
	t.wave = takeWave{generation: t.wave.generation + 1}
	t.barPlan = barInputs{}
	t.offset, t.duration = 0, 0
	t.button.Set("disabled", true)
	t.clear.Set("disabled", true)
	query(t.slot, "[data-saved-name]").Set("hidden", true)
	query(t.slot, "label").Set("hidden", false)
	t.player.Set("hidden", true)
	setText(t.fit, "No file selected")
}
func releaseObjectURL(url string) {
	if strings.HasPrefix(url, "blob:") {
		js.Global().Get("URL").Call("revokeObjectURL", url)
	}
}
func (t *songTake) measure(end int64) {
	delta := t.duration - t.offset - end
	fit := "Matches picture"
	if delta < 0 {
		fit = audition.Seconds(-delta) + " s short"
	} else if delta > 0 {
		fit = audition.Seconds(delta) + " s extra"
	}
	setText(t.fit, audition.Seconds(t.duration)+" s · "+fit)
}

type songDesk struct {
	*eventScope
	root, picker, offset, timings, status, sheet js.Value
	shots                                        []audition.Shot
	takes                                        []*songTake
	active                                       *songTake
	cut                                          int
	picture                                      int64
	csvURL                                       string
	resetImport                                  func()
	resetCaptions                                func()
	clearDraft                                   func()
	plannedCues                                  []audition.Cue
	stopPlan                                     func()
	refreshComparison                            func()
	retimePairs                                  func(*songTake, string)
	cueRows                                      []cueRow
	motion                                       *songMotion
	rehearsal                                    *shotRehearsal
	wave                                         *songWave
	working                                      *workingAudio
}

func mountAudition(parent context.Context, root js.Value) func() {
	d := &songDesk{eventScope: newEventScope(parent), root: root, picker: query(root, "[data-song-shot]"), offset: query(root, "[data-offset]"), timings: query(root, "[data-timings]"), status: query(root, "[data-song-status]"), sheet: query(root, "[data-cue-sheet]"), cut: -2}
	each(d.picker, "option", func(o js.Value) {
		d.shots = append(d.shots, audition.Shot{Start: audition.Millis(dataNumber(o, "start")), End: audition.Millis(dataNumber(o, "end")), Title: attr(o, "data-title")})
	})
	if len(d.shots) == 0 {
		return d.Dispose
	}
	d.bindMarkers()
	d.bindCueFile()
	d.bindCaptionDraft()
	d.bindMotion()
	d.bindDraft()
	d.bindWorkingAudio()
	d.on(d.picker, "change", func(js.Value) {
		if i := d.picker.Get("selectedIndex").Int(); i >= 0 {
			d.jump(d.shots[i].Start)
		}
	})
	art := query(root, "[data-song-art]")
	d.on(art, "error", func(js.Value) {
		if !art.Get("naturalWidth").Truthy() {
			art.Set("hidden", true)
			query(root, "[data-song-gap]").Set("hidden", false)
		}
	})
	d.on(d.offset, "change", func(js.Value) {
		t := d.active
		if t == nil {
			return
		}
		n := d.offset.Get("valueAsNumber").Float()
		ms := audition.Millis(n)
		if !finite(n) || n < 0 || ms < 0 || ms >= t.duration {
			d.offset.Set("value", audition.Seconds(t.offset))
			setText(d.status, "Enter a start time within this song. The previous start is still in use.")
			return
		}
		d.setOffset(ms)
	})
	d.on(query(root, "[data-start-here]"), "click", func(js.Value) {
		if t := d.active; t != nil {
			d.setOffset(min(t.duration-1, audition.Millis(t.player.Get("currentTime").Float())))
		}
	})
	d.on(d.timings, "input", func(js.Value) {
		if t := d.active; t != nil {
			t.raw = d.timings.Get("value").String()
			d.renderCues()
		}
	})
	d.on(query(root, "[data-cue-list]"), "click", func(event js.Value) {
		b := closest(event.Get("target"), "[data-cue-ms]")
		if b.Truthy() && d.active != nil {
			at := int64(dataNumber(b, "cue-ms"))
			d.jump(at - d.active.offset)
			d.pickWaveCue(at)
		}
	})
	frames := host.NewFrameSourceJS()
	frame := -1
	var tick func(float64)
	tick = func(float64) {
		frame = -1
		if d.disposed || d.active == nil || d.active.player.Get("paused").Bool() {
			return
		}
		d.sync()
		frame = frames.RequestFrame(tick)
	}
	each(root, "[data-track]", func(slot js.Value) {
		t := &songTake{name: attr(slot, "data-track"), slot: slot, player: query(slot, "audio"), input: query(slot, "input"), clear: query(slot, "[data-clear-track]"), fit: query(slot, "[data-fit]"), button: query(slot, "[data-listen]")}
		d.takes = append(d.takes, t)
		query(root, "[data-transport]").Call("appendChild", t.player)
		d.bindTrack(t)
		d.on(t.player, "play", func(js.Value) {
			d.stopPlan()
			d.stopRehearsal()
			if t != d.active {
				t.player.Call("pause")
				return
			}
			if frame < 0 {
				tick(0)
			}
		})
	})
	d.bindRehearsal()
	d.bindComparison()
	d.paint(0)
	d.bindTempo()
	d.bindWave()
	examples := func(js.Value) {
		if len(d.takes) != 2 || d.takes[0].source != "" || d.takes[1].source != "" {
			return
		}
		d.paint(0)
		d.loadRecording(d.takes[0], "/lab-audio/first-light.wav", "First light.wav", "0 | Verse\n6 | Chorus\n12 | Return\n15 | Closing chord", "Example")
		d.loadRecording(d.takes[1], "/lab-audio/river-pulse.wav", "River pulse.wav", "0 | Intro\n1.500 | Verse\n7.500 | Chorus\n13.500 | Return\n16.500 | Closing chord", "Example")
	}
	exampleButton := query(root, "[data-example-pair]")
	d.on(exampleButton, "click", examples)
	if exampleButton.Truthy() && attr(root, "data-example-start") == "songs" {
		examples(js.Undefined())
	}
	// Only the explicit master link opts in. Resolve the current recording
	// from this page, never a path, slot number or cue list in the URL.
	if opt := query(root, "[data-audition-master]"); opt.Truthy() && len(d.takes) > 0 {
		if src := attr(opt, "value"); strings.HasPrefix(src, "/media/") {
			opt.Set("selected", true)
			d.loadRecording(d.takes[0], src, attr(opt, "data-name"), attr(opt, "data-markers"), "Current master")
		}
	}
	return func() {
		d.stopRehearsal()
		d.Dispose()
		d.working.clear()
		d.clearDraft()
		d.resetCaptions()
		hideDownload(query(root, "[data-compare-download]"))
		hideDownload(query(root, "[data-session-download]"))
		if d.motion != nil {
			d.motion.clear()
		}
		if frame >= 0 {
			frames.CancelFrame(frame)
		}
		releaseObjectURL(d.csvURL)
		for _, t := range d.takes {
			t.reset()
		}
	}
}

func (d *songDesk) bindMarkers() {
	target := d.picker.Call("cloneNode", true)
	target.Call("removeAttribute", "data-song-shot")
	query(d.root, "[data-match-cut]").Call("appendChild", target)
	status := query(d.root, "[data-match-status]")
	d.on(target, "change", func(js.Value) { setText(status, "") })
	d.on(query(d.root, "[data-match-here]"), "click", func(js.Value) {
		t := d.active
		i := target.Get("selectedIndex").Int()
		if t == nil || i < 0 {
			return
		}
		t.player.Call("pause")
		at := audition.Millis(t.player.Get("currentTime").Float())
		start := d.shots[i].Start
		if at >= t.duration {
			setText(status, "Move inside the song first.")
			return
		}
		if at < start {
			setText(status, "That shot comes "+audition.Seconds(start-at)+" s later than this moment. Choose an earlier shot or a later moment.")
			return
		}
		d.applyOffset(at-start, start)
		setText(status, fmt.Sprintf("Take %s · shot %03d starts at %s s in the song.", t.name, (i+1)*10, audition.Seconds(at)))
	})
	d.on(query(d.root, "[data-mark-cue]"), "click", func(js.Value) {
		t := d.active
		if t == nil {
			return
		}
		at := audition.Millis(t.player.Get("currentTime").Float())
		raw, e := audition.Mark(t.raw, at, t.duration)
		notice := query(d.root, "[data-cue-error]")
		if e != nil {
			setText(notice, e.Error())
			return
		}
		t.raw = raw
		d.timings.Set("value", raw)
		d.renderCues()
		d.pickWaveCue(at)
		b := query(d.root, fmt.Sprintf("[data-cue-ms='%d']", at))
		if b.Truthy() {
			list := query(d.root, "[data-cue-list]")
			list.Set("scrollTop", b.Get("offsetTop").Int()-list.Get("offsetTop").Int())
		}
	})
}

func (d *songDesk) exampleState() {
	example := query(d.root, "[data-example]")
	if !example.Truthy() {
		return
	}
	busy, local := false, false
	for _, t := range d.takes {
		if t.source == "" {
			continue
		}
		busy = true
		if !strings.HasPrefix(attr(t.player, "src"), "/lab-audio/") {
			local = true
		}
	}
	example.Set("hidden", local)
	query(example, "button").Set("hidden", busy)
}

func (d *songDesk) loadRecording(t *songTake, src, file, raw, kind string) {
	t.input.Set("value", "")
	t.file, t.raw = file, raw
	query(t.slot, "label").Set("hidden", true)
	saved := query(t.slot, "[data-saved-name]")
	saved.Set("hidden", false)
	setText(saved, "Take "+t.name+" · "+kind)
	name := d.root.Get("ownerDocument").Call("createElement", "strong")
	setText(name, t.file)
	saved.Call("appendChild", name)
	t.clear.Set("disabled", false)
	setText(t.fit, "Loading audio…")
	t.player.Set("src", src)
	t.source = t.player.Get("src").String()
	d.exampleState()
}

func (d *songDesk) bindTrack(t *songTake) {
	clear := func() {
		d.stopRehearsal()
		if guide := query(d.root, "[data-example-help]"); guide.Truthy() {
			guide.Set("hidden", true)
		}
		if d.active == t {
			d.sync()
			d.activate(nil)
		}
		t.reset()
		d.exampleState()
		d.refreshComparison()
		d.showRehearsal()
	}
	d.on(t.clear, "click", func(js.Value) {
		clear()
		t.input.Set("value", "")
		for _, other := range d.takes {
			if other.duration > 0 {
				if d.active == nil {
					d.activate(other)
				}
				return
			}
		}
		d.paint(0)
	})
	d.on(t.input, "change", func(js.Value) {
		files := t.input.Get("files")
		if files.Length() == 0 {
			return
		}
		clear()
		file := files.Index(0)
		t.wave.blob = file
		t.file = file.Get("name").String()
		t.source = js.Global().Get("URL").Call("createObjectURL", file).String()
		t.clear.Set("disabled", false)
		setText(t.fit, "Reading local file…")
		t.player.Set("src", t.source)
		d.exampleState()
	})
	d.on(query(d.root, "[data-use-recording="+t.name+"]"), "click", func(js.Value) {
		selectSong := query(d.root, "[data-saved-song]")
		opt := query(selectSong, "option:checked")
		if !opt.Truthy() {
			return
		}
		src := attr(opt, "value")
		if !strings.HasPrefix(src, "/media/") {
			return
		}
		clear()
		d.loadRecording(t, src, attr(opt, "data-name"), attr(opt, "data-markers"), "Saved WAV")
	})
	fail := func() {
		saved := strings.HasPrefix(attr(t.player, "src"), "/media/")
		clear()
		t.input.Set("value", "")
		setText(t.fit, "Can’t play this file. Try another MP3 or WAV.")
		if saved {
			setText(t.fit, "Recording unavailable. Check source files in Readiness.")
		}
	}
	d.on(t.player, "error", func(js.Value) {
		if t.source != "" && t.player.Get("error").Truthy() {
			fail()
		}
	})
	d.on(t.player, "loadedmetadata", func(js.Value) {
		if t.source == "" || t.player.Get("currentSrc").String() != t.source {
			return
		}
		seconds := t.player.Get("duration").Float()
		if !finite(seconds) || seconds <= 0 || audition.Millis(seconds) <= 0 {
			fail()
			return
		}
		if t.duration == 0 {
			d.checkSongFile(t)
		}
		t.duration = audition.Millis(seconds)
		defer d.refreshComparison()
		t.button.Set("disabled", false)
		t.measure(d.shots[len(d.shots)-1].End)
		d.showRehearsal()
		if t.name == "B" && strings.HasPrefix(attr(d.takes[0].player, "src"), "/lab-audio/") && d.takes[0].duration == 0 {
			return
		}
		if d.active == nil {
			d.activate(t)
		}
	})
	d.on(t.button, "click", func(js.Value) {
		if d.active != t && t.duration > 0 {
			d.activate(t)
		}
	})
	for _, event := range []string{"seeked", "timeupdate", "pause", "ended"} {
		d.on(t.player, event, func(js.Value) {
			if d.active == t {
				d.sync()
			}
		})
	}
}

func (d *songDesk) activate(t *songTake) {
	d.stopRehearsal()
	defer d.showRehearsal()
	defer d.selectWave()
	if d.active != nil {
		d.active.player.Call("pause")
		d.sync()
	}
	d.active = t
	d.working.selectTake(t)
	for _, other := range d.takes {
		other.player.Set("hidden", other != t)
		other.button.Call("setAttribute", "aria-pressed", strconv.FormatBool(other == t))
		other.slot.Get("classList").Call("toggle", "in-use", other == t)
	}
	setText(query(d.root, "[data-match-status]"), "")
	for _, el := range []js.Value{d.offset, d.timings, query(d.root, "[data-start-here]"), query(d.root, "[data-mark-cue]"), query(d.root, "[data-match-here]")} {
		el.Set("disabled", t == nil)
	}
	label := query(d.root, "[data-listening]")
	hint := query(d.root, "[data-cue-label]")
	if t == nil {
		setText(label, "Choose a track to begin")
		setText(hint, "Choose a take first")
		d.offset.Set("value", "0")
		d.timings.Set("value", "")
		setText(d.status, "Each take has its own start time. Switching pauses at the same picture time.")
		d.renderCues()
		return
	}
	setText(label, t.name+" · "+t.file)
	setText(hint, "Take "+t.name+" · seconds | label, one per line")
	d.offset.Set("value", audition.Seconds(t.offset))
	d.offset.Set("max", audition.Seconds(t.duration-1))
	d.timings.Set("value", t.raw)
	d.jump(d.picture)
	d.renderCues()
}

func (d *songDesk) setOffset(ms int64) {
	d.applyOffset(ms, 0)
}
func (d *songDesk) applyOffset(ms, position int64) {
	setText(query(d.root, "[data-match-status]"), "")
	t := d.active
	t.offset = ms
	d.offset.Set("value", audition.Seconds(ms))
	t.measure(d.shots[len(d.shots)-1].End)
	d.jump(position)
	d.renderCues()
}
func (d *songDesk) jump(picture int64) {
	d.stopRehearsal()
	defer d.showRehearsal()
	if t := d.active; t != nil {
		t.player.Call("pause")
		target := picture + t.offset
		setText(d.status, "Switch takes to pause at the same picture time. Each take keeps its own start and cues.")
		if target < 0 || target >= t.duration {
			setText(d.status, "This take does not cover that moment. Moved to the closest end of the track.")
			target = min(t.duration-1, max(0, target))
		}
		seek(t.player, float64(target)/1000)
		picture = target - t.offset
	}
	d.paint(picture)
}
func (d *songDesk) sync() {
	if d.rehearsing() {
		return
	}
	if t := d.active; t != nil {
		d.paint(audition.Millis(t.player.Get("currentTime").Float()) - t.offset)
	}
}
func (d *songDesk) paint(ms int64) {
	if !d.rehearsing() && d.wave != nil && d.wave.visible {
		defer d.syncWave(false)
	}
	if d.motion != nil {
		defer d.syncMotion()
	}
	if d.picture == ms && d.cut != -2 {
		return
	}
	d.picture = ms
	i := audition.Locate(d.shots, ms)
	if i != d.cut {
		d.cut = i
		d.showRehearsal()
		var src, detail string
		title := "Before picture"
		if i >= len(d.shots) {
			title = "After picture"
		} else if i >= 0 {
			o := d.picker.Get("options").Index(i)
			src, detail = attr(o, "data-preview"), attr(o, "data-purpose")
			title = fmt.Sprintf("%03d · %s", (i+1)*10, d.shots[i].Title)
		}
		art, gap := query(d.root, "[data-song-art]"), query(d.root, "[data-song-gap]")
		if src != "" {
			art.Set("src", src)
		} else {
			art.Call("removeAttribute", "src")
		}
		art.Set("hidden", src == "")
		gap.Set("hidden", src != "")
		setText(gap, "Picture pending")
		if i < 0 || i >= len(d.shots) {
			setText(gap, title)
		}
		setText(query(d.root, "[data-song-title]"), title)
		setText(query(d.root, "[data-song-line]"), detail)
	}
	d.picker.Set("selectedIndex", i)
	setText(query(d.root, "[data-song-clock]"), "Picture "+audition.Seconds(ms)+" s")
	d.caption()
}

func (d *songDesk) caption() {
	var label string
	t := d.active
	if d.rehearsing() {
		t = d.rehearsal.take
	}
	if t != nil {
		at := d.picture + t.offset
		i := sort.Search(len(t.cues), func(i int) bool { return t.cues[i].At > at })
		if i > 0 {
			label = t.cues[i-1].Label
		}
	}
	caption := query(d.root, "[data-current-cue]")
	if caption.Get("textContent").String() != label {
		setText(caption, label)
	}
}

func (d *songDesk) renderCues() {
	defer d.resetCaptions()
	defer d.refreshComparison()
	defer d.updateWorkingSheet()
	d.pickWaveCue(-1)
	if d.wave != nil && d.wave.visible {
		defer d.syncWave(true)
	}
	d.clearDraft()
	d.resetImport()
	review := query(d.root, "[data-review-cues]")
	if review.Truthy() {
		review.Set("hidden", true)
		query(review, "[name=timings]").Set("value", "")
	}
	releaseObjectURL(d.csvURL)
	d.csvURL = ""
	d.sheet.Set("hidden", true)
	d.sheet.Call("removeAttribute", "href")
	setText(query(d.root, "[data-audio-match]"), "")
	list := query(d.root, "[data-cue-list]")
	errNode := query(d.root, "[data-cue-error]")
	setText(errNode, "")
	d.timings.Call("removeAttribute", "aria-invalid")
	empty := func(text string) { d.cueRows = nil; setText(list, text) }
	defer d.caption()
	t := d.active
	if t == nil {
		empty("Enter cue times to see where they land.")
		return
	}
	var err error
	t.cues, err = audition.Parse(t.raw, t.duration)
	if err != nil {
		setText(errNode, err.Error())
		d.timings.Call("setAttribute", "aria-invalid", "true")
		empty("Correct the timings to refresh this list.")
		return
	}
	if len(t.cues) == 0 {
		empty("Enter cue times to see where they land.")
		return
	}
	if review.Truthy() && attr(t.player, "src") == attr(review, "data-review-cues") {
		query(review, "[name=timings]").Set("value", t.raw)
		review.Set("hidden", false)
	}
	doc := d.root.Get("ownerDocument")
	next := make([]cueRow, len(t.cues))
	for i, c := range t.cues {
		next[i] = cueRow{c, t.offset}
	}
	updateCueRows(list, &d.cueRows, next, func(_ int, c cueRow) js.Value {
		b := doc.Call("createElement", "button")
		b.Set("type", "button")
		b.Call("setAttribute", "data-cue-ms", strconv.FormatInt(c.At, 10))
		setText(b, audition.Seconds(c.At)+" s · "+c.Label)
		sub := doc.Call("createElement", "span")
		setText(sub, audition.Position(d.shots, c.At-t.offset))
		b.Call("appendChild", sub)
		return b
	})
	d.offerSheet(t)
}

func (d *songDesk) offerSheet(t *songTake) {
	note := query(d.root, "[data-audio-match]")
	if t.checking {
		setText(note, "Checking recording…")
		return
	}
	if t.fingerprint == "" {
		setText(note, "CSV will check the filename and length only.")
	} else {
		setText(note, "CSV includes an audio fingerprint.")
	}
	csv := audition.CSV(t.file, t.duration, t.offset, t.cues, d.shots, t.fingerprint)
	blob := js.Global().Get("Blob").New([]any{csv}, map[string]any{"type": "text/csv;charset=utf-8"})
	d.csvURL = js.Global().Get("URL").Call("createObjectURL", blob).String()
	d.sheet.Set("download", "cue-sheet-"+t.name+".csv")
	d.sheet.Set("href", d.csvURL)
	d.sheet.Set("hidden", false)
}
