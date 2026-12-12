//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

// Audition a proposed board on the original song clock. A separate transport
// keeps the existing picture offset, waveform cursor and selected cue intact.
func (d *songDesk) bindPlanAudio(root, rows js.Value) func([]audition.DraftShot) {
	p := query(root, "[data-plan-player]")
	play := query(root, "[data-plan-play]")
	clock := query(root, "[data-plan-clock]")
	doc := root.Get("ownerDocument")
	frames := host.NewFrameSourceJS()
	var cuts []audition.DraftShot
	var running bool
	var generation int
	current, frame := -1, -1
	var start int64
	idle := clock.Get("textContent").String()
	stop := func() {
		if !running {
			return
		}
		running = false
		generation++
		if frame >= 0 {
			frames.CancelFrame(frame)
			frame = -1
		}
		p.Call("pause")
		p.Call("removeAttribute", "src")
		p.Call("load")
		play.Call("setAttribute", "aria-pressed", "false")
		setText(play, "Play plan")
		setText(clock, idle)
		if current >= 0 {
			rows.Get("children").Index(current+1).Call("removeAttribute", "aria-current")
		}
		current = -1
	}
	d.stopPlan = stop
	fail := func() { stop(); setText(clock, "Could not play the plan. Check this recording in the player above.") }
	show := func(i int) {
		if i == current {
			return
		}
		items := rows.Get("children")
		if current >= 0 {
			items.Index(current+1).Call("removeAttribute", "aria-current")
		}
		current = i
		line := items.Index(i + 1)
		line.Call("setAttribute", "aria-current", "true")
		// Scroll only the shot list, leaving the rest of the page in place.
		rect := rows.Call("getBoundingClientRect")
		box := line.Call("getBoundingClientRect")
		head := items.Index(0).Get("offsetHeight").Float()
		if box.Get("top").Float() < rect.Get("top").Float()+head || box.Get("bottom").Float() > rect.Get("bottom").Float() {
			rows.Set("scrollTop", rows.Get("scrollTop").Float()+box.Get("top").Float()-rect.Get("top").Float()-head-1)
		}
		c := cuts[i]
		setText(clock, fmt.Sprintf("Shot %03d · %s–%s s · Take %s", (i+1)*10, audition.Seconds(c.Start), audition.Seconds(c.Start+audition.Millis(c.Duration)), d.active.name))
	}
	var tick func(float64)
	tick = func(float64) {
		frame = -1
		if !running || d.disposed {
			return
		}
		if p.Get("paused").Bool() || p.Get("ended").Bool() {
			stop()
			return
		}
		at := audition.Millis(p.Get("currentTime").Float())
		i := current
		for i+1 < len(cuts) && cuts[i+1].Start <= at {
			i++
		}
		show(i)
		frame = frames.RequestFrame(tick)
	}
	begin := func(i int) {
		stop()
		t := d.active
		if i < 0 || i >= len(cuts) || t == nil || t.source == "" {
			return
		}
		d.stopRehearsal()
		t.player.Call("pause")
		start = cuts[i].Start
		running = true
		generation++
		request := generation
		p.Set("muted", t.player.Get("muted"))
		p.Set("volume", t.player.Get("volume"))
		p.Set("src", t.source)
		seek(p, float64(start)/1000)
		show(i)
		play.Call("setAttribute", "aria-pressed", "true")
		setText(play, "Stop plan")
		promise := p.Call("play")
		go func() {
			_, err := jsutil.AwaitPromiseContext(d.ctx, promise)
			if d.disposed || request != generation {
				return
			}
			if err != nil {
				fail()
				return
			}
			tick(0)
		}()
	}
	d.on(p, "loadedmetadata", func(js.Value) {
		if running && !p.Get("seeking").Bool() && audition.Millis(p.Get("currentTime").Float()) < start {
			seek(p, float64(start)/1000)
		}
	})
	d.on(p, "error", func(js.Value) {
		if running && p.Get("error").Truthy() {
			fail()
		}
	})
	d.on(play, "click", func(js.Value) {
		if running {
			stop()
		} else {
			begin(0)
		}
	})
	d.on(rows, "click", func(e js.Value) {
		if b := closest(e.Get("target"), "[data-plan-jump]"); b.Truthy() {
			n, _ := strconv.Atoi(attr(b, "data-plan-jump"))
			begin(n/10 - 1)
		}
	})
	d.on(root, "toggle", func(js.Value) {
		if !root.Get("open").Bool() {
			stop()
		}
	})
	d.on(d.root, "click", func(e js.Value) {
		if running && !closest(e.Get("target"), "[data-plan-play],[data-plan-jump]").Truthy() {
			stop()
		}
	})
	d.on(doc, "keydown", func(e js.Value) {
		if e.Get("key").String() == "Escape" {
			stop()
		}
	})
	d.on(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			stop()
		}
	})
	d.on(js.Global(), "pagehide", func(js.Value) { stop() })
	return func(shots []audition.DraftShot) {
		if len(cuts) == 0 && len(shots) == 0 {
			return
		}
		stop()
		cuts = shots
		setText(clock, idle)
		rows.Set("scrollTop", 0)
	}
}
