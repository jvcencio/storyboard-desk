//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"strings"
	"syscall/js"
)

// Build the search index only on first use. This reads visible card text,
// never form drafts, and does not add another data copy to the initial HTML.
func mountBoardFinder(parent context.Context, root js.Value) func() {
	scope := newEventScope(parent)
	tools := query(root, "[data-find-tools]")
	find, count := query(tools, "[data-find-shot]"), query(tools, "[data-find-count]")
	list, grid := query(tools, "[data-board-list]"), query(root, ".shot-grid")
	selected, notice := query(grid, "#active-shot"), query(root, "[data-outside-search]")
	type entry struct {
		node         js.Value
		text, number string
		hidden       bool
	}
	var cards []entry
	var first js.Value
	filter := func() {
		if cards == nil {
			each(grid, ".shot-card", func(node js.Value) {
				label := query(node, ".card-top span").Get("textContent").String()
				pieces := []string{label}
				each(node, ".card-body > *", func(el js.Value) { pieces = append(pieces, el.Get("textContent").String()) })
				cards = append(cards, entry{node: node, text: strings.ToLower(strings.Join(pieces, " ")), number: strings.TrimLeft(strings.TrimPrefix(label, "SHOT "), "0")})
			})
		}
		q := strings.ToLower(strings.TrimSpace(find.Get("value").String()))
		parts := strings.Fields(q)
		matches := 0
		first = js.Undefined()
		for i := range cards {
			c := &cards[i]
			match := true
			if exact, has := strings.CutPrefix(q, "#"); has {
				match = c.number == strings.TrimLeft(strings.TrimSpace(exact), "0")
			} else {
				for _, part := range parts {
					if !strings.Contains(c.text, part) {
						match = false
						break
					}
				}
			}
			hide := !match
			if c.hidden != hide {
				c.hidden = hide
				c.node.Set("hidden", !match)
			}
			if match {
				if matches == 0 {
					first = c.node
				}
				matches++
			}
		}
		grid.Get("classList").Call("toggle", "searching", matches < len(cards))
		if notice.Truthy() && selected.Truthy() {
			notice.Set("hidden", !selected.Get("hidden").Bool())
		}
		text := fmt.Sprintf("%d of %d shots", matches, len(cards))
		if matches == 0 {
			text = "No matching shots"
		} else if matches < len(cards) {
			text += " · Clear search to reorder"
		}
		setText(count, text)
	}
	scope.on(find, "input", func(js.Value) { filter() })
	scope.on(find, "keydown", func(e js.Value) {
		if e.Get("isComposing").Truthy() {
			return
		}
		switch e.Get("key").String() {
		case "Escape":
			e.Call("preventDefault")
			find.Set("value", "")
			filter()
		case "Enter":
			e.Call("preventDefault")
			if cards == nil {
				filter()
			}
			if first.Truthy() {
				query(first, ".card-footer a").Call("focus")
			}
		}
	})
	scope.on(list, "click", func(js.Value) {
		compact := grid.Get("classList").Call("toggle", "compact").Bool()
		list.Call("setAttribute", "aria-pressed", fmt.Sprint(compact))
	})
	scope.on(query(root, ".brief-nav a[href='#active-shot']"), "click", func(js.Value) {
		if query(root, "#active-shot[hidden]").Truthy() {
			find.Set("value", "")
			filter()
		}
	})
	tools.Set("hidden", false)
	if find.Get("value").String() != "" {
		filter()
	}
	return scope.Dispose
}
