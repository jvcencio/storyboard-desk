//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

// Caption files are short-lived local downloads. Invalidate both formats on
// every cue, track, alignment or option change, including a failed edit.
func (d *songDesk) bindCaptionDraft() {
	panel := query(d.root, "[data-caption-draft]")
	start := query(panel, "[data-caption-source]")
	hold := query(panel, "[data-caption-hold]")
	button := query(panel, "[data-caption-preview]")
	status := query(panel, "[data-caption-status]")
	lines := query(panel, "[data-caption-lines]")
	srt := query(panel, "[data-caption-srt]")
	vtt := query(panel, "[data-caption-vtt]")
	d.resetCaptions = func() {
		hideDownload(srt)
		hideDownload(vtt)
		setText(lines, "")
		lines.Set("hidden", true)
		ready := d.active != nil && len(d.active.cues) > 0
		button.Set("disabled", !ready)
		if ready {
			setText(status, "")
		} else {
			setText(status, "Choose a take and enter valid cue times first.")
		}
	}
	d.resetCaptions()
	d.on(panel, "change", func(js.Value) { d.resetCaptions() })
	d.on(button, "click", func(js.Value) {
		d.resetCaptions()
		t := d.active
		if t == nil || len(t.cues) == 0 {
			return
		}
		offset, length := int64(0), t.duration
		source := start.Get("value").String()
		if source == "picture" {
			offset = t.offset
			length = d.shots[len(d.shots)-1].End
		}
		maxHold, _ := strconv.ParseInt(hold.Get("value").String(), 10, 64)
		result, e := audition.DraftCaptions(t.cues, t.duration, offset, length, maxHold)
		if e != nil {
			setText(status, e.Error())
			return
		}
		summary := fmt.Sprintf("Take %s · %d of %d cues · Zero at %s s in the song.", t.name, result.Count, len(t.cues), audition.Seconds(offset))
		if result.Skipped > 0 {
			summary += fmt.Sprintf(" %d outside picture.", result.Skipped)
		}
		if result.Brief > 0 {
			summary += fmt.Sprintf(" Check %d under half a second.", result.Brief)
		}
		setText(status, summary)
		setText(lines, result.SRT)
		lines.Set("hidden", false)
		lines.Set("scrollTop", 0)
		name := "captions-" + t.name + "-" + source
		blob := func(text, mime string) js.Value {
			return js.Global().Get("Blob").New([]any{text}, map[string]any{"type": mime + ";charset=utf-8"})
		}
		offerDownload(srt, blob(result.SRT, "application/x-subrip"), name+".srt")
		offerDownload(vtt, blob(result.VTT, "text/vtt"), name+".vtt")
	})
}
