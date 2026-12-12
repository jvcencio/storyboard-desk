//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"strings"
	"syscall/js"

	"m31labs.dev/gosx/client/toast"
)

const (
	workbenchThemeSignal     = "$studio.theme"
	workbenchThemeStorageKey = "storyboard:studio:theme"
	workbenchThemePaper      = "paper"
	workbenchThemeScreening  = "screening"

	studioToastEventName = "sbd:toast"
	studioToastRegionID  = "studio-toast-region"
)

type workbenchClient struct {
	*eventScope
	doc       js.Value
	theme     string
	cleanups  []func()
	toastCtrl *toast.Controller
}

func mountWorkbench(parent context.Context, doc js.Value) *workbenchClient {
	wb := &workbenchClient{
		eventScope: newEventScope(parent),
		doc:        doc,
		theme:      workbenchThemePaper,
		toastCtrl: toast.Mount(parent, toast.Config{
			RegionID:      studioToastRegionID,
			RegionClass:   "studio-toast-region",
			RegionLabel:   "Studio notifications",
			ItemClass:     "studio-toast",
			MessageClass:  "studio-toast-message",
			DismissClass:  "studio-toast-dismiss",
			ExitingClass:  "is-exiting",
			EventName:     studioToastEventName,
			MaxVisible:    3,
			EscapeDismiss: true,
		}),
	}
	wb.applyTheme(wb.readInitialTheme(), false)
	wb.subscribeThemeSignal()
	wb.on(doc, "gosx:command", wb.onCommand)
	wb.on(doc, "click", wb.onDocumentClick)
	return wb
}

func (wb *workbenchClient) Dispose() {
	if wb.toastCtrl != nil {
		wb.toastCtrl.Dispose()
		wb.toastCtrl = nil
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
		if btn.Get("textContent").String() != label {
			setText(btn, label)
		}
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
		wb.showToast("Warm paper theme enabled", toast.ToneInfo)
		return
	}
	wb.applyTheme(workbenchThemeScreening, true)
	wb.showToast("Screening-room theme enabled", toast.ToneInfo)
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
		wb.showToast("Keyboard shortcuts opened", toast.ToneInfo)
		return
	}
	wb.showToast("Keyboard shortcuts closed", toast.ToneInfo)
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
		wb.showToast("Opening "+viewToastLabel(view)+"…", toast.ToneInfo)
		anchor.Call("click")
		return
	}
	target := "view=" + view
	opened := false
	each(wb.doc, "a.tab[href]", func(anchor js.Value) {
		if !opened && strings.Contains(attr(anchor, "href"), target) {
			opened = true
			wb.showToast("Opening "+viewToastLabel(view)+"…", toast.ToneInfo)
			anchor.Call("click")
		}
	})
}

func (wb *workbenchClient) openBlocking() {
	if anchor := query(wb.doc, "a.blocking-open[href]"); anchor.Truthy() {
		wb.showToast("Opening 3D blocking…", toast.ToneInfo)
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
		wb.showToast("Saving changes…", toast.ToneInfo)
	default:
		if view, ok := strings.CutPrefix(cmd, "nav."); ok && view != "" {
			wb.openView(view)
		}
	}
}

func (wb *workbenchClient) showToast(message string, tone toast.Tone) {
	if wb.disposed || wb.toastCtrl == nil {
		return
	}
	wb.toastCtrl.Show(toast.Item{
		Message: message,
		Tone:    tone,
	})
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
			wb.showToast(copyToastMessage(targetID), toast.ToneSuccess)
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
