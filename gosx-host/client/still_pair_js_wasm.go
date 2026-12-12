//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"syscall/js"
)

// The two original images stay mounted. Switching views never touches a
// selection or a draft, and changing zoom keeps the same center in sight.
func mountStillPair(parent context.Context, root js.Value) func() {
	scope := newEventScope(parent)
	view := query(root, ".still-viewport")
	frame := query(root, ".still-frame")
	slider := query(root, "[data-still-slider]")
	zoom := query(root, "[data-still-zoom]")
	status := query(root, "[data-still-status]")
	var images, buttons []js.Value
	each(frame, "img", func(img js.Value) { images = append(images, img) })
	if len(images) != 2 {
		return scope.Dispose
	}
	describe := func(js.Value) {
		for i, img := range images {
			if !img.Get("complete").Bool() {
				continue
			}
			w, h := img.Get("naturalWidth").Int(), img.Get("naturalHeight").Int()
			if w == 0 || h == 0 {
				setText(status, "A take could not load. Use Check source files in Readiness to inspect the original.")
				return
			}
			setText(query(root, "[data-still-size="+[]string{"A", "B"}[i]+"]"), fmt.Sprintf(" · %d × %d", w, h))
		}
		a, b := images[0], images[1]
		if !a.Get("complete").Bool() || !b.Get("complete").Bool() {
			return
		}
		message := "Compare the full frame or zoom and scroll to inspect details."
		if a.Get("naturalWidth").Int()*b.Get("naturalHeight").Int() != b.Get("naturalWidth").Int()*a.Get("naturalHeight").Int() {
			message = "These takes have different aspect ratios. Both are centered with their original proportions."
		}
		setText(status, message)
	}
	for _, img := range images {
		scope.on(img, "load", describe)
		scope.on(img, "error", describe)
	}
	describe(js.Undefined())
	each(root, "[data-still-mode]", func(button js.Value) {
		buttons = append(buttons, button)
		scope.on(button, "click", func(js.Value) {
			root.Call("setAttribute", "data-still-pair", attr(button, "data-still-mode"))
			for _, other := range buttons {
				other.Call("setAttribute", "aria-pressed", strconv.FormatBool(button.Equal(other)))
			}
		})
	})
	divider := func(js.Value) {
		offset := slider.Get("value").String()
		frame.Get("style").Call("setProperty", "--split", offset+"%")
		slider.Call("setAttribute", "aria-valuetext", offset+"% take A")
	}
	scope.on(slider, "input", divider)
	divider(js.Undefined())
	move := func(e js.Value) {
		box := frame.Call("getBoundingClientRect")
		percent := 100 * (e.Get("clientX").Float() - box.Get("left").Float()) / max(1, box.Get("width").Float())
		slider.Set("value", math.Round(max(0, min(100, percent))))
		divider(e)
	}
	// At higher magnification the viewport remains a native pan surface.
	scope.on(frame, "pointerdown", func(e js.Value) {
		if attr(root, "data-still-pair") != "split" || zoom.Get("value").String() != "1" || !e.Get("isPrimary").Bool() || e.Get("button").Int() != 0 {
			return
		}
		frame.Call("setPointerCapture", e.Get("pointerId"))
		move(e)
	})
	scope.on(frame, "pointermove", func(e js.Value) {
		if frame.Call("hasPointerCapture", e.Get("pointerId")).Bool() {
			move(e)
		}
	})
	magnify := func(js.Value) {
		width, height := view.Get("clientWidth").Float(), view.Get("clientHeight").Float()
		x := (view.Get("scrollLeft").Float() + width/2) / max(1, view.Get("scrollWidth").Float())
		y := (view.Get("scrollTop").Float() + height/2) / max(1, view.Get("scrollHeight").Float())
		frame.Get("style").Call("setProperty", "--scale", zoom.Get("value").String())
		root.Call("toggleAttribute", "data-magnified", zoom.Get("value").String() != "1")
		view.Set("scrollLeft", x*view.Get("scrollWidth").Float()-width/2)
		view.Set("scrollTop", y*view.Get("scrollHeight").Float()-height/2)
	}
	scope.on(zoom, "change", magnify)
	magnify(js.Undefined())
	return scope.Dispose
}
