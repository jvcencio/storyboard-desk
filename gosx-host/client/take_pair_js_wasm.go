//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"syscall/js"

	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

// Link only the two temporary comparison players. The source cards keep their
// independent controls and their saved ranges are never changed by scrubbing.
func mountTakePair(parent context.Context, root js.Value) func() {
	scope := newEventScope(parent)
	var videos []js.Value
	each(root, "figure video", func(v js.Value) { videos = append(videos, v) })
	if len(videos) != 2 {
		return scope.Dispose
	}
	play, reset := query(root, "[data-pair-play]"), query(root, "[data-pair-reset]")
	timeline, clock, status := query(root, "[data-pair-time]"), query(root, "[data-pair-clock]"), query(root, "[data-pair-status]")
	frames := host.NewFrameSourceJS()
	var start [2]float64
	var duration, elapsed float64
	var running, ready, failed, pending bool
	var frame, version int
	update := func(pos float64) {
		elapsed = max(0, min(duration, pos))
		timeline.Set("value", elapsed)
		setText(clock, fmt.Sprintf("%.2f / %.2f s", elapsed, duration))
	}
	move := func(pos float64) {
		update(pos)
		for i, v := range videos {
			seek(v, start[i]+elapsed)
		}
	}
	pause := func() {
		version++
		running = false
		if pending {
			frames.CancelFrame(frame)
			pending = false
		}
		for _, v := range videos {
			v.Call("pause")
		}
		setText(play, "Play together")
		play.Call("setAttribute", "aria-pressed", "false")
	}
	fail := func(js.Value) {
		failed = true
		pause()
		for _, v := range videos {
			v.Set("controls", true)
		}
		for _, c := range []js.Value{play, reset, timeline} {
			c.Set("disabled", true)
		}
		setText(status, "Check the media and saved ranges. You can still use the individual players.")
	}
	prepare := func(js.Value) {
		if ready || failed {
			return
		}
		for _, v := range videos {
			if v.Get("readyState").Int() < 1 {
				return
			}
		}
		duration = math.Inf(1)
		for i, v := range videos {
			fig := closest(v, "figure")
			start[i] = dataNumber(fig, "start")
			end := v.Get("duration").Float()
			if out := dataNumber(fig, "end"); out > 0 {
				end = min(out, end)
			}
			if !finite(end) || start[i] < 0 || end <= start[i] {
				fail(js.Undefined())
				return
			}
			duration = min(duration, end-start[i])
		}
		ready = true
		pause()
		for _, v := range videos {
			v.Set("controls", false)
			v.Set("muted", true)
		}
		timeline.Set("max", duration)
		for _, c := range []js.Value{play, reset, timeline} {
			c.Set("disabled", false)
		}
		move(0)
		setText(status, "Both takes start at their saved in points. Playback stops at the shorter range.")
	}
	var tick func(float64)
	tick = func(float64) {
		pending = false
		if !running || scope.disposed {
			return
		}
		pos := videos[0].Get("currentTime").Float() - start[0]
		if pos >= duration || videos[1].Get("currentTime").Float()-start[1] >= duration {
			pause()
			move(duration)
			return
		}
		update(pos)
		other := videos[1]
		if !other.Get("seeking").Bool() && math.Abs(other.Get("currentTime").Float()-start[1]-elapsed) > .075 {
			seek(other, start[1]+elapsed)
		}
		frame = frames.RequestFrame(tick)
		pending = true
	}
	for _, v := range videos {
		scope.on(v, "error", fail)
		scope.on(v, "loadedmetadata", prepare)
		scope.on(v, "ended", func(js.Value) {
			if running {
				pause()
				move(duration)
			}
		})
		if v.Get("error").Truthy() {
			fail(js.Undefined())
		}
	}
	scope.on(timeline, "input", func(js.Value) { pause(); move(timeline.Get("valueAsNumber").Float()) })
	scope.on(reset, "click", func(js.Value) { pause(); move(0) })
	scope.on(play, "click", func(js.Value) {
		if running {
			pause()
			return
		}
		if !ready || failed {
			return
		}
		if elapsed >= duration-.01 {
			move(0)
		} else {
			move(elapsed)
		}
		running = true
		version++
		current := version
		setText(play, "Pause both")
		play.Call("setAttribute", "aria-pressed", "true")
		all := js.Global().Get("Promise").Call("all", []any{videos[0].Call("play"), videos[1].Call("play")})
		go func() {
			_, err := jsutil.AwaitPromiseContext(scope.ctx, all)
			if scope.disposed || version != current {
				return
			}
			if err != nil {
				fail(js.Undefined())
				return
			}
			tick(0)
		}()
	})
	scope.on(js.Global(), "pagehide", func(js.Value) { pause() })
	scope.on(js.Global().Get("document"), "visibilitychange", func(js.Value) {
		if frames.Hidden() {
			pause()
		}
	})
	prepare(js.Undefined())
	return func() { pause(); scope.Dispose() }
}
