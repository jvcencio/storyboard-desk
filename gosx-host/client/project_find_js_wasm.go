//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"syscall/js"
)

// Use the links in this view. Search terms stay in this page, including when
// moving focus from the search box to a link with Enter.
func mountProjectFinder(ctx context.Context, root js.Value) func() {
	scope := newEventScope(ctx)
	input, order, count := query(root, "input"), query(root, "select"), query(root, "[data-project-count]")
	list := root.Get("parentElement")
	type entry struct {
		row, link            js.Value
		name                 string
		original, gaps, open int
	}
	var rows []entry
	add := func(row, link js.Value) {
		item := entry{row: row, link: link, name: strings.ToLower(link.Get("textContent").String()), original: len(rows)}
		if order.Truthy() {
			item.gaps = int(dataNumber(row, "gaps"))
			item.open = int(dataNumber(row, "open"))
		}
		rows = append(rows, item)
	}
	if order.Truthy() {
		each(list, "article.overview-row", func(row js.Value) { add(row, query(row, "h2 a")) })
	} else {
		each(list, "nav a[href*='project=']", func(link js.Value) { add(link, link) })
	}
	var first js.Value
	filter := func() {
		tokens := strings.Fields(strings.ToLower(input.Get("value").String()))
		n := 0
		first = js.Undefined()
		for _, item := range rows {
			match := true
			for _, t := range tokens {
				if !strings.Contains(item.name, t) {
					match = false
					break
				}
			}
			item.row.Set("hidden", !match)
			if match {
				if n == 0 {
					first = item.link
				}
				n++
			}
		}
		msg := fmt.Sprintf("%d of %d projects", n, len(rows))
		if n == 0 {
			msg = "No matching titles"
		}
		if !order.Truthy() && len(tokens) == 0 {
			msg = ""
		}
		setText(count, msg)
	}
	if order.Truthy() {
		scope.on(order, "change", func(js.Value) {
			key := order.Get("value").String()
			sort.Slice(rows, func(i, j int) bool {
				a, b := rows[i], rows[j]
				switch {
				case key == "gaps" && a.gaps != b.gaps:
					return a.gaps > b.gaps
				case key == "open" && a.open != b.open:
					return a.open > b.open
				case key == "title" && a.name != b.name:
					return a.name < b.name
				}
				return a.original < b.original
			})
			group := list.Get("ownerDocument").Call("createDocumentFragment")
			for _, item := range rows {
				group.Call("appendChild", item.row)
			}
			list.Call("appendChild", group)
			filter()
		})
	}
	scope.on(input, "input", func(js.Value) { filter() })
	scope.on(input, "keydown", func(e js.Value) {
		if e.Get("isComposing").Bool() {
			return
		}
		switch e.Get("key").String() {
		case "Enter":
			e.Call("preventDefault")
			if first.Truthy() {
				first.Call("focus")
			}
		case "Escape":
			e.Call("preventDefault")
			input.Set("value", "")
			filter()
		}
	})
	filter()
	root.Set("hidden", false)
	return scope.Dispose
}
