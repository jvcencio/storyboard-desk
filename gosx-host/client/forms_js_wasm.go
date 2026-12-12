//go:build js && wasm

package main

import (
	"context"
	"strings"
	"syscall/js"
)

type formState struct {
	*eventScope
	doc   js.Value
	dirty []js.Value
}

func mountFormState(parent context.Context, doc js.Value) *formState {
	forms := &formState{eventScope: newEventScope(parent), doc: doc}
	each(doc, `form[data-rejected-draft="true"]`, forms.markDirty)
	forms.mountShotRecovery()
	forms.mountPlanReview()
	forms.mountScoutDestination()
	for _, event := range []string{"input", "change"} {
		forms.on(doc, event, func(e js.Value) { forms.markDirty(closest(e.Get("target"), "form[data-dirty]")) })
	}
	forms.on(doc, "submit", forms.submit)
	forms.on(doc, "click", forms.click)
	forms.on(js.Global(), "beforeunload", func(e js.Value) {
		if len(forms.dirty) > 0 {
			e.Call("preventDefault")
			e.Set("returnValue", "")
		}
	})
	return forms
}

func (forms *formState) mountPlanReview() {
	form := query(forms.doc, "#plan-review")
	if !form.Truthy() {
		return
	}
	source := query(form, "textarea[name=plan]")
	apply := query(form, "button.primary")
	preview := query(form, "button[name=scope]")
	if !preview.Truthy() {
		return
	}
	var options []js.Value
	each(form, ".plan-option input", func(input js.Value) { options = append(options, input) })
	refresh := func(js.Value) {
		changed, any := false, false
		for _, input := range options {
			on := input.Get("checked").Bool()
			changed = changed || on != input.Get("defaultChecked").Bool()
			any = any || on
		}
		edited := source.Get("value").String() != source.Get("defaultValue").String()
		message := "The checked changes match this preview."
		switch {
		case edited:
			message = "The JSON changed. Preview the full plan again."
		case !any:
			message = "Select at least one change."
		case changed:
			message = "Preview the new selection before applying it."
		}
		setText(query(form, "[data-plan-status]"), message)
		if apply.Truthy() {
			apply.Set("disabled", changed || !any || edited)
		}
		preview.Set("disabled", edited || !any)
	}
	each(form, "[data-choose-plan]", func(btn js.Value) {
		btn.Set("hidden", false)
		forms.on(btn, "click", func(js.Value) {
			for _, input := range options {
				input.Set("checked", attr(btn, "data-choose-plan") == "all")
			}
			forms.markDirty(form)
			refresh(js.Undefined())
		})
	})
	forms.on(form, "input", refresh)
	forms.on(form, "change", refresh)
	refresh(js.Undefined())
}

func (forms *formState) mountScoutDestination() {
	picker := query(forms.doc, `#scouting select[name="target_shot"]`)
	if !picker.Truthy() {
		return
	}
	update := func(js.Value) {
		id := picker.Get("value").String()
		query(forms.doc, `#scouting .scout-filters input[name="shot"]`).Set("value", id)
		each(forms.doc, "#scouting nav.library-count a[href]", func(link js.Value) {
			target := js.Global().Get("URL").New(link.Get("href"))
			target.Get("searchParams").Call("set", "shot", id)
			link.Set("href", target.Get("href"))
		})
	}
	forms.on(picker, "input", update)
	forms.on(picker, "change", update)
}

func (forms *formState) markDirty(form js.Value) {
	if !form.Truthy() {
		return
	}
	for _, known := range forms.dirty {
		if known.Equal(form) {
			return
		}
	}
	forms.dirty = append(forms.dirty, form)
	setText(forms.doc.Call("getElementById", "save-status"), "Unsaved changes")
}

func (forms *formState) submit(e js.Value) {
	form := e.Get("target")
	if form.Call("hasAttribute", "data-download-form").Bool() || form.Call("hasAttribute", "data-draft-form").Bool() {
		return // Downloads and new-tab drafts leave this page open.
	}
	for _, other := range forms.dirty {
		if !other.Equal(form) && !js.Global().Call("confirm", "Other forms have unsaved changes. Continue and discard those edits?").Bool() {
			e.Call("preventDefault")
			return
		}
		if !other.Equal(form) {
			break
		}
	}
	forms.dirty = nil
}

func (forms *formState) click(e js.Value) {
	anchor := closest(e.Get("target"), "a[href]")
	if !anchor.Truthy() || attr(anchor, "target") == "_blank" || e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool() || e.Get("button").Int() > 0 || anchor.Call("hasAttribute", "download").Bool() {
		return
	}
	href := attr(anchor, "href")
	if href == "#new-project" {
		form := forms.doc.Call("getElementById", "new-project")
		form.Set("open", true)
		query(form, `input[name="title"]`).Call("focus")
		return
	}
	if len(forms.dirty) > 0 && !strings.HasPrefix(href, "#") {
		if !js.Global().Call("confirm", "Discard unsaved edits and leave this view?").Bool() {
			e.Call("preventDefault")
		} else {
			forms.dirty = nil
		}
	}
}
