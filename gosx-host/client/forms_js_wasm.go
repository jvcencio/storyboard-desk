//go:build js && wasm

package main

import (
	"context"
	"strconv"
	"sync/atomic"
	"syscall/js"

	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/client/draftguard"
)

var elementRefSeq atomic.Uint64

type formState struct {
	*eventScope
	doc   js.Value
	guard *draftguard.Guard
	dirty []struct{}
	syncL []*browser.Listener
}

func mountFormState(parent context.Context, doc js.Value) *formState {
	// New-tab drafts leave the current editor and its dirty state intact.
	each(doc, "form[data-draft-form]", func(form js.Value) { form.Call("setAttribute", "data-download-form", "") })
	guard := draftguard.Mount(parent, draftguard.Config{
		FormSelector:         "form[data-dirty]",
		RejectedSelector:     `form[data-rejected-draft="true"]`,
		DownloadAttr:         "data-download-form",
		ReloadAttr:           "data-reload",
		StatusID:             "save-status",
		DirtyStatusText:      "Unsaved changes",
		NewItemHash:          "#new-project",
		NewItemFocusSelector: `input[name="title"]`,
	})
	forms := &formState{eventScope: newEventScope(parent),
		doc:   doc,
		guard: guard,
	}
	forms.mountShotRecovery()
	forms.mountPlanReview()
	forms.mountScoutDestination()
	forms.syncDirty()
	bdoc := browser.CurrentDocument()
	onSync := func(browser.Event) { forms.syncDirty() }
	forms.syncL = []*browser.Listener{
		bdoc.On("input", onSync),
		bdoc.On("change", onSync),
		bdoc.On("submit", onSync),
		bdoc.On("click", onSync),
	}
	return forms
}

func (forms *formState) Dispose() {
	forms.eventScope.Dispose()
	for _, l := range forms.syncL {
		l.Dispose()
	}
	forms.syncL = nil
	if forms.guard != nil {
		forms.guard.Dispose()
		forms.guard = nil
	}
	forms.dirty = nil
}

func (forms *formState) dirtyCount() int {
	if forms == nil || forms.guard == nil {
		return 0
	}
	return forms.guard.DirtyCount()
}

func (forms *formState) syncDirty() {
	n := forms.dirtyCount()
	if cap(forms.dirty) < n {
		forms.dirty = make([]struct{}, n)
	} else {
		forms.dirty = forms.dirty[:n]
	}
}

func (forms *formState) markDirty(form js.Value) {
	if forms == nil || forms.guard == nil || !form.Truthy() {
		return
	}
	forms.guard.MarkDirty(elementFromJS(form))
	forms.syncDirty()
}

func (forms *formState) protects(root js.Value) bool {
	if forms.dirtyCount() == 0 || !root.Truthy() {
		return false
	}
	return forms.guard.Protects(elementFromJS(root))
}

func elementFromJS(v js.Value) browser.Element {
	if !v.Truthy() || v.Get("setAttribute").Type() != js.TypeFunction {
		return browser.Element{}
	}
	if isConn := v.Get("isConnected"); isConn.Type() == js.TypeBoolean && !isConn.Bool() {
		return browser.Element{}
	}
	const attrName = "data-sbd-el-ref"
	token := strconv.FormatUint(elementRefSeq.Add(1), 36)
	v.Call("setAttribute", attrName, token)
	el := browser.CurrentDocument().Query(`[data-sbd-el-ref="` + token + `"]`)
	v.Call("removeAttribute", attrName)
	return el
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
