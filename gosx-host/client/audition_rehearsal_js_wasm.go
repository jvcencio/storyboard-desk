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

// Reuse the two local URLs. A separate transport leaves the editor's selected
// take, playhead, cue draft, decoded waveform and downloads intact.
type shotRehearsal struct {
	root, player, loop, both, status js.Value
	take                             *songTake
	pair                             bool
	cut, request, iteration          int
	cancelFrame                      func()
}

func (d *songDesk) rehearsing() bool { return d.rehearsal != nil && d.rehearsal.take != nil }

func (d *songDesk) coversShot(t *songTake) bool {
	return t != nil && t.source != "" && d.cut >= 0 && d.cut < len(d.shots) && d.shots[d.cut].End > d.shots[d.cut].Start && t.duration-t.offset >= d.shots[d.cut].End
}

func (d *songDesk) showRehearsal() {
	r := d.rehearsal
	if r == nil || r.take != nil {
		return
	}
	loop := d.coversShot(d.active)
	pair := loop && len(d.takes) == 2 && d.coversShot(d.takes[0]) && d.coversShot(d.takes[1])
	r.loop.Set("disabled", !loop)
	r.both.Set("disabled", !pair)
	r.root.Call("removeAttribute", "data-running")
	setText(r.loop, "Loop this shot")
	setText(r.both, "Play A then B")
	for _, b := range []js.Value{r.loop, r.both} {
		b.Call("setAttribute", "aria-pressed", "false")
	}
	hint := "Choose a track to rehearse the current shot."
	switch {
	case d.active == nil:
	case d.cut < 0 || d.cut >= len(d.shots):
		hint = "Jump to a shot to rehearse."
	case !loop:
		hint = "This song ends before the shot does. Choose an earlier shot or adjust the start."
	case !pair:
		hint = "For A then B, both tracks must cover this whole shot."
	default:
		hint = fmt.Sprintf("Shot %03d · %s s per take. Your playhead stays in place.", (d.cut+1)*10, audition.Seconds(d.shots[d.cut].End-d.shots[d.cut].Start))
	}
	setText(r.status, hint)
}

func (d *songDesk) stopRehearsal() {
	if !d.rehearsing() {
		return
	}
	r := d.rehearsal
	r.request++
	r.take = nil
	if r.cancelFrame != nil {
		r.cancelFrame()
		r.cancelFrame = nil
	}
	r.player.Call("pause")
	r.player.Call("removeAttribute", "src")
	r.player.Call("load")
	query(d.root, "[data-playing-take]").Set("hidden", true)
	if d.active != nil {
		setText(query(d.root, "[data-listening]"), d.active.name+" · "+d.active.file)
	}
	d.sync()
	d.caption()
	d.showRehearsal()
}

