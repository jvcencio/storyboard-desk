//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"strings"
	"syscall/js"
)

const (
	workbenchThemeSignal     = "$studio.theme"
	workbenchThemeStorageKey = "storyboard:studio:theme"
	workbenchThemePaper      = "paper"
	workbenchThemeScreening  = "screening"

	studioToastEventName  = "sbd:toast"
	studioToastRegionID   = "studio-toast-region"
	studioToastMaxVisible = 3
	studioToastDurationMS = 4000
	studioToastFadeOutMS  = 180
)

type studioToastEntry struct {
	node         js.Value
	dismissBtn   js.Value
	dismissFn    js.Func
	hasDismiss   bool
	timerID      js.Value
	timerFn      js.Func
	hasTimer     bool
	fadeTimerID  js.Value
	fadeTimerFn  js.Func
	hasFadeTimer bool
	closed       bool
}

type workbenchClient struct {
	*eventScope
	doc      js.Value
	theme    string
	cleanups []func()
	toasts   []*studioToastEntry
}

func mountWorkbench(parent context.Context, doc js.Value) *workbenchClient {
	wb := &workbenchClient{
		eventScope: newEventScope(parent),
		doc:        doc,
		theme:      workbenchThemePaper,
	}
	wb.applyTheme(wb.readInitialTheme(), false)
	wb.subscribeThemeSignal()
	wb.on(doc, "gosx:command", wb.onCommand)
	wb.on(doc, studioToastEventName, wb.onToastEvent)
	wb.on(doc, "click", wb.onDocumentClick)
	return wb
}

func (wb *workbenchClient) Dispose() {
	for len(wb.toasts) > 0 {
		wb.removeToast(wb.toasts[0])
	}
	for i := len(wb.cleanups) - 1; i >= 0; i-- {
		wb.cleanups[i]()
	}
	wb.cleanups = nil
	wb.eventScope.Dispose()
}

func normalizeTheme(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if len(cleaned) >= 2 && cleaned[0] == '"' && cleaned[len(cleaned)-1] == '"' {
		var decoded string
		if json.Unmarshal([]byte(cleaned), &decoded) == nil {
			cleaned = strings.TrimSpace(decoded)
		}
	}
	if strings.EqualFold(cleaned, workbenchThemeScreening) {
		return workbenchThemeScreening
	}
	return workbenchThemePaper
}

func normalizeToastTone(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "success", "ok":
		return "success"
	case "warn", "warning":
		return "warn"
	case "error", "danger":
		return "error"
	default:
		return "info"
	}
}

func (wb *workbenchClient) readInitialTheme() string {
	global := js.Global()
	if getter := global.Get("__gosx_get_shared_signal"); getter.Type() == js.TypeFunction {
		if value := getter.Invoke(workbenchThemeSignal); value.Type() == js.TypeString && value.String() != "" {
			return normalizeTheme(value.String())
		}
	}
	if stored := wb.readLocalStorage(workbenchThemeStorageKey); stored != "" {
		return normalizeTheme(stored)
	}
	if root := wb.doc.Get("documentElement"); root.Truthy() {
		if current := attr(root, "data-theme"); current != "" {
			return normalizeTheme(current)
		}
	}
	return workbenchThemePaper
}

func (wb *workbenchClient) readLocalStorage(key string) string {
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() || storage.Get("getItem").Type() != js.TypeFunction {
		return ""
	}
	defer func() { _ = recover() }()
	value := storage.Call("getItem", key)
	if value.Type() != js.TypeString {
		return ""
	}
	return value.String()
}

func (wb *workbenchClient) writeLocalStorage(key, value string) {
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() || storage.Get("setItem").Type() != js.TypeFunction {
		return
	}
	defer func() { _ = recover() }()
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	storage.Call("setItem", key, string(encoded))
}

func (wb *workbenchClient) subscribeThemeSignal() {
	subscribe := js.Global().Get("__gosx_subscribe_shared_signal")
	if subscribe.Type() != js.TypeFunction {
		return
	}
	cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if wb.disposed || len(args) == 0 || args[0].Type() != js.TypeString {
			return nil
		}
		next := normalizeTheme(args[0].String())
		if next != wb.theme {
			wb.applyTheme(next, false)
		}
		return nil
	})
	opts := js.Global().Get("Object").New()
	opts.Set("immediate", true)
	unsub := subscribe.Invoke(workbenchThemeSignal, cb, opts)
	wb.cleanups = append(wb.cleanups, func() {
		if unsub.Type() == js.TypeFunction {
			unsub.Invoke()
		}
		cb.Release()
	})
}

