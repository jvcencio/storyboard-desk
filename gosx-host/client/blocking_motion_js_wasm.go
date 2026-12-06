//go:build js && wasm

package main

import (
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/blockingflow"
)

// The GoSX transport owns playback and applies the scene clock. The range
// control seeks that transport and displays its state without a second timer.
func (ui *blockingClient) mountMotion() {
	slider := query(ui.root, "#shot-playhead")
	output := query(ui.root, "[data-shot-time]")
	first := query(ui.root, "[data-gosx-transport-action]")
	connect := func() {
		if ui.motion.Truthy() {
			return
		}
		gosx := js.Global().Get("__gosx")
		if !gosx.Truthy() || !gosx.Get("motion").Truthy() || gosx.Get("motion").Get("transport").Type() != js.TypeFunction {
			return
		}
		ui.motion = gosx.Get("motion").Call("transport", attr(first, "data-gosx-transport"))
		if !ui.motion.Truthy() {
			return
		}
		if at := slider.Get("valueAsNumber").Float(); at > 0 {
			ui.motion.Call("seek", at*1000)
		}
		duration := " / " + attr(slider, "max") + " s"
		ui.motionCallback = js.FuncOf(func(_ js.Value, args []js.Value) any {
			seconds := args[0].Get("time").Float() / 1000
			slider.Set("valueAsNumber", seconds)
			label := strconv.FormatFloat(seconds, 'f', 2, 64)
			slider.Call("setAttribute", "aria-valuetext", label+" seconds")
			setText(output, label+duration)
			return nil
		})
		ui.unsubscribe = ui.motion.Call("subscribe", ui.motionCallback)
		slider.Set("disabled", false)
	}
	connect()
	if !ui.motion.Truthy() {
		// GoSX enables its semantic buttons when its lazy transport mounts.
		callback := js.FuncOf(func(js.Value, []js.Value) any { connect(); return nil })
		observer := js.Global().Get("MutationObserver").New(callback)
		observer.Call("observe", first, map[string]any{"attributes": true, "attributeFilter": []any{"disabled"}})
		ui.motionCleanup = func() { observer.Call("disconnect"); callback.Release() }
	}
	ui.on(slider, "input", func(js.Value) {
		if ui.motion.Truthy() {
			ui.cancelMotionCapture()
			at := slider.Get("valueAsNumber").Float()
			ui.motion.Call("pause")
			ui.motion.Call("seek", at*1000)
		}
	})
	ui.on(query(ui.root, ".blocking-motion .shader-actions"), "click", func(e js.Value) {
		if closest(e.Get("target"), "[data-gosx-transport-action]").Truthy() {
			ui.cancelMotionCapture()
		}
	})
}

func (ui *blockingClient) cancelMotionCapture() {
	switch ui.flow.Capture() {
	case blockingflow.CaptureRequested, blockingflow.CaptureArmed, blockingflow.CaptureFraming:
		ui.apply(ui.flow.Changed())
	}
}
