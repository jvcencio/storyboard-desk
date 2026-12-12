//go:build js && wasm

package main

import (
	"context"
	"sort"
	"syscall/js"

	"m31labs.dev/gosx/client/jsutil"
)

func mountEpisodeTrack(parent context.Context, bar js.Value) func() {
	scope := newEventScope(parent)
	root := closest(bar, "#episode")
	audio := query(bar, "audio")
	status := query(bar, "[data-episode-status]")
	find := query(bar, "[data-find-current]")
	var rows []js.Value
	var ends []float64
	each(root, ".episode-row", func(node js.Value) { rows = append(rows, node); ends = append(ends, dataNumber(node, "end")) })
	current := -1
	pending := -1.0
	sync := func(js.Value) {
		at := audio.Get("currentTime").Float()
		i := sort.Search(len(ends), func(i int) bool { return ends[i] > at })
		if current == i {
			return
		}
		if current >= 0 && current < len(rows) {
			rows[current].Call("removeAttribute", "aria-current")
		}
		current = i
		if i < len(rows) {
			rows[i].Call("setAttribute", "aria-current", "true")
			setText(find, "Find shot "+attr(rows[i], "data-number"))
			find.Set("disabled", false)
			setText(status, "")
		} else {
			setText(find, "After picture")
			find.Set("disabled", true)
			setText(status, "The remaining song has no planned shots.")
		}
	}
	for _, event := range []string{"timeupdate", "seeked", "play", "ended"} {
		scope.on(audio, event, sync)
	}
	scope.on(audio, "loadedmetadata", func(js.Value) {
		if pending >= 0 {
			seek(audio, pending)
			pending = -1
		}
	})
	scope.on(audio, "error", func(js.Value) { setText(status, "Recording unavailable. Check source files in Readiness.") })
	scope.on(find, "click", func(js.Value) {
		sync(js.Undefined())
		if current < len(rows) {
			rows[current].Call("scrollIntoView", map[string]any{"block": "start"})
		}
	})
	scope.on(root, "click", func(e js.Value) {
		button := closest(e.Get("target"), "[data-play-at]")
		if !button.Truthy() {
			return
		}
		at := dataNumber(button, "play-at")
		if audio.Get("readyState").Int() == 0 {
			pending = at
		}
		seek(audio, at)
		promise := audio.Call("play")
		go func() {
			// A quick pause or second cue can cancel play before it resolves.
			// The error event above handles actual source failures.
			_, _ = jsutil.AwaitPromiseContext(scope.ctx, promise)
		}()
	})
	return func() { scope.Dispose(); audio.Call("pause") }
}