func (d *songDesk) bindRehearsal() {
	root := query(d.root, "[data-rehearsal]")
	if !root.Truthy() {
		return
	}
	r := &shotRehearsal{root: root, player: query(root, "audio"), loop: query(root, "[data-loop-shot]"), both: query(root, "[data-hear-both]"), status: query(root, "[data-rehearsal-status]")}
	d.rehearsal = r
	frames := host.NewFrameSourceJS()
	var next func(*songTake)
	var tick func(float64)
	fail := func() {
		d.stopRehearsal()
		setText(r.status, "Could not play this range. Check the recording or select the take to listen manually.")
	}
	tick = func(float64) {
		r.cancelFrame = nil
		if d.disposed || r.take == nil {
			return
		}
		p := r.player
		shot := d.shots[r.cut]
		ms := audition.Millis(p.Get("currentTime").Float()) - r.take.offset
		if !p.Get("seeking").Bool() && (p.Get("ended").Bool() || ms >= shot.End) {
			p.Call("pause")
			switch {
			case !r.pair:
				next(r.take)
			case r.take == d.takes[0]:
				next(d.takes[1])
			default:
				d.stopRehearsal()
				setText(r.status, fmt.Sprintf("Shot %03d · Played A then B. Your playhead is back where you left it.", (r.cut+1)*10))
			}
			return
		}
		if p.Get("paused").Bool() {
			d.stopRehearsal()
			return
		}
		d.paint(max(shot.Start, min(shot.End-1, ms)))
		id := frames.RequestFrame(tick)
		r.cancelFrame = func() { frames.CancelFrame(id) }
	}
	next = func(t *songTake) {
		r.take = t
		r.iteration++
		r.request++
		request := r.request
		shot := d.shots[r.cut]
		start := shot.Start + t.offset
		p := r.player
		if p.Get("src").String() != t.source {
			p.Set("src", t.source)
		}
		p.Set("muted", t.player.Get("muted"))
		p.Set("volume", t.player.Get("volume"))
		if t != d.active {
			t.cues, _ = audition.Parse(t.raw, t.duration)
		}
		seek(p, float64(start)/1000)
		d.paint(shot.Start)
		d.caption()
		mode := "Loop " + strconv.Itoa(r.iteration)
		if r.pair {
			mode = fmt.Sprintf("%d of 2", r.iteration)
		}
		r.root.Call("setAttribute", "data-running", t.name)
		badge := query(d.root, "[data-playing-take]")
		badge.Set("hidden", false)
		setText(badge, "Playing "+t.name)
		setText(query(d.root, "[data-listening]"), "Editing "+d.active.name+" · "+d.active.file)
		setText(r.status, fmt.Sprintf("%s · %s · %s–%s s · %s", mode, t.name, audition.Seconds(start), audition.Seconds(shot.End+t.offset), t.file))
		promise := p.Call("play")
		go func() {
			_, e := jsutil.AwaitPromiseContext(d.ctx, promise)
			if d.disposed || r.request != request {
				return
			}
			if e != nil {
				fail()
				return
			}
			tick(0)
		}()
	}
	d.on(r.player, "loadedmetadata", func(js.Value) {
		if t := r.take; t != nil && r.player.Get("currentSrc").String() == t.source {
			start := d.shots[r.cut].Start + t.offset
			if audition.Millis(r.player.Get("currentTime").Float()) < start && !r.player.Get("seeking").Bool() {
				seek(r.player, float64(start)/1000)
			}
		}
	})
	d.on(r.player, "error", func(js.Value) {
		if r.take != nil && r.player.Get("error").Truthy() {
			fail()
		}
	})
	toggle := func(pair bool) {
		if r.take != nil {
			d.stopRehearsal()
			return
		}
		if !d.coversShot(d.active) || pair && (len(d.takes) != 2 || !d.coversShot(d.takes[0]) || !d.coversShot(d.takes[1])) {
			d.showRehearsal()
			return
		}
		d.active.player.Call("pause")
		r.pair, r.cut, r.iteration = pair, d.cut, 0
		first, stop, other, label := d.active, r.loop, r.both, "Stop loop"
		if pair {
			first, stop, other, label = d.takes[0], r.both, r.loop, "Stop A/B"
		}
		other.Set("disabled", true)
		stop.Call("setAttribute", "aria-pressed", "true")
		setText(stop, label)
		next(first)
	}
	d.on(r.loop, "click", func(js.Value) { toggle(false) })
	d.on(r.both, "click", func(js.Value) { toggle(true) })
	interrupt := func(e js.Value) {
		if d.rehearsing() && !root.Call("contains", e.Get("target")).Bool() && !e.Get("target").Equal(d.picker) {
			d.stopRehearsal()
		}
	}
	d.on(d.root, "click", interrupt)
	d.on(d.root, "input", interrupt)
	d.on(d.root, "keydown", func(e js.Value) {
		if e.Get("key").String() == "Escape" {
			d.stopRehearsal()
		}
	})
	doc := root.Get("ownerDocument")
	d.on(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			d.stopRehearsal()
		}
	})
	d.on(js.Global(), "pagehide", func(js.Value) { d.stopRehearsal() })
}
