//go:build js && wasm

package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx/client/jsutil"
)

type takeWave struct {
	blob       js.Value
	generation int
	loading    bool
	peaks      audition.Envelope
}

type songWave struct {
	panel, controls, status, zoom, canvas, seek, clock, left, right, play js.Value
	visible                                                               bool
	track                                                                 *songTake
	start, end                                                            int64
	selected, priorAt                                                     int64
	priorRaw                                                              string
	scope, preview, move                                                  js.Value
	shiftActive, shiftPlaying                                             bool
	shiftAt                                                               int64
}

func (d *songDesk) pickWaveCue(at int64) {
	w := d.wave
	if w == nil {
		return
	}
	w.selected = -1
	w.priorRaw = ""
	message := "Choose a cue from the list to adjust its timing."
	if t := d.active; t != nil && at >= 0 {
		for _, c := range t.cues {
			if c.At == at {
				w.selected = at
				message = audition.Seconds(at) + " s · " + c.Label
				break
			}
		}
	}
	setText(query(w.panel, "[data-wave-selection]"), message)
	setText(query(w.panel, "[data-wave-message]"), "")
	query(w.panel, "[data-wave-choices]").Set("hidden", w.selected < 0 || d.active == nil || len(d.active.cues) < 2)
	w.scope.Set("value", "one")
	w.shiftActive = false
	w.move.Set("hidden", w.selected < 0)
	setText(w.move, "Move cue to playhead")
	w.move.Set("disabled", false)
	w.preview.Set("hidden", true)
	query(w.panel, "[data-wave-undo]").Set("hidden", true)
}

func (w *songWave) previewShift(t *songTake, at int64, playing bool) {
	if w.selected < 0 {
		return
	}
	scope := w.scope.Get("value").String()
	w.preview.Set("hidden", scope == "one")
	if scope == "one" {
		w.move.Set("disabled", false)
		setText(w.move, "Move cue to playhead")
		return
	}
	setText(w.move, "Shift cues")
	plan, e := audition.PlanShift(t.cues, w.selected, at, t.duration, scope)
	w.move.Set("disabled", playing || e != nil || plan.Delta == 0)
	switch {
	case playing:
		setText(w.preview, "Pause to check the timing change.")
	case e != nil:
		setText(w.preview, e.Error())
	case plan.Delta == 0:
		setText(w.preview, "Move the playhead to the new time for the chosen cue.")
	default:
		direction := "later"
		ms := plan.Delta
		if ms < 0 {
			direction = "earlier"
			ms = -ms
		}
		label := fmt.Sprintf("%d cues", plan.End-plan.First)
		if plan.End == plan.First+1 {
			label = "1 cue"
		}
		setText(w.preview, fmt.Sprintf("%s · %d ms %s · New range %s–%s s. The picture start stays in place.", label, ms, direction, audition.Seconds(t.cues[plan.First].At+plan.Delta), audition.Seconds(t.cues[plan.End-1].At+plan.Delta)))
	}
}

