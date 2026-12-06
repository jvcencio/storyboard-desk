//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sync"
	"syscall/js"

	"m31labs.dev/gosx/client/browser"
)

type webmcpManifest struct {
	Protocol    string               `json:"protocol"`
	MCPEndpoint string               `json:"mcpEndpoint"`
	Role        string               `json:"role"`
	Tools       []webmcpManifestTool `json:"tools"`
}

type webmcpManifestTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    bool `json:"readOnlyHint"`
		DestructiveHint bool `json:"destructiveHint"`
		IdempotentHint  bool `json:"idempotentHint"`
		OpenWorldHint   bool `json:"openWorldHint"`
	} `json:"annotations"`
}

// webmcpBridge registers Storyboard Desk tools with navigator.modelContext when
// the browser exposes the WebMCP API, and becomes a zero-error no-op otherwise.
type webmcpBridge struct {
	*eventScope
	doc      js.Value
	mc       js.Value
	endpoint string

	mu            sync.Mutex
	mode          string // "registerTool" or "provideContext"
	registered    []string
	unregisters   []js.Value
	callbacks     []js.Func
	requestSeq    int
	bridgeClosing bool
}

func mountWebMCP(parent context.Context, doc js.Value) *webmcpBridge {
	bridge := &webmcpBridge{
		eventScope: newEventScope(parent),
		doc:        doc,
		endpoint:   "/mcp",
	}
	nav := js.Global().Get("navigator")
	if !nav.Truthy() || (nav.Type() != js.TypeObject && nav.Type() != js.TypeFunction) {
		return bridge
	}
	mc := nav.Get("modelContext")
	if !mc.Truthy() || (mc.Type() != js.TypeObject && mc.Type() != js.TypeFunction) {
		return bridge
	}
	hasRegister := mc.Get("registerTool").Type() == js.TypeFunction
	hasProvide := mc.Get("provideContext").Type() == js.TypeFunction
	if !hasRegister && !hasProvide {
		return bridge
	}
	bridge.mc = mc
	go bridge.loadAndRegister(hasRegister)
	return bridge
}

func (b *webmcpBridge) loadAndRegister(useRegisterTool bool) {
	projectID, shotID := b.pageContext()
	q := url.Values{}
	if projectID != "" {
		q.Set("project", projectID)
	}
	if shotID != "" {
		q.Set("shot", shotID)
	}
	manifestURL := "/api/webmcp/tools"
	if encoded := q.Encode(); encoded != "" {
		manifestURL += "?" + encoded
	}
	resp, err := browser.Fetch(b.ctx, browser.FetchRequest{
		URL:     manifestURL,
		Method:  "GET",
		Headers: map[string]string{"Accept": "application/json"},
	})
	if err != nil || resp.Status != 200 || b.isDisposed() {
		return
	}
	var manifest webmcpManifest
	if err := json.Unmarshal(resp.Body, &manifest); err != nil || len(manifest.Tools) == 0 {
		return
	}
	if manifest.MCPEndpoint != "" {
		b.endpoint = manifest.MCPEndpoint
	}
	b.registerTools(manifest.Tools, useRegisterTool)
}

func (b *webmcpBridge) registerTools(tools []webmcpManifestTool, useRegisterTool bool) {
	b.mu.Lock()
	if b.bridgeClosing || b.disposed {
		b.mu.Unlock()
		return
	}
	if useRegisterTool {
		b.mode = "registerTool"
	} else {
		b.mode = "provideContext"
	}
	b.mu.Unlock()

	if useRegisterTool {
		for _, tool := range tools {
			desc, fn := b.buildToolDescriptor(tool)
			b.mu.Lock()
			if b.bridgeClosing || b.disposed {
				fn.Release()
				b.mu.Unlock()
				return
			}
			b.callbacks = append(b.callbacks, fn)
			b.registered = append(b.registered, tool.Name)
			b.mu.Unlock()

			ret := safeJSCall(b.mc, "registerTool", desc)
			if ret.Truthy() && (ret.Type() == js.TypeFunction || (ret.Type() == js.TypeObject && ret.Get("unregister").Type() == js.TypeFunction)) {
				b.mu.Lock()
				b.unregisters = append(b.unregisters, ret)
				b.mu.Unlock()
			}
		}
		return
	}

	toolArray := js.Global().Get("Array").New(len(tools))
	for i, tool := range tools {
		desc, fn := b.buildToolDescriptor(tool)
		b.mu.Lock()
		if b.bridgeClosing || b.disposed {
			fn.Release()
			b.mu.Unlock()
			return
		}
		b.callbacks = append(b.callbacks, fn)
		b.registered = append(b.registered, tool.Name)
		b.mu.Unlock()
		toolArray.SetIndex(i, desc)
	}
	payload := js.Global().Get("Object").New()
	payload.Set("tools", toolArray)
	safeJSCall(b.mc, "provideContext", payload)
}

