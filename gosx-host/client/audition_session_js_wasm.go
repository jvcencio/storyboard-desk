//go:build js && wasm

package main

import (
	"fmt"
	"slices"
	"strings"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

// Files stay in this browser tab. Loading a JSON file can only prepare a
// preview. It cannot tell the browser to open a path or fetch a recording.
func (d *songDesk) bindSession(pairs func() []audition.CuePair, restore func(audition.Session)) func() {
	panel := query(d.root, "[data-session]")
	find := func(key string) js.Value { return query(panel, "[data-session-"+key+"]") }
	input, preview, lines := find("file"), find("preview"), find("lines")
	apply, cancel, undo := find("apply"), find("cancel"), find("undo")
	info, download, status := find("info"), find("download"), find("status")
	fit := query(panel, "[data-live-fit]")
	payload := query(fit, "[name=timings]")
	reader := js.Global().Get("FileReader").New()
	track := func(t *songTake) audition.TakeState {
		return audition.TakeState{Name: t.file, SHA256: t.fingerprint, Duration: t.duration, Start: t.offset, Timings: t.raw}
	}
	current := func() audition.Session {
		return audition.Session{A: track(d.takes[0]), B: track(d.takes[1]), Manual: slices.Clone(pairs())}
	}
	same := func(a, b audition.Session) bool { return a.A == b.A && a.B == b.B && slices.Equal(a.Manual, b.Manual) }
	var pending, before, after, shown *audition.Session
	clear := func() {
		pending = nil
		if reader.Get("readyState").Int() == 1 {
			reader.Call("abort")
		}
		preview.Set("hidden", true)
		apply.Set("hidden", true)
		cancel.Set("hidden", true)
		setText(lines, "")
		setText(find("a"), "")
		setText(find("b"), "")
		setText(status, "")
	}
	refresh := func() {
		if pending == nil && after == nil && !panel.Get("open").Bool() {
			return
		}
		s := current()
		if after != nil && !same(*after, s) {
			before, after = nil, nil
			undo.Set("hidden", true)
			if pending == nil {
				setText(status, "")
			}
		}
		busy := d.takes[0].checking || d.takes[1].checking
		if pending != nil {
			err := pending.Match(s.A, s.B)
			apply.Set("hidden", busy || err != nil || d.active == nil)
			switch {
			case busy:
				setText(status, "Checking the audio fingerprints…")
			case err != nil:
				setText(status, err.Error())
			case d.active == nil:
				setText(status, "Select a take to continue.")
			default:
				setText(status, fmt.Sprintf("Both recordings match. Restoring replaces the cue lists and picture starts in this tab. Manual pairs in this file · %d", len(pending.Manual)))
			}
		}
		if !panel.Get("open").Bool() || shown != nil && same(s, *shown) {
			return
		}
		shown = &s
		fit.Set("hidden", true)
		payload.Set("value", "")
		hideDownload(download)
		switch {
		case s.A.Duration == 0 || s.B.Duration == 0:
			setText(info, "Choose two recordings, or open a comparison to see which files you need.")
		case busy:
			shown = nil
			setText(info, "Checking the audio fingerprints…")
		default:
			data, err := s.Encode()
			if err != nil {
				setText(info, err.Error())
				return
			}
			if s.A.SHA256 != s.B.SHA256 {
				a, _ := audition.Parse(s.A.Timings, s.A.Duration)
				b, _ := audition.Parse(s.B.Timings, s.B.Duration)
				if n := len(audition.Compare(a, b, s.Manual).Pairs); n >= 3 && n <= 100 {
					payload.Set("value", string(data))
					fit.Set("hidden", false)
				}
			}
			blob := js.Global().Get("Blob").New([]any{string(data)}, map[string]any{"type": "application/json"})
			offerDownload(download, blob, "song-comparison.json")
			setText(info, "Reopen with the same audio in slots A and B. Each recording must have a fingerprint.")
		}
	}
	d.on(panel, "toggle", func(js.Value) {
		if !panel.Get("open").Bool() {
			shown = nil
			hideDownload(download)
			return
		}
		refresh()
	})
	d.on(input, "change", func(js.Value) {
		clear()
		if input.Get("files").Length() == 0 {
			return
		}
		file := input.Get("files").Index(0)
		input.Set("value", "")
		if file.Get("size").Float() > audition.MaxSheetBytes {
			setText(status, "Choose an audition JSON file up to 2 MB.")
			return
		}
		setText(status, "Reading comparison…")
		reader.Call("readAsArrayBuffer", file)
	})
	d.on(reader, "error", func(js.Value) { setText(status, "Could not read this file. Both takes are unchanged.") })
	d.on(reader, "load", func(js.Value) {
		data := js.Global().Get("Uint8Array").New(reader.Get("result"))
		b := make([]byte, data.Length())
		js.CopyBytesToGo(b, data)
		s, e := audition.DecodeSession(b)
		if e != nil {
			setText(status, e.Error()+" Both takes are unchanged.")
			return
		}
		pending = &s
		preview.Set("hidden", false)
		cancel.Set("hidden", false)
		var text strings.Builder
		for i, t := range []audition.TakeState{s.A, s.B} {
			slot := []string{"A", "B"}[i]
			card := find(strings.ToLower(slot))
			cues, _ := audition.Parse(t.Timings, t.Duration)
			title := card.Get("ownerDocument").Call("createElement", "strong")
			setText(title, slot+" · "+t.Name)
			card.Call("replaceChildren", title, fmt.Sprintf("%s s · Cues · %d · Picture starts at %s s", audition.Seconds(t.Duration), len(cues), audition.Seconds(t.Start)))
			fmt.Fprintf(&text, "Take %s\n%s\n\n", slot, t.Timings)
		}
		for _, p := range s.Manual {
			fmt.Fprintf(&text, "A %s s · %s ↔ B %s s · %s\n", audition.Seconds(p.A.At), p.A.Label, audition.Seconds(p.B.At), p.B.Label)
		}
		setText(lines, strings.TrimSpace(text.String()))
		refresh()
	})
	d.on(cancel, "click", func(js.Value) { clear() })
	d.on(apply, "click", func(js.Value) {
		s := current()
		if pending == nil || d.active == nil || apply.Get("hidden").Bool() || pending.Match(s.A, s.B) != nil {
			return
		}
		data := *pending
		clear()
		before, after = nil, nil
		restore(data)
		result := current()
		before, after = &s, &result
		undo.Set("hidden", false)
		setText(status, "Both takes restored in this tab. Undo is available until you change the timings, pairs or audio.")
	})
	d.on(undo, "click", func(js.Value) {
		if after == nil || before == nil || d.active == nil || !same(*after, current()) {
			return
		}
		data := *before
		clear()
		before, after = nil, nil
		undo.Set("hidden", true)
		restore(data)
		setText(status, "Previous timings and pairs restored.")
	})
	return refresh
}
