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
)

type workbenchClient struct {
	*eventScope
	doc      js.Value
	theme    string
	cleanups []func()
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
	wb.on(doc, "click", wb.onFallbackClick)
	return wb
}

func (wb *workbenchClient) Dispose() {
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
		return
	}
	wb.applyTheme(workbenchThemeScreening, true)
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
	}
}

func (wb *workbenchClient) openView(view string) {
	if anchor := query(wb.doc, `a.tab[data-studio-view="`+view+`"]`); anchor.Truthy() {
		anchor.Call("click")
		return
	}
	target := "view=" + view
	each(wb.doc, "a.tab[href]", func(anchor js.Value) {
		if strings.Contains(attr(anchor, "href"), target) {
			anchor.Call("click")
		}
	})
}

func (wb *workbenchClient) openBlocking() {
	if anchor := query(wb.doc, "a.blocking-open[href]"); anchor.Truthy() {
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
	default:
		if view, ok := strings.CutPrefix(cmd, "nav."); ok && view != "" {
			wb.openView(view)
		}
	}
}

func workbenchFeatureActive() bool {
	gosx := js.Global().Get("__gosx")
	return gosx.Truthy() && gosx.Get("workbench").Truthy()
}

func (wb *workbenchClient) onFallbackClick(e js.Value) {
	if workbenchFeatureActive() {
		return
	}
	target := e.Get("target")
	if closest(target, "[data-studio-theme-toggle]").Truthy() {
		wb.toggleTheme()
		return
	}
	if closest(target, "[data-studio-shortcuts-toggle]").Truthy() {
		wb.toggleShortcuts()
	}
}