func (d *songDesk) bindWave() {
	p := query(d.root, "[data-wave]")
	if !p.Truthy() {
		return
	}
	field := func(s string) js.Value { return query(p, "[data-wave-"+s+"]") }
	w := &songWave{panel: p, controls: field("controls"), status: field("status"), zoom: field("zoom"), canvas: query(p, "canvas"), seek: field("seek"), clock: field("clock"), left: field("left"), right: field("right"), play: field("play")}
	w.scope, w.preview, w.move = field("scope"), field("preview"), field("move")
	d.wave = w
	d.pickWaveCue(-1)
	d.on(w.scope, "change", func(js.Value) {
		setText(field("message"), "")
		w.shiftActive = w.scope.Get("value").String() != "one"
		w.shiftAt = -1
		if !w.shiftActive {
			w.previewShift(d.active, 0, false)
		}
		d.syncWave(false)
	})
	replace := func(t *songTake, raw string, at int64) {
		if d.retimePairs != nil {
			d.retimePairs(t, raw)
		}
		t.raw = raw
		d.timings.Set("value", raw)
		d.renderCues()
		d.pickWaveCue(at)
	}
	d.on(field("move"), "click", func(js.Value) {
		t := d.active
		if t == nil || w.track != t || w.selected < 0 {
			return
		}
		t.player.Call("pause")
		at := audition.Millis(t.player.Get("currentTime").Float())
		if at == w.selected {
			setText(field("message"), "Move the playhead to the new time first.")
			return
		}
		before, old := t.raw, w.selected
		scope := w.scope.Get("value").String()
		raw, e := audition.ShiftCues(before, old, at, t.duration, scope)
		if e != nil {
			setText(field("message"), e.Error())
			return
		}
		replace(t, raw, at)
		w.priorRaw, w.priorAt = before, old
		field("undo").Set("hidden", false)
		setText(field("message"), "Moved from "+audition.Seconds(old)+" s in this audition. Saved cues stay in place.")
		if scope != "one" {
			setText(field("message"), "Cues shifted in this audition. The board and saved cues are unchanged.")
		}
	})
	d.on(field("undo"), "click", func(js.Value) {
		if t := d.active; t != nil && w.track == t && w.priorRaw != "" {
			at := w.priorAt
			replace(t, w.priorRaw, at)
			d.jump(at - t.offset)
			setText(field("message"), "Cue timing restored.")
		}
	})
	show := func(js.Value) {
		w.visible = p.Get("open").Bool()
		d.selectWave()
	}
	d.on(p, "toggle", show)
	show(js.Undefined())
	d.on(w.zoom, "change", func(js.Value) { w.end = 0; d.syncWave(true) })
	d.on(w.seek, "input", func(js.Value) {
		if t := d.active; t != nil && w.track == t {
			d.jump(int64(w.seek.Get("valueAsNumber").Float()) - t.offset)
		}
	})
	each(p, "[data-wave-nudge]", func(b js.Value) {
		d.on(b, "click", func(js.Value) {
			if t := d.active; t != nil && w.track == t {
				at := audition.Millis(t.player.Get("currentTime").Float()) + int64(dataNumber(b, "wave-nudge"))
				d.jump(max(0, min(t.duration-1, at)) - t.offset)
			}
		})
	})
	d.on(field("mark"), "click", func(js.Value) {
		if d.active != nil {
			d.active.player.Call("pause")
			query(d.root, "[data-mark-cue]").Call("click")
		}
	})
	d.on(w.play, "click", func(js.Value) {
		t := d.active
		if t == nil {
			return
		}
		if !t.player.Get("paused").Bool() {
			t.player.Call("pause")
			return
		}
		promise := t.player.Call("play")
		go func() {
			if _, e := jsutil.AwaitPromiseContext(d.ctx, promise); e != nil && !d.disposed && t == d.active && t.player.Get("error").Truthy() {
				setText(w.status, "Audio unavailable. Check the recording.")
			}
		}()
	})
	for _, t := range d.takes {
		for _, name := range []string{"play", "pause", "ended"} {
			d.on(t.player, name, func(js.Value) {
				if d.active == t && w.visible {
					d.syncWave(false)
				}
			})
		}
	}
}

func (d *songDesk) selectWave() {
	w, t := d.wave, d.active
	if w == nil {
		return
	}
	w.track = nil
	w.controls.Set("hidden", true)
	if !w.visible {
		return
	}
	if t == nil {
		setText(w.status, "Select a take to see its waveform.")
		return
	}
	if t.duration > audition.MaxWaveDuration {
		setText(w.status, "Waveforms support up to 10 minutes. The audio player and cues still work.")
		return
	}
	if len(t.wave.peaks) > 0 {
		w.track = t
		w.end = 0
		w.controls.Set("hidden", false)
		setText(w.status, "Take "+t.name+" · "+t.file+" · song time")
		d.syncWave(true)
		return
	}
	setText(w.status, "Reading take "+t.name+" in this tab…")
	if t.wave.loading {
		return
	}
	t.wave.loading = true
	generation := t.wave.generation
	blob, src, duration := t.wave.blob, attr(t.player, "src"), t.duration
	go func() {
		peaks, e := decodeWave(d.ctx, blob, src, duration)
		if d.disposed || t.wave.generation != generation {
			return
		}
		t.wave.loading = false
		t.wave.peaks = peaks
		if d.active != t || !w.visible {
			return
		}
		if e != nil {
			setText(w.status, e.Error())
			return
		}
		d.selectWave()
	}()
}

