//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"syscall/js"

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
		draft, e := audition.DraftBoard(t.duration, ms, t.cues, aspect.Get("value").String(), labels.Get("checked").Bool())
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
		setText(notice, fmt.Sprintf("Take %s · %d %s · %s s from the start of the song. The current board stays unchanged.", t.name, count, unit, audition.Seconds(t.duration)))
		download.Set("href", url)
		data.Set("value", json)
		submit.Set("disabled", false)
		results.Set("hidden", false)
	})
}