func (b *webmcpBridge) buildToolDescriptor(tool webmcpManifestTool) (js.Value, js.Func) {
	desc := js.Global().Get("Object").New()
	desc.Set("name", tool.Name)
	desc.Set("description", tool.Description)
	if len(tool.InputSchema) > 0 {
		desc.Set("inputSchema", js.Global().Get("JSON").Call("parse", string(tool.InputSchema)))
	}
	ann := js.Global().Get("Object").New()
	ann.Set("readOnlyHint", tool.Annotations.ReadOnlyHint)
	ann.Set("destructiveHint", tool.Annotations.DestructiveHint)
	ann.Set("idempotentHint", tool.Annotations.IdempotentHint)
	ann.Set("openWorldHint", tool.Annotations.OpenWorldHint)
	desc.Set("annotations", ann)

	schemaHasProject, schemaHasShot := schemaAcceptsContext(tool.InputSchema)
	readOnly := tool.Annotations.ReadOnlyHint
	toolName := tool.Name

	executeFn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		var rawInput js.Value
		if len(args) > 0 {
			rawInput = args[0]
		}
		var executor js.Func
		executor = js.FuncOf(func(_ js.Value, pArgs []js.Value) any {
			resolve, reject := pArgs[0], pArgs[1]
			go func() {
				defer executor.Release()
				b.invokeTool(toolName, readOnly, schemaHasProject, schemaHasShot, rawInput, resolve, reject)
			}()
			return nil
		})
		return js.Global().Get("Promise").New(executor)
	})
	desc.Set("execute", executeFn)
	return desc, executeFn
}