func (wb *workbenchClient) applyTheme(theme string, persist bool) {
	theme = normalizeTheme(theme)
	wb.theme = theme
	if root := wb.doc.Get("documentElement"); root.Truthy() {
		root.Call("setAttribute", "data-theme", theme)
	}
	if body := wb.doc.Get("body"); body.Truthy() {
		body.Call("setAttribute", "data-theme", theme)
	}
	pressed := "false"
	label := "Screening room"
	if theme == workbenchThemeScreening {
		pressed = "true"
		label = "Warm paper"
	}
	each(wb.doc, "[data-studio-theme-toggle]", func(btn js.Value) {
		btn.Call("setAttribute", "aria-pressed", pressed)
		setText(btn, label)
	})
	if persist {
		wb.writeLocalStorage(workbenchThemeStorageKey, theme)
		if setter := js.Global().Get("__gosx_set_shared_signal"); setter.Type() == js.TypeFunction {
			setter.Invoke(workbenchThemeSignal, theme)
		}
	}
}

func (wb *workbenchClient) toggleTheme() {
	if wb.theme == workbenchThemeScreening {
		wb.applyTheme(workbenchThemePaper, true)
		wb.showToast("Warm paper theme enabled", "info")
		return
	}
	wb.applyTheme(workbenchThemeScreening, true)
	wb.showToast("Screening-room theme enabled", "info")
}

func (wb *workbenchClient) toggleShortcuts() {
	drawer := wb.doc.Call("getElementById", "studio-shortcuts-drawer")
	if !drawer.Truthy() {
		return
	}
	nextOpen := !drawer.Get("open").Bool()
	drawer.Set("open", nextOpen)
	if setter := js.Global().Get("__gosx_set_shared_signal"); setter.Type() == js.TypeFunction {
		setter.Invoke("$layout.shortcutsOpen", nextOpen)
	}
	if nextOpen {
		if summary := query(drawer, "summary"); summary.Truthy() {
			summary.Call("focus")
		}
		wb.showToast("Keyboard shortcuts opened", "info")
		return
	}
	wb.showToast("Keyboard shortcuts closed", "info")
}

func viewToastLabel(view string) string {
	switch view {
	case "board":
		return "Storyboard"
	case "review":
		return "Review sequence"
	case "library":
		return "Media Library"
	case "generate":
		return "Generate"
	case "music":
		return "Music & lyrics"
	case "sections":
		return "Song sections"
	case "sketch":
		return "Sketch pad"
	case "canvas":
		return "Beat board"
	case "blocking":
		return "3D blocking"
	default:
		return view
	}
}

func (wb *workbenchClient) openView(view string) {
	if anchor := query(wb.doc, `a.tab[data-studio-view="`+view+`"]`); anchor.Truthy() {
		wb.showToast("Opening "+viewToastLabel(view)+"…", "info")
		anchor.Call("click")
		return
	}
	target := "view=" + view
	opened := false
	each(wb.doc, "a.tab[href]", func(anchor js.Value) {
		if !opened && strings.Contains(attr(anchor, "href"), target) {
			opened = true
			wb.showToast("Opening "+viewToastLabel(view)+"…", "info")
			anchor.Call("click")
		}
	})
}

func (wb *workbenchClient) openBlocking() {
	if anchor := query(wb.doc, "a.blocking-open[href]"); anchor.Truthy() {
		wb.showToast("Opening 3D blocking…", "info")
		anchor.Call("click")
	}
}

func (wb *workbenchClient) onCommand(e js.Value) {
	detail := e.Get("detail")
	if !detail.Truthy() {
		return
	}
	id := detail.Get("id")
	if id.Type() != js.TypeString {
		return
	}
	switch cmd := id.String(); cmd {
	case "theme.toggle":
		wb.toggleTheme()
	case "help.shortcuts":
		wb.toggleShortcuts()
	case "blocking.open":
		wb.openBlocking()
	case "shot.save":
		wb.showToast("Saving changes…", "info")
	default:
		if view, ok := strings.CutPrefix(cmd, "nav."); ok && view != "" {
			wb.openView(view)
		}
	}
}

func (wb *workbenchClient) onToastEvent(e js.Value) {
	detail := e.Get("detail")
	if !detail.Truthy() {
		return
	}
	msgVal := detail.Get("message")
	if msgVal.Type() != js.TypeString {
		return
	}
	tone := "info"
	if toneVal := detail.Get("tone"); toneVal.Type() == js.TypeString {
		tone = toneVal.String()
	}
	wb.showToast(msgVal.String(), tone)
}

func (wb *workbenchClient) ensureToastRegion() js.Value {
	region := wb.doc.Call("getElementById", studioToastRegionID)
	if region.Truthy() {
		return region
	}
	body := wb.doc.Get("body")
	if !body.Truthy() {
		return js.Null()
	}
	region = wb.doc.Call("createElement", "div")
	region.Set("id", studioToastRegionID)
	region.Set("className", "studio-toast-region")
	region.Call("setAttribute", "role", "status")
	region.Call("setAttribute", "aria-live", "polite")
	region.Call("setAttribute", "aria-atomic", "false")
	body.Call("appendChild", region)
	return region
}

