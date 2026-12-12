//go:build js && wasm

package main

import (
	"context"
	"encoding/csv"
	"strings"
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
)

// Keep the ordinary links usable without EventSource and in new tabs.
// Stream messages contain data only, never browser markup.
func mountFileCheck(ctx context.Context, root js.Value) func() {
	ctor := js.Global().Get("EventSource")
	if ctor.Type() != js.TypeFunction {
		return func() {}
	}
	scope := newEventScope(ctx)
	doc := root.Get("ownerDocument")
	summary, status := query(root, "summary"), query(root, ".check-status")
	actions, busy := query(root, ".file-actions"), query(root, ".check-progress")
	dismiss := query(root, "[data-dismiss-check]")
	progress := query(busy, "progress")
	var stream js.Value
	var events *eventScope
	var csvURL, copiesURL string
	warnings := func(selected js.Value) {
		each(doc, "[data-source-warning]", func(row js.Value) {
			label := ""
			if selected.Truthy() {
				if v := selected.Get(attr(row, "data-source-warning")); v.Type() == js.TypeString {
					label = v.String()
				}
			}
			setText(row, label)
		})
	}
	clear := func() {
		releaseObjectURL(copiesURL)
		copiesURL = ""
		releaseObjectURL(csvURL)
		csvURL = ""
		each(root, "[data-file-result]", func(n js.Value) { n.Call("remove") })
		setText(summary, "Check source files")
		warnings(js.Undefined())
		dismiss.Set("hidden", true)
	}
	stop := func(message string) {
		if events != nil {
			stream.Call("close")
			events.Dispose()
			events = nil
		}
		busy.Set("hidden", true)
		actions.Set("hidden", false)
		setText(status, message)
	}
	node := func(tag, class, text string) js.Value {
		n := doc.Call("createElement", tag)
		if class != "" {
			n.Set("className", class)
		}
		if text != "" {
			setText(n, text)
		}
		return n
	}
	display := func(result js.Value) {
		setText(summary, result.Get("Summary").String())
		warnings(result.Get("Selected"))
		frag := doc.Call("createDocumentFragment")
		add := func(n js.Value) {
			n.Call("setAttribute", "data-file-result", "")
			frag.Call("appendChild", n)
		}
		add(node("p", "", result.Get("Message").String()))
		if help := result.Get("Help").String(); help != "" {
			add(node("p", "fine", help))
		}
		if copies := result.Get("Copies"); copies.Truthy() {
			details := node("details", "matching-sources", "")
			details.Call("append", node("summary", "", copies.Get("Summary").String()), node("p", "fine", copies.Get("Note").String()))
			if csv := copies.Get("CSV").String(); csv != "" {
				download := node("a", "button secondary", "Download all matching paths CSV")
				blob := js.Global().Get("Blob").New([]any{csv}, map[string]any{"type": "text/csv;charset=utf-8"})
				offerDownload(download, blob, "matching-source-paths.csv")
				copiesURL = attr(download, "href")
				details.Call("appendChild", download)
			}
			groups := copies.Get("Groups")
			for i := 0; i < groups.Length(); i++ {
				g := groups.Index(i)
				group := node("article", "", "")
				group.Call("appendChild", node("strong", "", g.Get("Label").String()))
				paths := g.Get("Paths")
				for j := 0; j < paths.Length(); j++ {
					r := paths.Index(j)
					name, href := r.Get("Name").String(), r.Get("Href").String()
					title := node("span", "", name)
					if strings.HasPrefix(href, "/?") {
						title = node("a", "ready-link", name)
						title.Set("href", href)
					}
					line := node("div", "", "")
					line.Call("append", title, node("span", "fine", r.Get("Path").String()))
					group.Call("appendChild", line)
				}
				details.Call("appendChild", group)
			}
			add(details)
		}
		issues := result.Get("Issues")
		if issues.Truthy() && issues.Length() > 0 {
			var data strings.Builder
			writer := csv.NewWriter(&data)
			writer.UseCRLF = true
			writer.Write([]string{"Source", "Relative path", "Finding"})
			download := node("a", "button secondary", "Download findings CSV")
			add(download)
			for i := 0; i < issues.Length(); i++ {
				row := issues.Index(i)
				name, path, reason, href := row.Get("Name").String(), row.Get("Path").String(), row.Get("Reason").String(), row.Get("Href").String()
				writer.Write([]string{sheet.Text(name), sheet.Text(path), sheet.Text(reason)})
				line, left := node("div", "file-problem", ""), node("div", "", "")
				title := node("span", "", name)
				if strings.HasPrefix(href, "/?") {
					title = node("a", "ready-link", name)
					title.Set("href", href)
				}
				left.Call("append", title, node("div", "fine", path))
				line.Call("append", left, node("strong", "", reason))
				add(line)
			}
			writer.Flush()
			blob := js.Global().Get("Blob").New([]any{data.String()}, map[string]any{"type": "text/csv;charset=utf-8"})
			offerDownload(download, blob, "source-file-findings.csv")
			csvURL = attr(download, "href")
		}
		root.Call("insertBefore", frag, dismiss)
		dismiss.Set("hidden", false)
		dismiss.Set("textContent", "Dismiss report")
	}
	parse := func(e js.Value) js.Value { return js.Global().Get("JSON").Call("parse", e.Get("data")) }
	scope.on(actions, "click", func(e js.Value) {
		link := closest(e.Get("target"), "a")
		if !link.Truthy() || e.Get("shiftKey").Bool() || e.Get("ctrlKey").Bool() || e.Get("metaKey").Bool() || e.Get("altKey").Bool() {
			return
		}
		e.Call("preventDefault")
		if events != nil {
			return
		}
		clear()
		events = newEventScope(scope.ctx)
		mode := "files"
		if strings.Contains(attr(link, "href"), "&check=hashes") {
			mode = "hashes"
		}
		actions.Set("hidden", true)
		busy.Set("hidden", false)
		progress.Call("removeAttribute", "value")
		setText(status, "Starting check…")
		stream = ctor.New(attr(root, "data-check-events") + "&check=" + mode)
		events.on(stream, "checking", func(msg js.Value) {
			value := parse(msg)
			setText(status, value.Get("Label").String())
			if done := value.Get("Progress"); done.Type() == js.TypeNumber {
				progress.Set("value", done.Float())
			}
		})
		events.on(stream, "error", func(js.Value) { stop("Check interrupted. Refresh the page and try again.") })
		events.on(stream, "stopped", func(msg js.Value) { stop(parse(msg).String()) })
		events.on(stream, "complete", func(msg js.Value) {
			result := parse(msg)
			stop("")
			display(result)
		})
	})
	scope.on(query(busy, "button"), "click", func(js.Value) { stop("Canceled. No results were kept.") })
	scope.on(dismiss, "click", func(e js.Value) { e.Call("preventDefault"); clear(); setText(status, "") })
	return func() { stop(""); releaseObjectURL(csvURL); releaseObjectURL(copiesURL); scope.Dispose() }
}
