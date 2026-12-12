//go:build js && wasm

package main

import (
	"context"
	"syscall/js"
)

// The engine coordinates independent controllers. Each controller owns its
// listeners and pending work; form drafts never share playback state.
type workspaceClient struct {
	doc       js.Value
	cancel    context.CancelFunc
	disposers []func()
	disposed  bool
}

func (ui *workspaceClient) mount() {
	ctx, cancel := context.WithCancel(context.Background())
	ui.cancel = cancel
	forms := mountFormState(ctx, ui.doc)
	ui.disposers = append(ui.disposers, forms.Dispose, mountCapabilities(ctx, ui.doc).Dispose, mountWorkbench(ctx, ui.doc).Dispose, mountBoardUX(ctx, ui.doc).Dispose, mountHostedPresence(ctx, ui.doc).Dispose, mountWebMCP(ctx, ui.doc).Dispose)
	if stage := query(ui.doc, "[data-blocking-editor]"); stage.Truthy() {
		ui.disposers = append(ui.disposers, mountBlocking(ctx, stage, forms).Dispose)
	}
	if finder := query(ui.doc, "[data-project-finder]"); finder.Truthy() {
		ui.disposers = append(ui.disposers, mountProjectFinder(ctx, finder))
	}
	if picker := query(ui.doc, "[data-view-picker]"); picker.Truthy() {
		ui.disposers = append(ui.disposers, mountViewPicker(ctx, picker))
	}
	if find := query(ui.doc, "#storyboard [data-find-tools]"); find.Truthy() {
		ui.disposers = append(ui.disposers, mountBoardFinder(ctx, closest(find, "#storyboard")))
	}
	if query(ui.doc, ".clip-tools").Truthy() {
		ui.disposers = append(ui.disposers, mountRangeTools(ctx, ui.doc))
	}
	if pending := query(ui.doc, "[data-planning-events]"); pending.Truthy() && js.Global().Get("EventSource").Type() == js.TypeFunction {
		scope := newEventScope(ctx)
		stream := js.Global().Get("EventSource").New(attr(pending, "data-planning-events"))
		scope.on(stream, "settled", func(js.Value) {
			stream.Call("close")
			if len(forms.dirty) == 0 {
				js.Global().Get("location").Call("reload")
				return
			}
			setText(pending, "Task finished. Save your draft, then refresh to see the result.")
		})
		ui.disposers = append(ui.disposers, func() { stream.Call("close"); scope.Dispose() })
	}
	if room := query(ui.doc, "[data-room-events]"); room.Truthy() {
		ui.disposers = append(ui.disposers, mountRoom(ctx, room, forms))
	}
	each(ui.doc, "[data-cloud-form]", func(form js.Value) {
		ui.disposers = append(ui.disposers, mountCloudControls(ctx, form).Dispose)
	})
	each(ui.doc, "[data-check-events]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountFileCheck(ctx, root))
	})
	each(ui.doc, "[data-review]", func(root js.Value) {
		if query(root, "[data-review-select]").Truthy() {
			ui.disposers = append(ui.disposers, mountCompactReview(ctx, root).Dispose)
		} else {
			ui.disposers = append(ui.disposers, mountReview(ctx, root).Dispose)
		}
	})
	if sketch := query(ui.doc, "[data-sketch-editor]"); sketch.Truthy() {
		if ctrl := mountSketch(ctx, sketch); ctrl != nil {
			ui.disposers = append(ui.disposers, ctrl.Dispose)
		}
	}
	if beatBoard := query(ui.doc, "[data-beat-board]"); beatBoard.Truthy() {
		if ctrl := mountCanvasBoard(ctx, beatBoard); ctrl != nil {
			ui.disposers = append(ui.disposers, ctrl.Dispose)
		}
	}
	each(ui.doc, "[data-cue-batch]", func(form js.Value) {
		ui.disposers = append(ui.disposers, mountCueChoices(ctx, form))
	})
	each(ui.doc, "[data-cue-browser]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountCueBrowser(ctx, root))
	})
	each(ui.doc, "section[data-audition]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountAudition(ctx, root))
	})
	each(ui.doc, "[data-episode-track]", func(bar js.Value) {
		ui.disposers = append(ui.disposers, mountEpisodeTrack(ctx, bar))
	})
	each(ui.doc, "[data-cut-player]", func(bar js.Value) {
		ui.disposers = append(ui.disposers, mountCutPlayer(ctx, bar))
	})
	each(ui.doc, "[data-take-pair]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountTakePair(ctx, root))
	})
	each(ui.doc, "[data-still-pair]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountStillPair(ctx, root))
	})
	each(ui.doc, "[data-cut-compare]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountCutComparison(ctx, root))
	})
	each(ui.doc, "[data-scene-performances]", func(root js.Value) {
		ui.disposers = append(ui.disposers, mountSceneAudio(ctx, root))
	})
	if musicCtrl := mountMusicAudition(ctx, ui.doc); musicCtrl != nil {
		ui.disposers = append(ui.disposers, musicCtrl.Dispose)
	}
	ui.doc.Get("body").Call("setAttribute", "data-editor-ready", "true")
}

func (ui *workspaceClient) Dispose() {
	if ui.disposed {
		return
	}
	ui.disposed = true
	ui.cancel()
	for i := len(ui.disposers) - 1; i >= 0; i-- {
		ui.disposers[i]()
	}
	ui.disposers = nil
}