func (b *webmcpBridge) invokeTool(toolName string, readOnly, schemaHasProject, schemaHasShot bool, rawInput, resolve, reject js.Value) {
	if b.isDisposed() {
		reject.Invoke(js.Global().Get("Error").New("WebMCP bridge disposed"))
		return
	}
	arguments := map[string]any{}
	if rawInput.Truthy() && rawInput.Type() == js.TypeObject {
		serialized := js.Global().Get("JSON").Call("stringify", rawInput)
		if serialized.Type() == js.TypeString {
			_ = json.Unmarshal([]byte(serialized.String()), &arguments)
		}
	}
	projectID, shotID := b.pageContext()
	if schemaHasProject && projectID != "" {
		if _, exists := arguments["project_id"]; !exists {
			arguments["project_id"] = projectID
		}
	}
	if schemaHasShot && shotID != "" {
		if _, exists := arguments["shot_id"]; !exists {
			arguments["shot_id"] = shotID
		}
	}
	b.mu.Lock()
	b.requestSeq++
	id := b.requestSeq
	b.mu.Unlock()

	rpcBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": arguments,
		},
	})
	if err != nil {
		reject.Invoke(js.Global().Get("Error").New(err.Error()))
		return
	}
	csrf := b.csrfToken()
	headers := map[string]string{
		"Accept": "application/json",
	}
	if csrf != "" {
		headers["X-Storyboard-CSRF"] = csrf
		headers["X-CSRF-Token"] = csrf
	}
	resp, err := browser.Fetch(b.ctx, browser.FetchRequest{
		URL:         b.endpoint,
		Method:      "POST",
		ContentType: "application/json",
		Headers:     headers,
		Body:        rpcBody,
	})
	if err != nil {
		reject.Invoke(js.Global().Get("Error").New(err.Error()))
		return
	}
	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp.Body, &rpcResp); err != nil {
		reject.Invoke(js.Global().Get("Error").New(fmt.Sprintf("MCP HTTP %d: %s", resp.Status, string(resp.Body))))
		return
	}
	if rpcResp.Error != nil {
		reject.Invoke(js.Global().Get("Error").New(fmt.Sprintf("MCP error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)))
		return
	}
	if !readOnly && !b.isDisposed() {
		setText(b.doc.Call("getElementById", "save-status"), "Updated via WebMCP")
	}
	if len(rpcResp.Result) == 0 {
		resolve.Invoke(js.Global().Get("Object").New())
		return
	}
	resolve.Invoke(js.Global().Get("JSON").Call("parse", string(rpcResp.Result)))
}

func (b *webmcpBridge) csrfToken() string {
	if meta := query(b.doc, `meta[name="csrf-token"]`); meta.Truthy() {
		if token := attr(meta, "content"); token != "" {
			return token
		}
	}
	if input := query(b.doc, `input[name="csrf"]`); input.Truthy() {
		if value := input.Get("value"); value.Type() == js.TypeString && value.String() != "" {
			return value.String()
		}
	}
	return ""
}

func (b *webmcpBridge) pageContext() (string, string) {
	projectID, shotID := "", ""
	if input := query(b.doc, `input[name="project"]`); input.Truthy() {
		if value := input.Get("value"); value.Type() == js.TypeString {
			projectID = value.String()
		}
	}
	if input := query(b.doc, `input[name="shot"]`); input.Truthy() {
		if value := input.Get("value"); value.Type() == js.TypeString {
			shotID = value.String()
		}
	}
	if loc := js.Global().Get("location"); loc.Truthy() {
		if search := loc.Get("search"); search.Type() == js.TypeString && search.String() != "" {
			if values, err := url.ParseQuery(search.String()[1:]); err == nil {
				if projectID == "" {
					projectID = values.Get("project")
				}
				if shotID == "" {
					shotID = values.Get("shot")
				}
			}
		}
	}
	return projectID, shotID
}

func (b *webmcpBridge) isDisposed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.bridgeClosing || b.disposed
}

func (b *webmcpBridge) Dispose() {
	b.mu.Lock()
	if b.bridgeClosing {
		b.mu.Unlock()
		return
	}
	b.bridgeClosing = true
	mode := b.mode
	names := append([]string(nil), b.registered...)
	unregs := append([]js.Value(nil), b.unregisters...)
	cbs := append([]js.Func(nil), b.callbacks...)
	b.registered = nil
	b.unregisters = nil
	b.callbacks = nil
	b.mu.Unlock()

	b.eventScope.Dispose()

	if b.mc.Truthy() {
		switch mode {
		case "registerTool":
			if len(unregs) > 0 {
				for _, u := range unregs {
					if u.Type() == js.TypeFunction {
						safeJSInvoke(u)
					} else if u.Type() == js.TypeObject && u.Get("unregister").Type() == js.TypeFunction {
						safeJSCall(u, "unregister")
					}
				}
			} else if b.mc.Get("unregisterTool").Type() == js.TypeFunction {
				for _, name := range names {
					safeJSCall(b.mc, "unregisterTool", name)
				}
			}
		case "provideContext":
			if b.mc.Get("clearContext").Type() == js.TypeFunction {
				safeJSCall(b.mc, "clearContext")
			} else if b.mc.Get("provideContext").Type() == js.TypeFunction {
				empty := js.Global().Get("Object").New()
				empty.Set("tools", js.Global().Get("Array").New(0))
				safeJSCall(b.mc, "provideContext", empty)
			}
		}
	}
	for _, fn := range cbs {
		fn.Release()
	}
}

func schemaAcceptsContext(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return false, false
	}
	_, hasProject := schema.Properties["project_id"]
	_, hasShot := schema.Properties["shot_id"]
	return hasProject, hasShot
}

func safeJSCall(target js.Value, method string, args ...any) (res js.Value) {
	defer func() { _ = recover() }()
	return target.Call(method, args...)
}

func safeJSInvoke(fn js.Value, args ...any) (res js.Value) {
	defer func() { _ = recover() }()
	return fn.Invoke(args...)
}
