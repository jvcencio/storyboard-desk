//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func (d *songDesk) bindTempo() {
	panel := query(d.root, "[data-tempo]")
	if !panel.Truthy() {
		return
	}
	doc := panel.Get("ownerDocument")
	bpm, choices := query(panel, "[data-bpm]"), query(panel, "[data-tempos]")
	style, accent := query(panel, "[data-tempo-style]"), query(panel, "[data-tempo-accent]")
	brief, copyBtn := query(panel, "#tempo-brief"), query(panel, "[data-copy]")
	fit, status, track := query(panel, "[data-tempo-fit]"), query(panel, "[data-tempo-status]"), query(panel, "[data-tempo-track]")
	end := d.shots[len(d.shots)-1].End
	read := func() (audition.Fit, bool) {
		n, err := strconv.Atoi(bpm.Get("value").String())
		if err != nil {
			return audition.Fit{}, false
		}
		return audition.Tempo(d.shots, n)
	}
	refresh := func(js.Value) {
		f, ok := read()
		track.Set("disabled", !ok || end < 1 || end > 600000)
		copyBtn.Set("disabled", !ok)
		setText(copyBtn, "Copy brief")
		each(choices, "button", func(b js.Value) {
			b.Call("setAttribute", "aria-pressed", strconv.FormatBool(attr(b, "value") == strconv.Itoa(f.BPM)))
		})
		if !ok {
			setText(fit, "Enter a whole tempo from 40 to 200 BPM.")
			brief.Set("value", "")
			return
		}
		if f.Cuts == 0 {
			setText(fit, "One continuous shot. Try a tempo by ear.")
		} else {
			setText(fit, fmt.Sprintf("%d of %d cuts within 50 ms of a beat · %d near the start of a bar", f.Beats, f.Cuts, f.Bars))
		}
		at, _ := strconv.ParseInt(accent.Get("value").String(), 10, 64)
		brief.Set("value", f.Brief(end, at, style.Get("value").String()))
	}
	// Only build the extra list and evaluate candidate tempos on demand.
	initialized := false
	init := func(js.Value) {
		if initialized || !panel.Get("open").Bool() {
			return
		}
		initialized = true
		for i, s := range d.shots {
			if i == 0 {
				continue
			}
			o := doc.Call("createElement", "option")
			o.Set("value", strconv.FormatInt(s.Start, 10))
			setText(o, fmt.Sprintf("%03d · %s · %s s", (i+1)*10, s.Title, audition.Seconds(s.Start)))
			accent.Call("appendChild", o)
		}
		for i, f := range audition.Tempos(d.shots) {
			n := strconv.Itoa(f.BPM)
			b := doc.Call("createElement", "button")
			b.Set("type", "button")
			b.Set("className", "secondary")
			b.Set("value", n)
			setText(b, n+" BPM")
			choices.Call("appendChild", b)
			if i == 0 {
				bpm.Set("value", n)
			}
			d.on(b, "click", func(js.Value) { bpm.Set("value", n); refresh(js.Undefined()) })
		}
		if end > 600000 {
			setText(status, "Click tracks are available for boards up to 10 minutes. You can still copy this brief.")
		}
		refresh(js.Undefined())
	}
	d.on(panel, "toggle", init)
	init(js.Undefined())
	d.on(bpm, "input", refresh)
	d.on(style, "input", refresh)
	d.on(accent, "change", refresh)
	d.on(track, "click", func(js.Value) {
		f, ok := read()
		if !ok {
			return
		}
		var target *songTake
		for _, t := range d.takes {
			if t.source == "" {
				target = t
				break
			}
		}
		if target == nil {
			setText(status, "Both takes are in use. Save any timings you want to keep, then clear one take.")
			return
		}
		wav, raw, err := audition.ClickTrack(end, f.BPM)
		if err != nil {
			setText(status, err.Error())
			return
		}
		samples := js.Global().Get("Uint8Array").New(len(wav))
		js.CopyBytesToJS(samples, wav)
		blob := js.Global().Get("Blob").New([]any{samples}, map[string]any{"type": "audio/wav"})
		url := js.Global().Get("URL").Call("createObjectURL", blob).String()
		target.wave.blob = blob
		d.loadRecording(target, url, fmt.Sprintf("%d BPM.wav", f.BPM), raw, "Click track")
		setText(status, fmt.Sprintf("Added %d BPM to take %s. Select %s and press play. The higher click starts a bar.", f.BPM, target.name, target.name))
	})
}
