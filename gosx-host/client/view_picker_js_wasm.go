//go:build js && wasm

package main

import (
	"context"
	"strconv"
	"syscall/js"
)

// Keep the view strip reachable on narrow screens. Adjust its horizontal
// scroll only, leaving the page and any deep link at their original position.
func mountViewPicker(ctx context.Context, root js.Value) func() {
	scope := newEventScope(ctx)
	button, tabs := query(root, "button"), query(root, "nav")
	active := query(tabs, ".active")
	expanded := false
	fit := func() {
		if expanded {
			return
		}
		button.Set("hidden", true)
		button.Set("hidden", tabs.Get("scrollWidth").Int() <= tabs.Get("clientWidth").Int()+1)
		if !active.Truthy() {
			return
		}
		left, width, view := active.Get("offsetLeft").Int(), active.Get("offsetWidth").Int(), tabs.Get("clientWidth").Int()
		start := tabs.Get("scrollLeft").Int()
		if left < start || left+width > start+view {
			tabs.Set("scrollLeft", max(0, left-max(0, (view-width)/2)))
		}
	}
	toggle := func(open bool) {
		expanded = open
		root.Get("classList").Call("toggle", "expanded", open)
		button.Call("setAttribute", "aria-expanded", strconv.FormatBool(open))
		if open {
			setText(button, "Close")
			tabs.Set("scrollLeft", 0)
		} else {
			setText(button, "All views")
			tabs.Set("scrollTop", 0)
			fit()
		}
	}
	scope.on(button, "click", func(js.Value) { toggle(!expanded) })
	scope.on(root, "keydown", func(e js.Value) {
		if expanded && e.Get("key").String() == "Escape" {
			e.Call("preventDefault")
			toggle(false)
			if button.Get("hidden").Bool() {
				if active.Truthy() {
					active.Call("focus")
				}
			} else {
				button.Call("focus")
			}
		}
	})
	scope.on(js.Global(), "resize", func(js.Value) { fit() })
	fit()
	return scope.Dispose
}
