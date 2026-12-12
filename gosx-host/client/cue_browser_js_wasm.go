//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"strings"
	"syscall/js"

	"m31labs.dev/gosx/client/jsutil"
	"m31labs.dev/gosx/game/host"
)

func mountCueBrowser(ctx context.Context, root js.Value) func() {
	scope := newEventScope(ctx)
	container := root.Get("parentElement")
	player := query(container, "audio")
	if attr(container, "id") == "song-cues" {
		player = query(container.Get("parentElement"), "audio")
	}
	input, status := query(root, "input"), query(root, "[role=status]")
	list := query(root, "ul")
	type entry struct {
		node   js.Value
		search string
		hidden bool
	}
	var rows []entry
	searchText := func(row js.Value) string {
		return strings.ToLower(query(row, "button").Get("textContent").String()) + " " + attr(row, "data-at") + " " + attr(row, "data-until")
	}
	each(list, "li", func(row js.Value) {
		button := query(row, "button")
		if !player.Truthy() {
			button.Set("disabled", true)
		}
		rows = append(rows, entry{node: row, search: searchText(row)})
	})
	if selected := query(list, "[aria-current]"); selected.Truthy() {
		list.Set("scrollTop", selected.Get("offsetTop").Int()-list.Get("offsetTop").Int())
	}
	filter := func(js.Value) {
		terms := strings.Fields(strings.ToLower(input.Get("value").String()))
		visible := 0
		for i := range rows {
			row := &rows[i]
			show := true
			for _, term := range terms {
				if !strings.Contains(row.search, term) {
					show = false
					break
				}
			}
			if row.hidden == show {
				row.node.Set("hidden", !show)
				row.hidden = !show
			}
			if show {
				visible++
			}
		}
		setText(status, fmt.Sprintf("%d of %d cues", visible, len(rows)))
	}
	scope.on(input, "input", filter)
	if planner := closest(root, "#gap-plan"); planner.Truthy() {
		// Renaming a draft section must also rename its listening control.
		for i := range rows {
			row := &rows[i]
			field := query(planner, fmt.Sprintf("[name=label%d]", i))
			if !field.Truthy() {
				break
			}
			scope.on(field, "input", func(js.Value) {
				setText(query(row.node, "button span"), field.Get("value").String())
				row.search = searchText(row.node)
				filter(js.Undefined())
			})
		}
	}
	scope.on(input, "keydown", func(e js.Value) {
		if e.Get("key").String() == "Enter" && !e.Get("isComposing").Bool() {
			if b := query(list, "li:not([hidden]) button"); b.Truthy() {
				b.Call("focus")
			}
		}
	})
	if !player.Truthy() {
		setText(status, "Recording unavailable")
		return scope.Dispose
	}
	each(container, "[data-use-time]", func(btn js.Value) {
		btn.Set("hidden", false)
		scope.on(btn, "click", func(js.Value) {
			player.Call("pause")
			field := query(container, "[name="+attr(btn, "data-use-time")+"]")
			field.Set("value", fmt.Sprintf("%.3f", player.Get("currentTime").Float()))
			field.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
		})
	})
	var playing js.Value
	preview := query(container, "[data-listen-draft]")
	notice := query(container, "[data-listen-notice]")
	frames := host.NewFrameSourceJS()
	frame := -1
	until := 0.
	generation := 0
	pendingStart := -1.
	stop := func() {
		generation++
		pendingStart = -1
		if playing.Truthy() {
			if playing.Equal(preview) {
				setText(preview, "Listen to draft")
			}
			playing.Call("removeAttribute", "data-playing")
			playing = js.Undefined()
		}
		if frame >= 0 {
			frames.CancelFrame(frame)
			frame = -1
		}
	}
	var tick func(float64)
	tick = func(float64) {
		frame = -1
		if scope.disposed || player.Get("paused").Bool() {
			stop()
			return
		}
		if pendingStart < 0 && !player.Get("seeking").Bool() && player.Get("currentTime").Float() >= until {
			player.Call("pause")
			seek(player, until)
			stop()
			return
		}
		frame = frames.RequestFrame(tick)
	}
	// Competing seeks can leave a PCM decoder waiting at the previous
	// buffer boundary. Finish the in-flight seek, then use only the latest.
	applySeek := func(js.Value) {
		if pendingStart < 0 || player.Get("readyState").Int() == 0 || player.Get("seeking").Bool() {
			return
		}
		start := pendingStart
		pendingStart = -1
		if player.Get("currentTime").Float() != start {
			seek(player, start)
		}
	}
	scope.on(player, "loadedmetadata", applySeek)
	scope.on(player, "seeked", applySeek)
	play := func(row js.Value, start, end float64) {
		if playing.Equal(row) && !player.Get("paused").Bool() {
			player.Call("pause")
			stop()
			return
		}
		stop()
		each(root.Get("ownerDocument"), "audio", func(other js.Value) {
			if !other.Equal(player) {
				other.Call("pause")
			}
		})
		if player.Get("error").Truthy() {
			setText(status, "Recording unavailable. Check source files in Readiness.")
			return
		}
		until = end
		pendingStart = start
		applySeek(js.Undefined())
		request := generation
		promise := player.Call("play")
		playing = row
		row.Call("setAttribute", "data-playing", "true")
		if row.Equal(preview) {
			setText(preview, "Pause draft")
		}
		// Pause, rapid cue changes and switching recordings can interrupt
		// play() before it resolves. Only the active request owns the timer.
		go func() {
			_, err := jsutil.AwaitPromiseContext(scope.ctx, promise)
			if scope.disposed || generation != request {
				return
			}
			if err != nil {
				if !strings.Contains(err.Error(), "AbortError") {
					setText(status, "Playback could not start. Check the recording and try again.")
				}
				stop()
				return
			}
			if end > start {
				tick(0)
			}
		}()
	}
	scope.on(list, "click", func(e js.Value) {
		btn := closest(e.Get("target"), "button")
		if btn.Truthy() {
			row := btn.Get("parentElement")
			play(row, dataNumber(row, "at"), dataNumber(row, "until"))
		}
	})
	if preview.Truthy() {
		preview.Set("hidden", false)
		from, to := query(container, "[name=start_seconds]"), query(container, "[name=end_seconds]")
		scope.on(preview, "click", func(js.Value) {
			duration := player.Get("duration").Float()
			start, end := from.Get("valueAsNumber").Float(), 0.
			if to.Get("value").String() != "" {
				end = to.Get("valueAsNumber").Float()
			}
			if !finite(duration) || !finite(start) || start < 0 || start >= duration || to.Get("value").String() != "" && (!finite(end) || end <= start || end > duration) {
				setText(notice, "Choose a start inside the recording and a later end, or clear the end.")
				return
			}
			setText(notice, "")
			play(preview, start, end)
		})
		for _, el := range []js.Value{from, to} {
			scope.on(el, "input", func(js.Value) {
				setText(notice, "")
				if playing.Equal(preview) {
					player.Call("pause")
					stop()
				}
			})
		}
	}
	scope.on(root.Get("ownerDocument"), "visibilitychange", func(js.Value) {
		if playing.Truthy() && root.Get("ownerDocument").Get("hidden").Bool() {
			player.Call("pause")
			stop()
		}
	})
	scope.on(player, "error", func(js.Value) { stop(); setText(status, "Recording unavailable. Check source files in Readiness.") })
	scope.on(player, "pause", func(js.Value) {
		if player.Get("paused").Bool() {
			stop()
		}
	})
	scope.on(player, "ended", func(js.Value) {
		if player.Get("ended").Bool() {
			stop()
		}
	})
	return func() { stop(); scope.Dispose(); player.Call("pause") }
}