func decodeWave(ctx context.Context, blob js.Value, src string, duration int64) (result audition.Envelope, err error) {
	unavailable := errors.New("Waveform unavailable in this browser. Use the audio player to seek.")
	large := errors.New("This file is too large for the waveform. Use a mono or stereo file up to 64 MiB and 10 minutes.")
	defer func() {
		if recover() != nil {
			result, err = nil, unavailable
		}
	}()
	ctor := js.Global().Get("OfflineAudioContext")
	if ctor.Type() != js.TypeFunction {
		return nil, unavailable
	}
	data, tooLarge := songBuffer(ctx, blob, src)
	if tooLarge {
		return nil, large
	}
	if !data.Truthy() {
		return nil, unavailable
	}
	audioCtx := ctor.New(1, 1, audition.WaveRate)
	buffer, e := jsutil.AwaitPromiseContext(ctx, audioCtx.Call("decodeAudioData", data))
	if e != nil {
		return nil, unavailable
	}
	samples, channels := buffer.Get("length").Int(), buffer.Get("numberOfChannels").Int()
	if samples <= 0 || channels < 1 || buffer.Get("sampleRate").Int() != audition.WaveRate {
		return nil, unavailable
	}
	if samples > audition.WaveRate*audition.MaxWaveDuration/1000 || channels > 2 {
		return nil, large
	}
	if math.Abs(buffer.Get("duration").Float()*1000-float64(duration)) > 250 {
		return nil, errors.New("Decoded timing differs from playback. Use the audio player to check this take.")
	}
	const chunk = audition.SamplesPerPeak * 8192
	scratch := make([]byte, 4*min(chunk, samples))
	env := make(audition.Envelope, (samples+audition.SamplesPerPeak-1)/audition.SamplesPerPeak)
	for ch := 0; ch < channels; ch++ {
		values := buffer.Call("getChannelData", ch)
		for start := 0; start < samples; start += chunk {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			n := min(chunk, samples-start) * 4
			view := js.Global().Get("Uint8Array").New(values.Get("buffer"), values.Get("byteOffset").Int()+start*4, n)
			js.CopyBytesToGo(scratch[:n], view)
			env[start/audition.SamplesPerPeak:].Merge(scratch[:n])
			if start+chunk < samples {
				time.Sleep(time.Millisecond)
			}
		}
	}
	return env, nil
}

func (d *songDesk) syncWave(force bool) {
	w, t := d.wave, d.active
	if w == nil || !w.visible || t == nil || w.track != t {
		return
	}
	at := min(t.duration-1, max(0, d.picture+t.offset))
	if w.end == 0 || at < w.start || at >= w.end {
		width, _ := strconv.ParseInt(w.zoom.Get("value").String(), 10, 64)
		w.start, w.end = audition.WaveWindow(at, t.duration, width)
		w.seek.Set("min", strconv.FormatInt(w.start, 10))
		w.seek.Set("max", strconv.FormatInt(w.end-1, 10))
		setText(w.left, audition.Seconds(w.start)+" s")
		setText(w.right, audition.Seconds(w.end)+" s")
		force = true
	}
	if force {
		w.draw(t, d.shots)
	}
	w.seek.Set("value", strconv.FormatInt(at, 10))
	label := audition.Seconds(at) + " s"
	setText(w.clock, label)
	w.seek.Call("setAttribute", "aria-valuetext", label)
	play := "Play"
	if !t.player.Get("paused").Bool() {
		play = "Pause"
	}
	if w.play.Get("textContent").String() != play {
		setText(w.play, play)
	}
	playing := play == "Pause"
	if w.selected >= 0 && w.shiftActive && (w.shiftAt < 0 || playing != w.shiftPlaying || !playing && at != w.shiftAt) {
		w.shiftPlaying, w.shiftAt = playing, at
		w.previewShift(t, at, playing)
	}
}

func (w *songWave) draw(t *songTake, shots []audition.Shot) {
	g := w.canvas.Call("getContext", "2d")
	if !g.Truthy() {
		return
	}
	const width, height = 2048, 224
	g.Call("clearRect", 0, 0, width, height)
	g.Set("fillStyle", "#cdd7c7")
	g.Call("fillRect", 0, height/2-1, width, 2)
	bars := t.wave.peaks.Bars(w.start, w.end, width/4)
	g.Set("fillStyle", "#466b54")
	for x, b := range bars {
		h := int(math.Round(87 * math.Sqrt(float64(b)/255)))
		if h > 0 {
			g.Call("fillRect", x*4, height/2-h, 3, 2*h)
		}
	}
	tick := func(at int64, top bool) {
		if at < w.start || at >= w.end {
			return
		}
		x := int((at - w.start) * width / (w.end - w.start))
		if top {
			g.Call("fillRect", x-1, 0, 3, 74)
			g.Call("fillRect", x-6, 0, 13, 14)
		} else {
			g.Call("fillRect", x-1, height-74, 3, 68)
			g.Call("beginPath")
			g.Call("arc", x, height-9, 8, 0, 2*math.Pi)
			g.Call("fill")
		}
	}
	g.Set("fillStyle", "#b74b24")
	for _, s := range shots {
		tick(s.Start+t.offset, true)
	}
	tick(shots[len(shots)-1].End+t.offset, true)
	g.Set("fillStyle", "#235991")
	for _, c := range t.cues {
		tick(c.At, false)
	}
}
