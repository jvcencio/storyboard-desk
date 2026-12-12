//go:build js && wasm

package main

import (
	"syscall/js"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

type cueRow struct {
	audition.Cue
	offset int64
}

// Lists use delegated events. Keep the unchanged prefix and suffix when
// someone edits, inserts or removes a cue, including in the middle of a song.
// No DOM handles are retained between updates.
func updateCueRows[T comparable](parent js.Value, prior *[]T, items []T, makeNode func(int, T) js.Value) {
	old := *prior
	first := 0
	for first < len(old) && first < len(items) && old[first] == items[first] {
		first++
	}
	if first == len(old) && first == len(items) {
		return
	}
	end, newEnd := len(old), len(items)
	for first < end && first < newEnd && old[end-1] == items[newEnd-1] {
		end--
		newEnd--
	}
	group := parent.Get("ownerDocument").Call("createDocumentFragment")
	for j := first; j < newEnd; j++ {
		group.Call("appendChild", makeNode(j, items[j]))
	}
	if first == 0 && end == len(old) {
		parent.Call("replaceChildren", group)
	} else {
		children := parent.Get("children")
		for j := end - 1; j >= first; j-- {
			children.Index(j).Call("remove")
		}
		next := js.Null()
		if end < len(old) {
			next = children.Index(first)
		}
		parent.Call("insertBefore", group, next)
	}
	*prior = items
}
