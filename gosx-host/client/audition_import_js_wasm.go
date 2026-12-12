//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

// One local reader per desk. Switching takes, changing the offset or editing
// the sheet invalidates even a partially read file. No file is sent to Go's
// HTTP handler and nothing changes until the user applies the preview.
func (d *songDesk) bindCueFile() {
	input := query(d.root, "[data-cue-file]")
	status := query(d.root, "[data-import-status]")
	apply := query(d.root, "[data-apply-cues]")
	undo := query(d.root, "[data-undo-import]")
	lines := query(d.root, "[data-import-lines]")
	reader := js.Global().Get("FileReader").New()
	var filename string
	var preview audition.TimingSheet
	var previous audition.TimingSheet
	clear := func() {
		if reader.Get("readyState").Int() == 1 {
			reader.Call("abort")
		}
		apply.Set("hidden", true)
		undo.Set("hidden", true)
		lines.Set("hidden", true)
		setText(lines, "")
		setText(status, "")
		filename = ""
		preview = audition.TimingSheet{}
		previous = audition.TimingSheet{}
	}
	d.resetImport = func() {
		clear()
		input.Set("disabled", d.active == nil || d.active.checking)
		input.Set("value", "")
	}
	d.on(input, "change", func(js.Value) {
		clear()
		if d.active == nil || input.Get("files").Length() == 0 {
			return
		}
		file := input.Get("files").Index(0)
		if file.Get("size").Float() > audition.MaxSheetBytes {
			setText(status, "Choose a timing file up to 2 MB.")
			return
		}
		filename = file.Get("name").String()
		setText(status, "Checking timings…")
		reader.Call("readAsArrayBuffer", file)
	})
	d.on(reader, "error", func(js.Value) { setText(status, "Unable to read this file. Your cues are unchanged.") })
	d.on(reader, "load", func(js.Value) {
		t := d.active
		if t == nil || filename == "" {
			return
		}
		data := js.Global().Get("Uint8Array").New(reader.Get("result"))
		b := make([]byte, data.Length())
		js.CopyBytesToGo(b, data)
		result, e := audition.ReadSheet(string(b), filename, t.file, t.duration, t.offset, t.fingerprint)
		if e != nil {
			setText(status, e.Error()+" Your cues are unchanged.")
			return
		}
		preview = result
		label := "cues"
		if preview.Count == 1 {
			label = "cue"
		}
		match := "Check by ear. "
		if result.MatchedAudio {
			match = "Audio matches. "
		}
		setText(status, strings.TrimSpace(match+fmt.Sprintf("%s · %d %s · Picture starts at %s s. This will replace the timings for take %s only. %s", filename, preview.Count, label, audition.Seconds(preview.Offset), t.name, preview.Note)))
		cues, _ := audition.Parse(preview.Text, t.duration)
		var summary strings.Builder
		for i, c := range cues {
			if i > 0 {
				summary.WriteString("\n\n")
			}
			fmt.Fprintf(&summary, "%s s · %s\n%s", audition.Seconds(c.At), c.Label, audition.Position(d.shots, c.At-preview.Offset))
		}
		setText(lines, summary.String())
		lines.Set("scrollTop", 0)
		lines.Set("hidden", false)
		apply.Set("hidden", false)
	})
	d.on(apply, "click", func(js.Value) {
		if d.active == nil || preview.Count == 0 {
			return
		}
		before := audition.TimingSheet{Text: d.active.raw, Offset: d.active.offset}
		d.active.raw = preview.Text
		d.timings.Set("value", preview.Text)
		d.setOffset(preview.Offset)
		previous = before
		undo.Set("hidden", false)
		setText(status, "Timings applied to take "+d.active.name+". Undo before editing, choosing a file or switching takes.")
	})
	d.on(undo, "click", func(js.Value) {
		if d.active == nil || undo.Get("hidden").Bool() {
			return
		}
		d.active.raw = previous.Text
		d.timings.Set("value", previous.Text)
		d.setOffset(previous.Offset)
		setText(status, "Restored the previous timings and picture start for take "+d.active.name+".")
	})
}
