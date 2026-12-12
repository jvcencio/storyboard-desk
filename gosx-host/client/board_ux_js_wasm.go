//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"

	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/client/toast"
)

type boardUXClient struct {
	*eventScope
	doc          js.Value
	activeStatus string
	draggedID    string
	dropTarget   js.Value
	busy         bool
}

func mountBoardUX(parent context.Context, doc js.Value) *boardUXClient {
	b := &boardUXClient{
		eventScope:   newEventScope(parent),
		doc:          doc,
		activeStatus: "all",
		dropTarget:   js.Null(),
	}
	if !query(doc, "[data-board-filter]").Truthy() && !query(doc, ".shot-grid").Truthy() {
		return b
	}
	b.on(doc, "input", b.onInput)
	b.on(doc, "click", b.onClick)
	b.on(doc, "keydown", b.onKeyDown)
	b.on(doc, "dragstart", b.onDragStart)
	b.on(doc, "dragover", b.onDragOver)
	b.on(doc, "dragleave", b.onDragLeave)
	b.on(doc, "drop", b.onDrop)
	b.on(doc, "dragend", b.onDragEnd)
	return b
}

func (b *boardUXClient) onInput(e js.Value) {
	if !closest(e.Get("target"), "[data-board-search]").Truthy() {
		return
	}
	b.applyFilter()
}

func (b *boardUXClient) onClick(e js.Value) {
	pill := closest(e.Get("target"), "[data-board-status]")
	if !pill.Truthy() {
		return
	}
	status := attr(pill, "data-board-status")
	if status == "" {
		status = "all"
	}
	b.activeStatus = status
	each(b.doc, "[data-board-status]", func(btn js.Value) {
		isActive := attr(btn, "data-board-status") == status
		btn.Get("classList").Call("toggle", "active", isActive)
		if isActive {
			btn.Call("setAttribute", "aria-pressed", "true")
		} else {
			btn.Call("setAttribute", "aria-pressed", "false")
		}
	})
	b.applyFilter()
}

func (b *boardUXClient) applyFilter() {
	grid := query(b.doc, ".shot-grid")
	if !grid.Truthy() {
		return
	}
	rawQuery := ""
	if input := query(b.doc, "[data-board-search]"); input.Truthy() {
		rawQuery = input.Get("value").String()
	}
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(rawQuery)))
	number, byNumber := strings.CutPrefix(strings.TrimSpace(rawQuery), "#")
	number = strings.TrimLeft(strings.TrimSpace(number), "0")
	status := b.activeStatus
	if status == "" {
		status = "all"
	}

	shown := 0
	total := 0
	each(grid, ".shot-card", func(card js.Value) {
		total++
		matchesStatus := status == "all" || attr(card, "data-readiness") == status
		matchesQuery := true
		if byNumber {
			index, err := strconv.Atoi(attr(card, "data-shot-index"))
			matchesQuery = err == nil && strconv.Itoa((index+1)*10) == number
		} else if len(tokens) > 0 {
			haystack := attr(card, "data-search-text")
			if haystack == "" {
				haystack = strings.ToLower(card.Get("textContent").String())
			}
			for _, tok := range tokens {
				if !strings.Contains(haystack, tok) {
					matchesQuery = false
					break
				}
			}
		}
		visible := matchesStatus && matchesQuery
		card.Set("hidden", !visible)
		if visible {
			shown++
		}
	})
	setText(query(b.doc, "[data-board-filter-count]"), fmt.Sprintf("Showing %d of %d shots", shown, total))
}

func (b *boardUXClient) onKeyDown(e js.Value) {
	target := e.Get("target")
	key := e.Get("key").String()
	if key == "Enter" && !e.Get("isComposing").Truthy() && closest(target, "[data-board-search]").Truthy() {
		e.Call("preventDefault")
		if match := query(b.doc, ".shot-grid .shot-card:not([hidden]) .card-footer a"); match.Truthy() {
			match.Call("focus")
		}
		return
	}
	if key == "Escape" && closest(target, "[data-board-search]").Truthy() {
		input := closest(target, "[data-board-search]")
		if input.Get("value").String() != "" {
			input.Set("value", "")
			b.applyFilter()
		}
		return
	}
	if !e.Get("altKey").Bool() || e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool() || e.Get("shiftKey").Bool() {
		return
	}
	delta := 0
	switch key {
	case "ArrowLeft":
		delta = -1
	case "ArrowRight":
		delta = 1
	default:
		return
	}
	if isEditableTarget(target) {
		return
	}
	card := closest(target, ".shot-card[data-shot-card-id]")
	if !card.Truthy() {
		card = closest(b.doc.Get("activeElement"), ".shot-card[data-shot-card-id]")
	}
	if !card.Truthy() || b.busy {
		return
	}
	e.Call("preventDefault")
	if isReadOnlyViewer(b.doc) {
		emitBoardToast("Viewers have read-only access", toast.ToneInfo)
		return
	}
	shotID := attr(card, "data-shot-card-id")
	if shotID == "" {
		return
	}
	idx, total := b.shotPosition(shotID)
	if idx < 0 || (delta < 0 && idx == 0) || (delta > 0 && idx >= total-1) {
		return
	}
	b.moveShotSteps(shotID, delta, 1)
}

