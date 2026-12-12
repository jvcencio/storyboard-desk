//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"unicode/utf8"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func (d *songDesk) bindDraft() {
	root := query(d.root, "[data-song-draft]")
	results := query(root, "[data-plan-result]")
	submit := query(root, "[type=submit]")
	download := query(root, "[data-draft-download]")
	data := query(root, "[name=template]")
	rows := query(root, "[data-plan-rows]")
	notice := query(root, "[data-plan-notice]")
	minimum := query(root, "[data-shot-min]")
	aspect := query(root, "[name=draft_aspect]")
	labels := query(root, "[data-with-labels]")
	audio := query(root, "[data-song-copy]")
	d.bindSongCopy(audio)
	var url string
	d.clearDraft = func() {
		if url != "" {
			releaseObjectURL(url)
			url = ""
			download.Call("removeAttribute", "href")
			submit.Set("disabled", true)
			results.Set("hidden", true)
			data.Set("value", "")
			setText(rows, "")
			audio.Set("open", false)
			query(audio, "button").Set("disabled", true)
			setText(query(audio, "[data-copy-status]"), "")
		}
		setText(notice, "")
	}
	d.on(root, "change", func(js.Value) { d.clearDraft() })
	d.on(query(root, "[data-plan-shots]"), "click", func(js.Value) {
		d.clearDraft()
		t := d.active
		if t == nil || len(t.cues) == 0 {
			setText(notice, "Choose a take with valid cues first.")
			return
		}
		ms, _ := strconv.ParseInt(minimum.Get("value").String(), 10, 64)
		duration := t.duration
		if d.working.duration > 0 {
			duration = d.working.duration
		}
		draft, e := audition.DraftBoard(duration, ms, t.cues, aspect.Get("value").String(), labels.Get("checked").Bool())
		if e != nil {
			setText(notice, e.Error())
			return
		}
		json := js.Global().Get("JSON").Call("stringify", draft.Template(), js.Null(), 2).String()
		if len(json) > 512*1024 {
			setText(notice, "The template is too large. Turn off labels or shorten the list.")
			return
		}
		doc := root.Get("ownerDocument")
		list := doc.Call("createDocumentFragment")
		add := func(values ...string) {
			row := doc.Call("createElement", "div")
			for _, s := range values {
				cell := doc.Call("createElement", "span")
				setText(cell, s)
				row.Call("appendChild", cell)
			}
			list.Call("appendChild", row)
		}
		add("Shot", "Start", "Length", "Title or sound notes")
		for i, shot := range draft.Shots {
			text := shot.Sound
			if text == "" {
				text = shot.Title
			}
			add(fmt.Sprintf("%03d", (i+1)*10), audition.Seconds(shot.Start)+" s", fmt.Sprintf("%.3f s", shot.Duration), text)
		}
		rows.Call("appendChild", list)
		blob := js.Global().Get("Blob").New([]any{json}, map[string]any{"type": "application/json"})
		url = js.Global().Get("URL").Call("createObjectURL", blob).String()
		count := len(draft.Shots)
		unit := "shots"
		if count == 1 {
			unit = "shot"
		}
		setText(notice, fmt.Sprintf("Take %s · %d %s · %s s from the start of the song. The current board stays unchanged.", t.name, count, unit, audition.Seconds(duration)))
		results.Call("setAttribute", "data-plan-duration", strconv.FormatInt(duration, 10))
		download.Set("href", url)
		data.Set("value", json)
		submit.Set("disabled", false)
		results.Set("hidden", false)
		d.refreshSongCopy()
	})
}

// Select exactly one source. A saved project track can be heard here but
// is never fetched for this form. No path or project ID is submitted.
type boardWAV struct {
	blob                js.Value
	name, hash, example string
	duration            int64
}

func (d *songDesk) boardRecording() (boardWAV, string) {
	t, w := d.active, d.working
	var a boardWAV
	if t == nil || len(t.cues) == 0 {
		return a, "Preview a take with cues first."
	}
	switch {
	case w.blob.Truthy():
		a = boardWAV{blob: w.blob, name: w.name, hash: w.hash, duration: w.duration}
	case t.wave.blob.Truthy() && strings.HasSuffix(strings.ToLower(t.file), ".mp3"):
		return a, "Make a working WAV above, then preview your shots again. You can also choose an original PCM WAV."
	case t.wave.blob.Truthy() && strings.HasSuffix(strings.ToLower(t.file), ".wav"):
		a = boardWAV{blob: t.wave.blob, name: t.file, hash: t.fingerprint, duration: t.duration}
	case strings.HasPrefix(attr(t.player, "src"), "/lab-audio/"):
		a = boardWAV{example: attr(t.player, "src"), name: t.file, hash: t.fingerprint, duration: t.duration}
	default:
		return a, "Choose a local PCM WAV up to 64 MiB, an example or a working WAV. Saved project tracks stay on their boards."
	}
	if t.checking && !w.blob.Truthy() {
		return a, "Checking the selected audio…"
	}
	if a.hash == "" {
		return a, "Cannot verify this file. Choose a PCM WAV up to 64 MiB."
	}
	if attr(query(d.root, "[data-plan-result]"), "data-plan-duration") != strconv.FormatInt(a.duration, 10) {
		return a, "The working WAV has a slightly different length. Preview the shots again."
	}
	if query(d.root, "[data-with-labels]").Get("checked").Bool() {
		for i, c := range t.cues {
			if utf8.RuneCountInString(c.Label) > 100 {
				return a, fmt.Sprintf("Shorten cue %d to 100 characters or turn off labels.", i+1)
			}
		}
	}
	return a, ""
}

func (d *songDesk) refreshSongCopy() {
	if query(d.root, "[data-plan-result]").Get("hidden").Bool() {
		return
	}
	root := query(d.root, "[data-song-copy]")
	a, msg := d.boardRecording()
	query(root, "button").Set("disabled", msg != "")
	if msg == "" {
		labels := "Cues get numbers. Your labels stay in this tab."
		if query(d.root, "[data-with-labels]").Get("checked").Bool() {
			labels = "Includes your cue labels."
		}
		msg = fmt.Sprintf("Copy %s and %d cue times to a separate board in this temporary lab. %s The original board and picture offset stay here.", a.name, len(d.active.cues), labels)
	}
	setText(query(root, "[data-copy-status]"), msg)
}

func (d *songDesk) bindSongCopy(root js.Value) {
	form := query(root, "form")
	d.on(form, "formdata", func(e js.Value) {
		if query(d.root, "[data-plan-result]").Get("hidden").Bool() {
			return
		}
		a, msg := d.boardRecording()
		if msg != "" {
			return
		}
		data := e.Get("formData")
		labels := query(d.root, "[data-with-labels]").Get("checked").Bool()
		markers := make([]any, len(d.active.cues))
		for i, c := range d.active.cues {
			m := map[string]any{"At": c.At}
			if labels {
				m["Label"] = c.Label
			}
			markers[i] = m
		}
		data.Call("append", "markers", js.Global().Get("JSON").Call("stringify", markers))
		data.Call("append", "labels", strconv.FormatBool(labels))
		data.Call("append", "aspect", query(d.root, "[name=draft_aspect]").Get("value"))
		data.Call("append", "minimum_ms", query(d.root, "[data-shot-min]").Get("value"))
		data.Call("append", "duration_ms", strconv.FormatInt(a.duration, 10))
		data.Call("append", "sha256", a.hash)
		if a.example != "" {
			data.Call("append", "example", a.example)
		} else {
			data.Call("append", "recording", a.blob, a.name)
		}
	})
}
