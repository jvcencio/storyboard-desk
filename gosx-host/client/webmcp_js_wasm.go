//go:build js && wasm

package main

import (
	"context"
	"syscall/js"

	"m31labs.dev/gosx/client/toast"
	gosxclientwebmcp "m31labs.dev/gosx/client/webmcp"
)

// mountWebMCP bridges Storyboard Desk's W3C WebMCP manifest into navigator.modelContext
// via GoSX's client/webmcp package, becoming a zero-error no-op in browsers without WebMCP.
func mountWebMCP(parent context.Context, doc js.Value) *gosxclientwebmcp.Handle {
	return gosxclientwebmcp.Mount(parent, gosxclientwebmcp.Config{
		ManifestURL:  "/api/webmcp/tools",
		CSRFSelector: `input[name="csrf"], input[name="csrf_token"]`,
		BodyFlagAttr: "data-webmcp-ready",
		OnMutate: func(toolName string, _ []byte) {
			if status := doc.Call("getElementById", "save-status"); status.Truthy() {
				setText(status, "Updated via WebMCP")
			}
			toast.Emit("sbd:toast", toast.Item{
				Message: "Updated via WebMCP (" + toolName + ")",
				Tone:    toast.ToneSuccess,
			})
		},
	})
}