func (b *boardUXClient) onDragStart(e js.Value) {
	if b.busy || isReadOnlyViewer(b.doc) {
		return
	}
	target := e.Get("target")
	if isEditableTarget(target) {
		return
	}
	card := closest(target, ".shot-card[data-shot-card-id]")
	if !card.Truthy() {
		return
	}
	shotID := attr(card, "data-shot-card-id")
	if shotID == "" {
		return
	}
	b.draggedID = shotID
	if dt := e.Get("dataTransfer"); dt.Truthy() {
		dt.Set("effectAllowed", "move")
		dt.Call("setData", "text/plain", shotID)
	}
	card.Get("classList").Call("add", "is-dragging")
}

func (b *boardUXClient) onDragOver(e js.Value) {
	if b.draggedID == "" || b.busy {
		return
	}
	card := closest(e.Get("target"), ".shot-card[data-shot-card-id]")
	if !card.Truthy() || attr(card, "data-shot-card-id") == b.draggedID {
		return
	}
	e.Call("preventDefault")
	if dt := e.Get("dataTransfer"); dt.Truthy() {
		dt.Set("dropEffect", "move")
	}
	if b.dropTarget.Truthy() && !b.dropTarget.Equal(card) {
		b.dropTarget.Get("classList").Call("remove", "is-drop-target")
	}
	card.Get("classList").Call("add", "is-drop-target")
	b.dropTarget = card
}

func (b *boardUXClient) onDragLeave(e js.Value) {
	card := closest(e.Get("target"), ".shot-card[data-shot-card-id]")
	if !card.Truthy() {
		return
	}
	related := e.Get("relatedTarget")
	if related.Truthy() && card.Call("contains", related).Bool() {
		return
	}
	card.Get("classList").Call("remove", "is-drop-target")
	if b.dropTarget.Truthy() && b.dropTarget.Equal(card) {
		b.dropTarget = js.Null()
	}
}

func (b *boardUXClient) onDragEnd(js.Value) {
	b.clearDragState()
}

func (b *boardUXClient) onDrop(e js.Value) {
	targetCard := closest(e.Get("target"), ".shot-card[data-shot-card-id]")
	sourceID := b.draggedID
	if sourceID == "" {
		if dt := e.Get("dataTransfer"); dt.Truthy() {
			sourceID = strings.TrimSpace(dt.Call("getData", "text/plain").String())
		}
	}
	b.clearDragState()
	if !targetCard.Truthy() || sourceID == "" || b.busy {
		return
	}
	e.Call("preventDefault")
	if isReadOnlyViewer(b.doc) {
		emitBoardToast("Viewers have read-only access", toast.ToneInfo)
		return
	}
	targetID := attr(targetCard, "data-shot-card-id")
	if targetID == "" || targetID == sourceID {
		return
	}
	fromIdx, _ := b.shotPosition(sourceID)
	toIdx, _ := b.shotPosition(targetID)
	if fromIdx < 0 || toIdx < 0 || fromIdx == toIdx {
		return
	}
	diff := toIdx - fromIdx
	delta := 1
	steps := diff
	if diff < 0 {
		delta = -1
		steps = -diff
	}
	b.moveShotSteps(sourceID, delta, steps)
}

func (b *boardUXClient) clearDragState() {
	b.draggedID = ""
	b.dropTarget = js.Null()
	each(b.doc, ".shot-card.is-dragging", func(card js.Value) {
		card.Get("classList").Call("remove", "is-dragging")
	})
	each(b.doc, ".shot-card.is-drop-target", func(card js.Value) {
		card.Get("classList").Call("remove", "is-drop-target")
	})
}

func (b *boardUXClient) shotPosition(shotID string) (int, int) {
	grid := query(b.doc, ".shot-grid")
	if !grid.Truthy() {
		return -1, 0
	}
	cards := grid.Call("querySelectorAll", ".shot-card[data-shot-card-id]")
	total := cards.Length()
	maxIdx := total
	found := -1
	for i := 0; i < total; i++ {
		card := cards.Index(i)
		cardIdx := i
		if raw := attr(card, "data-shot-index"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
				cardIdx = parsed
				if parsed+1 > maxIdx {
					maxIdx = parsed + 1
				}
			}
		}
		if attr(card, "data-shot-card-id") == shotID {
			found = cardIdx
		}
	}
	return found, maxIdx
}

