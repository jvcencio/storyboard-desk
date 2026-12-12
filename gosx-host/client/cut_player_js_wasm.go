//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"syscall/js"

	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

func mountCutPlayer(parent context.Context, bar js.Value) func() {
	scope := newEventScope(parent)
	doc := bar.Get("ownerDocument")
	audio := query(bar, "audio")
	slider := query(bar, "input")
	stopButton := query(bar, "[data-cut-stop]")
	label := query(bar, "output")
	note := query(bar, "[data-cut-note]")
	first := int(dataNumber(bar, "first"))
	start, end := dataNumber(bar, "start"), dataNumber(bar, "end")
	var cards, buttons []js.Value
	each(closest(bar, "#adjust-cut"), ".cut-shot", func(c js.Value) { cards = append(cards, c) })
	each(bar, "[data-cut-time]", func(b js.Value) { buttons = append(buttons, b) })
	if len(cards) != 2 || len(buttons) != 2 || end <= start {
		return scope.Dispose
	}
	cut := dataNumber(buttons[1], "cut-time")
	active := -1
	paint := func(at float64) {
		at = min(end, max(start, at))
		i := 0
		if at >= cut {
			i++
		}
		if i != active {
			if active >= 0 {
				cards[active].Call("removeAttribute", "aria-current")
			}
			cards[i].Call("setAttribute", "aria-current", "true")
			active = i
		}
		slider.Set("valueAsNumber", at)
		text := fmt.Sprintf("%03d · %.3f s", first+10*i, at)
		setText(label, text)
		slider.Call("setAttribute", "aria-valuetext", "Shot "+text)
	}
	frames := host.NewFrameSourceJS()
	frame := -1
	playing, waiting := false, false
	serial := 0
	var began float64
	now := func() float64 { return js.Global().Get("performance").Call("now").Float() }
	pause := func() {
		serial++
		playing, waiting = false, false
		if frame >= 0 {
			frames.CancelFrame(frame)
			frame = -1
		}
		if audio.Truthy() {
			audio.Call("pause")
		}
		stopButton.Set("disabled", true)
	}
	sync := func() {
		if !playing || waiting {
			return
		}
		at := start + (now()-began)/1000
		if audio.Truthy() {
			if audio.Get("seeking").Bool() {
				return
			}
			at = audio.Get("currentTime").Float()
		}
		paint(at)
		if at >= end {
			pause()
		}
	}
	var tick func(float64)
	tick = func(float64) {
		frame = -1
		if scope.disposed || !playing {
			return
		}
		sync()
		if playing {
			frame = frames.RequestFrame(tick)
		}
	}
	problem := func() {
		pause()
		setText(note, "Could not play this recording. Check the song in Readiness or use the slider to compare timing.")
	}
	if audio.Truthy() {
		scope.on(audio, "loadedmetadata", func(js.Value) {
			if !playing {
				return
			}
			if audio.Get("duration").Float()+.001 < end {
				problem()
				return
			}
			seek(audio, start)
			waiting = false
		})
		scope.on(audio, "timeupdate", func(js.Value) { sync() })
		scope.on(audio, "error", func(js.Value) {
			if playing {
				problem()
			}
		})
		scope.on(audio, "ended", func(js.Value) {
			if playing {
				sync()
				pause()
			}
		})
	}
	for _, b := range buttons {
		scope.on(b, "click", func(js.Value) {
			pause()
			setText(note, "")
			for _, other := range buttons {
				other.Call("setAttribute", "aria-pressed", fmt.Sprint(other.Equal(b)))
			}
			cut = dataNumber(b, "cut-time")
			paint(start)
			playing = true
			stopButton.Set("disabled", false)
			began = now()
			if audio.Truthy() {
				waiting = audio.Get("readyState").Int() == 0
				if !waiting && audio.Get("duration").Float()+.001 < end {
					problem()
					return
				}
				seek(audio, start)
				version := serial
				promise := audio.Call("play")
				go func() {
					if _, err := jsutil.AwaitPromiseContext(scope.ctx, promise); err != nil && !scope.disposed && serial == version && playing {
						problem()
					}
				}()
			}
			frame = frames.RequestFrame(tick)
		})
	}
	scope.on(slider, "input", func(js.Value) { pause(); paint(slider.Get("valueAsNumber").Float()) })
	scope.on(stopButton, "click", func(js.Value) { pause() })
	scope.on(doc, "keydown", func(e js.Value) {
		if playing && e.Get("key").String() == "Escape" {
			pause()
		}
	})
	scope.on(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			pause()
		}
	})
	scope.on(js.Global(), "pagehide", func(js.Value) { pause() })
	paint(start)
	bar.Set("hidden", false)
	return func() { scope.Dispose(); pause() }
}
