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

// The bar plan belongs to this browser take. It never rewrites the cue
// editor or a saved session, even when it supplies the new board's cues.
type barInputs struct{ first, bpm, beats, every string }

func (d *songDesk) bindDraft() {
	root := query(d.root, "[data-song-draft]")
	results := query(root, "[data-plan-result]")
	submit := query(root, "[type=submit]")
	download := query(root, "[data-draft-download]")
	guides := query(root, ".draft-guides")
	csv, srt := query(guides, "[data-guide-csv]"), query(guides, "[data-guide-srt]")
	var plan audition.Draft
	offerGuides := func() {
		if !guides.Get("open").Bool() || len(plan.Shots) == 0 || attr(csv, "href") != "" {
			return
		}
		table, overlay := plan.CutGuides()
		blob := func(s, mime string) js.Value {
			return js.Global().Get("Blob").New([]any{s}, map[string]any{"type": mime + ";charset=utf-8"})
		}
		offerDownload(csv, blob(table, "text/csv"), "shot-list.csv")
		offerDownload(srt, blob(overlay, "application/x-subrip"), "shot-numbers.srt")
	}
	d.on(guides, "toggle", func(js.Value) { offerGuides() })
	data := query(root, "[name=template]")
	rows := query(root, "[data-plan-rows]")
	planAudio := d.bindPlanAudio(root, rows)
	notice := query(root, "[data-plan-notice]")
	minimum := query(root, "[data-shot-min]")
	aspect := query(root, "[name=draft_aspect]")
	labels := query(root, "[data-with-labels]")
	audio := query(root, "[data-song-copy]")
	mode := query(root, "[data-plan-source]")
	panel := query(root, "[data-bar-fields]")
	first, bpm := query(panel, "[data-bar-first]"), query(panel, "[data-bar-bpm]")
	beats, every := query(panel, "[data-bar-beats]"), query(panel, "[data-bar-every]")
	remember := func() {
		if t := d.active; t != nil {
			t.barPlan = barInputs{first.Get("value").String(), bpm.Get("value").String(), beats.Get("value").String(), every.Get("value").String()}
		}
	}
	var loaded *songTake
	var version int
	d.bindSongCopy(audio)
	var url string
	d.clearDraft = func() {
		d.plannedCues = nil
		planAudio(nil)
		panel.Set("hidden", mode.Get("value").String() != "bars")
		if t := d.active; loaded != t || t != nil && version != t.wave.generation {
			loaded = t
			values := barInputs{"0", "", "4", "1"}
			if t != nil {
				version = t.wave.generation
				if t.barPlan.beats != "" {
					values = t.barPlan
				}
			}
			first.Set("value", values.first)
			bpm.Set("value", values.bpm)
			beats.Set("value", values.beats)
			every.Set("value", values.every)
		}
		if url != "" {
			hideDownload(csv)
			hideDownload(srt)
			plan = audition.Draft{}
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
	d.on(root, "change", func(js.Value) { remember(); d.clearDraft() })
	d.on(panel, "input", func(js.Value) { remember(); d.clearDraft() })
	validFirst := func() bool { return first.Get("value").String() != "" && first.Call("checkValidity").Bool() }
	asInt := func(v js.Value) int { n, _ := strconv.Atoi(v.Get("value").String()); return n }
	for _, action := range []string{"mark", "measure"} {
		d.on(query(panel, "[data-bar-"+action+"]"), "click", func(js.Value) {
			d.clearDraft()
			t := d.active
			if t == nil {
				setText(notice, "Choose a recording first.")
				return
			}
			d.stopRehearsal()
			t.player.Call("pause")
			at := audition.Millis(t.player.Get("currentTime").Float())
			if action == "mark" {
				if at >= t.duration {
					setText(notice, "Move inside the song to mark a downbeat.")
					return
				}
				first.Set("value", audition.Seconds(at))
				remember()
				setText(notice, "First downbeat set for take "+t.name+". Enter the tempo or pause on bar 5 to measure it.")
				return
			}
			n, ok := audition.FourBarTempo(audition.Millis(first.Get("valueAsNumber").Float()), at, asInt(beats))
			if !validFirst() || !ok {
				setText(notice, "Check the first downbeat and pause at the start of bar 5. The tempo must be 40–200 BPM.")
				return
			}
			bpm.Set("value", fmt.Sprintf("%.2f", float64(n)/100))
			remember()
			setText(notice, "Estimated "+bpm.Get("value").String()+" BPM across four bars. Preview the shot list to check the pace.")
		})
	}
	d.on(query(root, "[data-plan-shots]"), "click", func(js.Value) {
		d.clearDraft()
		t := d.active
		bars := mode.Get("value").String() == "bars"
		if t == nil {
			setText(notice, "Choose a recording first.")
			return
		}
		if !bars && len(t.cues) == 0 {
			setText(notice, "Choose a take with valid cues first.")
			return
		}
		ms, _ := strconv.ParseInt(minimum.Get("value").String(), 10, 64)
		duration := t.duration
		if d.working.duration > 0 {
			duration = d.working.duration
		}
		markers := t.cues
		if bars {
			if !validFirst() || bpm.Get("value").String() == "" || !bpm.Call("checkValidity").Bool() {
				setText(notice, "Enter the first downbeat in seconds and a tempo from 40 to 200 BPM, with up to two decimal places.")
				return
			}
			grid := audition.BarGrid{First: audition.Millis(first.Get("valueAsNumber").Float()), BPM100: int(bpm.Get("valueAsNumber").Float()*100 + .5), Beats: asInt(beats), Every: asInt(every)}
			var err error
			markers, err = grid.Markers(duration)
			if err != nil {
				setText(notice, err.Error())
				return
			}
		}
		draft, e := audition.DraftBoard(duration, ms, markers, aspect.Get("value").String(), labels.Get("checked").Bool())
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
			for i, s := range values {
				cell := doc.Call("createElement", "span")
				if i == 0 && s != "Shot" {
					cell = doc.Call("createElement", "button")
					cell.Set("type", "button")
					cell.Set("className", "draft-jump")
					cell.Call("setAttribute", "data-plan-jump", s)
					cell.Call("setAttribute", "aria-label", "Play plan from shot "+s)
				}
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
		planAudio(draft.Shots)
		blob := js.Global().Get("Blob").New([]any{json}, map[string]any{"type": "application/json"})
		url = js.Global().Get("URL").Call("createObjectURL", blob).String()
		count := len(draft.Shots)
		unit := "shots"
		if count == 1 {
			unit = "shot"
		}
		setText(notice, fmt.Sprintf("Take %s · %d %s · %s s from the start of the song. The current board stays unchanged.", t.name, count, unit, audition.Seconds(duration)))
		if bars {
			setText(notice, fmt.Sprintf("Take %s · %d %s · %s s · %d bar markers at %s BPM. The current board and lyric cues stay unchanged.", t.name, count, unit, audition.Seconds(duration), len(markers), bpm.Get("value").String()))
		}
		d.plannedCues = markers
		plan = draft
		offerGuides()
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
	if t == nil || len(d.plannedCues) == 0 {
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
		for i, c := range d.plannedCues {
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
		msg = fmt.Sprintf("Copy %s and %d cue times to a separate board in this temporary lab. %s The original board and picture offset stay here.", a.name, len(d.plannedCues), labels)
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
		markers := make([]any, len(d.plannedCues))
		for i, c := range d.plannedCues {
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