func (b *boardUXClient) moveForm() js.Value {
	if form := b.doc.Call("getElementById", "board-move"); form.Truthy() {
		return form
	}
	return query(b.doc, `form[action="/move"]`)
}

func formInputValue(form js.Value, name string) string {
	input := query(form, `input[name="`+name+`"]`)
	if !input.Truthy() {
		return ""
	}
	return input.Get("value").String()
}

func (b *boardUXClient) moveShotSteps(shotID string, delta, steps int) {
	if b.busy || b.disposed || steps <= 0 || (delta != -1 && delta != 1) {
		return
	}
	form := b.moveForm()
	if !form.Truthy() {
		return
	}
	csrf := formInputValue(form, "csrf")
	projectID := formInputValue(form, "project")
	rev, err := strconv.Atoi(formInputValue(form, "revision"))
	if err != nil || projectID == "" || csrf == "" {
		return
	}
	view := formInputValue(form, "view")
	if view == "" {
		view = "board"
	}
	sceneFilter := formInputValue(form, "scene_filter")

	b.busy = true
	go func() {
		defer func() { b.busy = false }()
		redirect := ""
		moved := 0
		for step := 0; step < steps; step++ {
			if b.disposed {
				return
			}
			values := url.Values{
				"csrf":         {csrf},
				"project":      {projectID},
				"shot":         {shotID},
				"delta":        {strconv.Itoa(delta)},
				"revision":     {strconv.Itoa(rev)},
				"view":         {view},
				"scene_filter": {sceneFilter},
			}
			resp, err := browser.Fetch(b.ctx, browser.FetchRequest{
				URL:         "/move",
				Method:      "POST",
				ContentType: "application/x-www-form-urlencoded",
				Headers: map[string]string{
					"Accept":           "application/json",
					"X-Requested-With": "XMLHttpRequest",
				},
				Body: []byte(values.Encode()),
			})
			if b.disposed {
				return
			}
			if err != nil || resp.Status < 200 || resp.Status >= 300 {
				if resp.Status == 409 {
					emitBoardToast("Board changed while reordering — reloading", toast.ToneWarning)
					browser.Reload()
				} else if moved > 0 {
					browser.Reload()
				} else {
					emitBoardToast("Could not move shot", toast.ToneError)
				}
				return
			}
			moved++
			nextRev := rev + 1
			if parsed, ok := parseJSONValue(string(resp.Body)); ok {
				if data := parsed.Get("data"); data.Truthy() {
					if r := data.Get("revision"); r.Type() == js.TypeNumber && r.Int() > rev {
						nextRev = r.Int()
					}
				}
				if redir := parsed.Get("redirect"); redir.Type() == js.TypeString && strings.HasPrefix(redir.String(), "/") {
					redirect = redir.String()
				}
			}
			rev = nextRev
		}
		if revInput := query(form, `input[name="revision"]`); revInput.Truthy() {
			revInput.Set("value", strconv.Itoa(rev))
		}
		emitBoardToast("Shot order updated", toast.ToneSuccess)
		if redirect != "" {
			browser.Navigate(redirect)
			return
		}
		browser.Reload()
	}()
}

func isEditableTarget(node js.Value) bool {
	if !node.Truthy() {
		return false
	}
	if tag := node.Get("tagName"); tag.Type() == js.TypeString {
		switch strings.ToUpper(tag.String()) {
		case "INPUT", "TEXTAREA", "SELECT":
			return true
		}
	}
	if ce := node.Get("isContentEditable"); ce.Type() == js.TypeBoolean && ce.Bool() {
		return true
	}
	return false
}

func isReadOnlyViewer(doc js.Value) bool {
	if !doc.Truthy() {
		return false
	}
	return strings.EqualFold(attr(doc.Get("body"), "data-collaborator-role"), "viewer")
}

func parseJSONValue(raw string) (val js.Value, ok bool) {
	if strings.TrimSpace(raw) == "" {
		return js.Undefined(), false
	}
	defer func() {
		if recover() != nil {
			val = js.Undefined()
			ok = false
		}
	}()
	parsed := js.Global().Get("JSON").Call("parse", raw)
	if !parsed.Truthy() {
		return js.Undefined(), false
	}
	return parsed, true
}

func emitBoardToast(message string, tone toast.Tone) {
	toast.Emit(studioToastEventName, toast.Item{
		Message: message,
		Tone:    tone,
	})
}

func emitStudioToast(doc js.Value, message, tone string) {
	if !doc.Truthy() || strings.TrimSpace(message) == "" {
		return
	}
	toast.Emit(studioToastEventName, toast.Item{
		Message: message,
		Tone:    toast.NormalizeTone(tone),
	})
}
