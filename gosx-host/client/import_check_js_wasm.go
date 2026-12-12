//go:build js && wasm

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"syscall/js"
	"time"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/mediafile"
	"m31labs.dev/gosx/client/browser"
	"m31labs.dev/gosx/client/jsutil"
)

// Read a bounded slice at a time so a large video never needs a second
// full-sized browser buffer. Only its SHA-256 goes to the local lab.
func importFingerprint(ctx context.Context, file js.Value, report func(int)) (string, error) {
	const block = 1 << 20
	size := file.Get("size").Int()
	if size <= 0 || size > 256<<20 {
		return "", fmt.Errorf("Choose a nonempty file up to 256 MiB.")
	}
	h := sha256.New()
	buf := make([]byte, min(block, size))
	for start := 0; start < size; start += block {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		end := min(size, start+block)
		slice := file.Call("slice", start, end)
		data, e := jsutil.AwaitPromiseContext(ctx, slice.Call("arrayBuffer"))
		if e != nil || ctx.Err() != nil {
			return "", fmt.Errorf("Could not finish reading this file.")
		}
		n := js.CopyBytesToGo(buf, js.Global().Get("Uint8Array").New(data))
		if n != end-start {
			return "", fmt.Errorf("The file changed while reading. Choose it again.")
		}
		h.Write(buf[:n])
		report(int(int64(end) * 100 / int64(size)))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (ui *capabilities) bindImportCheck(root js.Value) {
	form := closest(root, "form")
	input := query(form, "input[type=file]")
	button, status := query(root, "[data-check-file]"), query(root, "[role=status]")
	warning := query(root, "[data-import-warning]")
	kind, submit := query(form, "[name=kind]"), query(form, "button[type=submit]")
	validate := func() {
		message := ""
		var name string
		if input.Get("files").Length() == 1 {
			chosen := input.Get("files").Index(0)
			name = chosen.Get("name").String()
			key := kind.Get("value").String()
			_, invalid := mediafile.Extension(key, name)
			if size := chosen.Get("size").Float(); size <= 0 || size > 256<<20 {
				message = "Choose a nonempty file up to 256 MiB."
				name = ""
			} else if invalid != nil {
				switch key {
				case "soundtrack":
					message = "Choose a PCM WAV. To try an MP3 first, open Song auditions."
				case "reference":
					message = "Choose a PNG, JPEG or WebP reference."
				default:
					message = "The filename does not match the selected type. Choose an image for a sketch or keyframe, or a video for a clip."
				}
			}
		}
		each(warning, "[data-use-kind]", func(btn js.Value) {
			_, e := mediafile.Extension(attr(btn, "data-use-kind"), name)
			btn.Set("hidden", kind.Get("tagName").String() != "SELECT" || e != nil)
		})
		warning.Set("hidden", message == "")
		setText(query(warning, "strong"), message)
		input.Call("setCustomValidity", message)
		submit.Set("disabled", message != "")
	}
	ui.on(warning, "click", func(e js.Value) {
		btn := closest(e.Get("target"), "[data-use-kind]")
		if !btn.Truthy() || kind.Get("tagName").String() != "SELECT" {
			return
		}
		kind.Set("value", attr(btn, "data-use-kind"))
		validate()
		kind.Call("focus")
	})
	ui.on(kind, "change", func(js.Value) { validate() })
	var stop context.CancelFunc
	var serial int
	reset := func() {
		serial++
		if stop != nil {
			stop()
			stop = nil
		}
		button.Set("textContent", "Check for an existing copy")
		setText(status, "")
		root.Set("hidden", input.Get("files").Length() != 1)
	}
	ui.on(input, "change", func(js.Value) { reset(); validate() })
	ui.on(button, "click", func(js.Value) {
		if stop != nil {
			reset()
			setText(status, "Check canceled.")
			return
		}
		reset()
		if input.Get("files").Length() != 1 {
			return
		}
		file := input.Get("files").Index(0)
		values := url.Values{}
		for _, k := range []string{"csrf", "project", "revision"} {
			values.Set(k, form.Get("elements").Call("namedItem", k).Get("value").String())
		}
		ctx, cancel := context.WithTimeout(ui.ctx, 3*time.Minute)
		stop = cancel
		version := serial
		active := func() bool { return !ui.disposed && serial == version }
		setText(button, "Cancel check")
		setText(status, "Reading the chosen file…")
		go func() {
			defer cancel()
			defer func() {
				failed := recover() != nil
				if !active() {
					return
				}
				stop = nil
				setText(button, "Check for an existing copy")
				if failed {
					setText(status, "Could not check this file. Try again.")
				}
			}()
			hash, err := importFingerprint(ctx, file, func(n int) {
				if active() {
					setText(status, fmt.Sprintf("Reading the chosen file · %d%%", n))
				}
			})
			if !active() {
				return
			}
			if err != nil {
				setText(status, err.Error())
				return
			}
			values.Set("sha256", hash)
			setText(status, "Verifying any matching copies in this project…")
			response, err := browser.Fetch(ctx, browser.FetchRequest{URL: "/match-import", Method: "POST", ContentType: "application/x-www-form-urlencoded", Body: []byte(values.Encode())})
			if !active() {
				return
			}
			if err != nil || response.Status != 200 {
				message := "Could not check for matches. Try again."
				if response.Status == 409 {
					message = "The board changed. Reopen this project before importing."
				}
				setText(status, message)
				return
			}
			r := js.Global().Get("JSON").Call("parse", string(response.Body))
			setText(status, r.Get("Message").String())
			items := r.Get("Items")
			if !items.Truthy() {
				return
			}
			for i := 0; i < items.Length(); i++ {
				item := items.Index(i)
				row := ui.doc.Call("createElement", "div")
				label := item.Get("Label").String()
				if href := item.Get("Href").String(); strings.HasPrefix(href, "/?") {
					link := ui.doc.Call("createElement", "a")
					link.Set("className", "ready-link")
					link.Set("target", "_blank")
					link.Set("rel", "noopener")
					link.Set("href", href)
					setText(link, label+" ↗")
					row.Call("appendChild", link)
				} else {
					row.Call("append", label)
				}
				state := ui.doc.Call("createElement", "span")
				setText(state, item.Get("Status").String())
				row.Call("appendChild", state)
				status.Call("appendChild", row)
			}
		}()
	})
}