func (wb *workbenchClient) showToast(message, tone string) {
	if wb.disposed {
		return
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	region := wb.ensureToastRegion()
	if !region.Truthy() {
		return
	}
	for len(wb.toasts) >= studioToastMaxVisible {
		wb.removeToast(wb.toasts[0])
	}

	toast := wb.doc.Call("createElement", "div")
	toast.Set("className", "studio-toast")
	toast.Call("setAttribute", "role", "status")
	toast.Call("setAttribute", "data-toast-tone", normalizeToastTone(tone))

	textNode := wb.doc.Call("createElement", "span")
	textNode.Set("className", "studio-toast-message")
	setText(textNode, message)
	toast.Call("appendChild", textNode)

	dismissBtn := wb.doc.Call("createElement", "button")
	dismissBtn.Set("type", "button")
	dismissBtn.Set("className", "studio-toast-dismiss")
	dismissBtn.Call("setAttribute", "aria-label", "Dismiss notification")
	setText(dismissBtn, "×")
	toast.Call("appendChild", dismissBtn)

	entry := &studioToastEntry{
		node:       toast,
		dismissBtn: dismissBtn,
	}
	entry.dismissFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		wb.dismissToast(entry)
		return nil
	})
	entry.hasDismiss = true
	dismissBtn.Call("addEventListener", "click", entry.dismissFn)

	entry.timerFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		entry.hasTimer = false
		wb.dismissToast(entry)
		return nil
	})
	entry.hasTimer = true
	entry.timerID = js.Global().Call("setTimeout", entry.timerFn, studioToastDurationMS)

	region.Call("appendChild", toast)
	wb.toasts = append(wb.toasts, entry)
}

func (wb *workbenchClient) dismissToast(entry *studioToastEntry) {
	if entry == nil || entry.closed {
		return
	}
	entry.closed = true
	if entry.hasTimer {
		js.Global().Call("clearTimeout", entry.timerID)
		entry.hasTimer = false
	}
	if wb.disposed {
		wb.removeToast(entry)
		return
	}
	if entry.node.Truthy() {
		entry.node.Get("classList").Call("add", "is-leaving")
	}
	entry.fadeTimerFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		entry.hasFadeTimer = false
		wb.removeToast(entry)
		return nil
	})
	entry.hasFadeTimer = true
	entry.fadeTimerID = js.Global().Call("setTimeout", entry.fadeTimerFn, studioToastFadeOutMS)
}

func (wb *workbenchClient) removeToast(entry *studioToastEntry) {
	if entry == nil {
		return
	}
	entry.closed = true
	if entry.hasTimer {
		js.Global().Call("clearTimeout", entry.timerID)
		entry.hasTimer = false
	}
	if entry.timerFn.Value.Truthy() {
		entry.timerFn.Release()
		entry.timerFn = js.Func{}
	}
	if entry.hasFadeTimer {
		js.Global().Call("clearTimeout", entry.fadeTimerID)
		entry.hasFadeTimer = false
	}
	if entry.fadeTimerFn.Value.Truthy() {
		entry.fadeTimerFn.Release()
		entry.fadeTimerFn = js.Func{}
	}
	if entry.hasDismiss && entry.dismissBtn.Truthy() {
		entry.dismissBtn.Call("removeEventListener", "click", entry.dismissFn)
		entry.hasDismiss = false
	}
	if entry.dismissFn.Value.Truthy() {
		entry.dismissFn.Release()
		entry.dismissFn = js.Func{}
	}
	if entry.node.Truthy() {
		entry.node.Call("remove")
	}
	for i, candidate := range wb.toasts {
		if candidate == entry {
			wb.toasts = append(wb.toasts[:i], wb.toasts[i+1:]...)
			break
		}
	}
}

func copyToastMessage(targetID string) string {
	switch strings.TrimSpace(targetID) {
	case "live-room-url":
		return "Copied room URL"
	case "live-room-invite":
		return "Copied invite code"
	case "claude-brief":
		return "Copied review brief"
	case "planning-intake":
		return "Copied planning intake"
	default:
		return "Copied to clipboard"
	}
}

func workbenchFeatureActive() bool {
	gosx := js.Global().Get("__gosx")
	return gosx.Truthy() && gosx.Get("workbench").Truthy()
}

func (wb *workbenchClient) onDocumentClick(e js.Value) {
	target := e.Get("target")
	if copyBtn := closest(target, "[data-copy]"); copyBtn.Truthy() {
		targetID := attr(copyBtn, "data-copy")
		if source := wb.doc.Call("getElementById", targetID); source.Truthy() {
			wb.showToast(copyToastMessage(targetID), "success")
		}
		return
	}
	if workbenchFeatureActive() {
		return
	}
	if closest(target, "[data-studio-theme-toggle]").Truthy() {
		wb.toggleTheme()
		return
	}
	if closest(target, "[data-studio-shortcuts-toggle]").Truthy() {
		wb.toggleShortcuts()
	}
}
