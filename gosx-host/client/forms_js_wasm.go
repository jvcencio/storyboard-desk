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
	doc   js.Value
	guard *draftguard.Guard
	dirty []struct{}
	syncL []*browser.Listener
}

func mountFormState(parent context.Context, doc js.Value) *formState {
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
	forms := &formState{
		doc:   doc,
		guard: guard,
	}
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
