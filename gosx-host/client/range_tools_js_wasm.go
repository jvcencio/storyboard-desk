//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/mediafile"
	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

type cutTarget struct {
	duration float64
	selected string
}

func mountRangeTools(ctx context.Context, doc js.Value) func() {
	scope := newEventScope(ctx)
	targets := map[string]cutTarget{}
	each(doc, ".library-filters option[data-target-seconds]", func(o js.Value) {
		targets[attr(o, "value")] = cutTarget{dataNumber(o, "target-seconds"), attr(o, "data-selected-clip")}
	})
	var stop func()
	pause := func() {
		if stop != nil {
			stop()
		}
	}
	each(doc, ".clip-tools", func(tools js.Value) {
		form := closest(tools, "form")
		card := closest(tools, "[data-asset]")
		video := query(card, "video")
		if !video.Truthy() {
			return
		}
		field := func(name string) js.Value { return query(form, "[name="+name+"]") }
		start, end, measured := field("start"), field("end"), field("measured")
		dest := field("target")
		info := query(tools, "[data-range-impact]")
		action := func(name string) js.Value { return query(tools, "[data-range-action="+name+"]") }
		in, out, full, play := action("in"), action("out"), action("full"), action("play")
		fit := action("fit")
		targetForForm := func() (cutTarget, bool) {
			shot := field("shot").Get("value").String()
			if dest.Truthy() {
				shot = dest.Get("value").String()
			}
			target, ok := targets[shot]
			return target, ok
		}
		read := func() (float64, float64, float64) {
			d, _ := strconv.ParseFloat(measured.Get("value").String(), 64)
			return start.Get("valueAsNumber").Float(), end.Get("valueAsNumber").Float(), d
		}
		refresh := func(js.Value) {
			a, b, d := read()
			ready := video.Get("readyState").Int() > 0
			in.Set("disabled", !ready)
			out.Set("disabled", !ready)
			full.Set("disabled", d <= 0)
			target, ok := targetForForm()
			from, to, canFit := mediafile.Fit(a, d, target.duration)
			fit.Set("disabled", !canFit || (a == from && b == to))
			valid := finite(a) && finite(b) && a >= 0 && b > a && d > 0 && b <= d+.0001
			play.Set("disabled", !valid)
			message := ""
			warn := false
			switch {
			case d <= 0:
				message = "Open the video to measure its duration."
			case !valid:
				message = fmt.Sprintf("Choose a range from 0 to %.3f s. Out must follow in.", d)
				warn = true
			default:
				length := b - a
				message = fmt.Sprintf("%.3f s range", length)
				if !ok {
					message += " · Check the destination shot."
					warn = true
					break
				}
				message += fmt.Sprintf(" · %.2f s target", target.duration)
				if gap := target.duration - length; mediafile.VisibleGap(gap) {
					message += fmt.Sprintf(" · %.3f s short", gap)
					if canFit {
						message += fmt.Sprintf(" · Fit to shot suggests %.3f–%.3f s", from, to)
					}
					warn = true
				} else if mediafile.VisibleGap(-gap) {
					message += fmt.Sprintf(" · %.3f s extra", -gap)
				} else {
					message += " · On target"
				}
				if dest.Truthy() {
					if target.selected != "" {
						message += ". Placing replaces the destination’s selected clip."
					} else {
						message += ". Placing selects the new range."
					}
				} else if target.selected == attr(card, "data-asset") {
					message += ". This is the selected clip."
				}
			}
			setText(info, message)
			info.Get("classList").Call("toggle", "needs-work", warn)
		}
		// Programmatic marks have the same draft protection as typed edits.
		write := func(input js.Value, n float64) {
			input.Set("value", strconv.FormatFloat(n, 'f', -1, 64))
			input.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
		}
		mark := func(input js.Value) {
			pause()
			video.Call("pause")
			_, _, d := read()
			write(input, min(d, math.Round(video.Get("currentTime").Float()*1000)/1000))
		}
		scope.on(in, "click", func(js.Value) { mark(start) })
		scope.on(out, "click", func(js.Value) { mark(end) })
		scope.on(full, "click", func(js.Value) { _, _, d := read(); write(start, 0); write(end, d) })
		scope.on(fit, "click", func(js.Value) {
			a, _, d := read()
			target, _ := targetForForm()
			if from, to, ok := mediafile.Fit(a, d, target.duration); ok {
				write(start, from)
				write(end, to)
			}
		})
		scope.on(form, "input", func(e js.Value) { pause(); refresh(e) })
		scope.on(dest, "change", refresh)
		scope.on(video, "loadedmetadata", refresh)
		frames := host.NewFrameSourceJS()
		var frame, version int
		var running, pending bool
		cancel := func() {
			if !running {
				return
			}
			running = false
			stop = nil
			version++
			if pending {
				frames.CancelFrame(frame)
				pending = false
			}
			video.Call("pause")
			play.Call("setAttribute", "aria-pressed", "false")
			setText(play, "Play range")
		}
		scope.on(video, "pause", func(js.Value) {
			if video.Get("paused").Bool() {
				cancel()
			}
		})
		scope.on(video, "ended", func(js.Value) { cancel() })
		scope.on(play, "click", func(js.Value) {
			active := running
			pause()
			if active {
				return
			}
			a, b, _ := read()
			version++
			current := version
			running = true
			stop = cancel
			seek(video, a)
			video.Set("muted", true)
			play.Call("setAttribute", "aria-pressed", "true")
			setText(play, "Stop range")
			promise := video.Call("play")
			var tick func(float64)
			tick = func(float64) {
				if scope.disposed || current != version {
					return
				}
				pending = false
				if video.Get("currentTime").Float() >= b || video.Get("ended").Bool() {
					cancel()
					seek(video, b)
					return
				}
				frame = frames.RequestFrame(tick)
				pending = true
			}
			go func() {
				_, err := jsutil.AwaitPromiseContext(scope.ctx, promise)
				if scope.disposed || current != version {
					return
				}
				if err != nil {
					cancel()
					setText(info, "The range could not play. Check the source file.")
					return
				}
				tick(0)
			}()
		})
		refresh(js.Undefined())
	})
	scope.on(js.Global(), "pagehide", func(js.Value) { pause() })
	scope.on(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			pause()
		}
	})
	return func() { pause(); scope.Dispose() }
}
