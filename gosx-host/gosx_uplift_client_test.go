package main

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"m31labs.dev/gosx"
)

func TestHandoffViewRendersSanitizedMarkdownPlusPlusPacket(t *testing.T) {
	f := newStudioContractFixture(t)

	u := "http://127.0.0.1:4492" + pageURL(f.projectID, "handoff", f.shotID, "")
	req := httptest.NewRequest(http.MethodGet, u, nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=handoff status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertStrictStudioCSP(t, "view=handoff", rec.Header())

	body := rec.Body.String()
	assertNoInlineStyleAttr(t, "view=handoff", body)

	requiredMarkup := []string{
		`id="claude-brief"`,
		`data-copy="claude-brief"`,
		`id="handoff-markdown-preview"`,
		`data-handoff-markdown="true"`,
		`<summary>Rendered Markdown++ Production Packet</summary>`,
		`<h1 id="storyboard-direction-review-packet">Storyboard Direction Review Packet</h1>`,
		`class="admonition admonition-important"`,
		`<h2 id="directing-continuity-guidelines">Directing &amp; Continuity Guidelines</h2>`,
		`<h2 id="scoped-shots-summary">Scoped Shots Summary</h2>`,
		`<table>`,
		`<h2 id="return-schema-example">RETURN SCHEMA EXAMPLE</h2>`,
		`<code class="language-json">`,
		`Porch Arrival`,
		`Studio Contract Feature`,
	}
	for _, want := range requiredMarkup {
		if !strings.Contains(body, want) {
			t.Errorf("view=handoff missing expected Markdown++ packet markup %q", want)
		}
	}
}

func TestRenderHandoffMarkdownPacketSanitizesUntrustedInputsAndZeroInlineStyles(t *testing.T) {
	store := testStore(t)
	raw := ProjectDocument{
		"title":  rawValue(`Untrusted <script>alert(1)</script> | "Title"`),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{
				"title":   rawValue(`Hero <img src=x onerror="evil()"> | [bad](javascript:alert(1))`),
				"scene":   rawValue(`Scene 1 <style>body{display:none}</style>`),
				"purpose": rawValue(`<div style="color:red" onclick="steal()">Beat</div>`),
			},
		}),
	}
	p, err := store.CreateTemplate(raw)
	if err != nil {
		t.Fatalf("CreateTemplate: %v", err)
	}
	pid := shotText(p, "id")
	shots, err := documentShots(p)
	if err != nil || len(shots) == 0 {
		t.Fatalf("documentShots: %v", err)
	}
	sid := shotText(shots[0], "id")

	packet, err := claudeHandoff(p, "", sid)
	if err != nil {
		t.Fatalf("claudeHandoff: %v", err)
	}

	// Also exercise direct Markdown++ rendering with injected raw HTML / unsafe links.
	adversarial := packet + "\n\n<script>evil()</script>\n\n[xss](javascript:alert(1))\n"
	rendered := gosx.RenderHTML(renderHandoffMarkdownPacket(adversarial))
	assertNoInlineStyleAttr(t, "renderHandoffMarkdownPacket(adversarial)", rendered)

	docNode, err := html.Parse(strings.NewReader("<div>" + rendered + "</div>"))
	if err != nil {
		t.Fatalf("html.Parse(rendered): %v", err)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "iframe", "object", "embed", "form":
				t.Errorf("sanitized Markdown++ DOM contained forbidden element <%s>", n.Data)
			}
			for _, a := range n.Attr {
				key := strings.ToLower(a.Key)
				if key == "style" || strings.HasPrefix(key, "on") {
					t.Errorf("sanitized Markdown++ DOM contained forbidden attribute %s=%q on <%s>", a.Key, a.Val, n.Data)
				}
				if (key == "href" || key == "src") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
					t.Errorf("sanitized Markdown++ DOM contained javascript: URL %s=%q", a.Key, a.Val)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(docNode)

	// Verify HTTP view=handoff for this untrusted project also serves cleanly with zero inline styles.
	h := &workspaceHandler{store: store, csrf: "uplift-csrf"}
	t.Cleanup(func() { h.Close() })
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492"+pageURL(pid, "handoff", sid, ""), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=handoff untrusted project status = %d", rec.Code)
	}
	assertStrictStudioCSP(t, "view=handoff untrusted", rec.Header())
	assertNoInlineStyleAttr(t, "view=handoff untrusted", rec.Body.String())
}

func TestExportClaudeIncludesMarkdownPlusPlusAndPlainTextPackets(t *testing.T) {
	f := newStudioContractFixture(t)

	rel, err := f.store.ExportClaude(f.projectID, "", f.shotID)
	if err != nil {
		t.Fatalf("ExportClaude: %v", err)
	}
	zipPath := filepath.Join(f.store.path, f.projectID, filepath.FromSlash(rel))
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("zip.OpenReader(%s): %v", zipPath, err)
	}
	defer zr.Close()

	entries := map[string]bool{}
	for _, zf := range zr.File {
		entries[zf.Name] = true
	}
	for _, want := range []string{"CLAUDE_HANDOFF.txt", "CLAUDE_HANDOFF.md", "START_HERE.txt"} {
		if !entries[want] {
			t.Errorf("ExportClaude archive missing %q (got %v)", want, entries)
		}
	}
}

func TestClientGoSXToastAndDraftGuardUpliftWiring(t *testing.T) {
	readClientFile := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("client", name))
		if err != nil {
			t.Fatalf("read client/%s: %v", name, err)
		}
		return string(data)
	}

	workbenchSrc := readClientFile("workbench_js_wasm.go")
	if !strings.Contains(workbenchSrc, `"m31labs.dev/gosx/client/toast"`) || !strings.Contains(workbenchSrc, "toast.Mount(") {
		t.Errorf("workbench_js_wasm.go must delegate toast stack to m31labs.dev/gosx/client/toast")
	}
	for _, legacy := range []string{"type studioToastEntry", `Call("setTimeout"`, `Call("clearTimeout"`} {
		if strings.Contains(workbenchSrc, legacy) {
			t.Errorf("workbench_js_wasm.go still contains legacy bespoke toast code %q", legacy)
		}
	}

	formsSrc := readClientFile("forms_js_wasm.go")
	if !strings.Contains(formsSrc, `"m31labs.dev/gosx/client/draftguard"`) || !strings.Contains(formsSrc, "draftguard.Mount(") {
		t.Errorf("forms_js_wasm.go must delegate dirty-form tracking to m31labs.dev/gosx/client/draftguard")
	}
	if strings.Contains(formsSrc, "beforeunload") {
		t.Errorf("forms_js_wasm.go should rely on draftguard.Mount for beforeunload handling")
	}

	boardUXSrc := readClientFile("board_ux_js_wasm.go")
	if !strings.Contains(boardUXSrc, `"m31labs.dev/gosx/client/toast"`) || !strings.Contains(boardUXSrc, "toast.Emit(") {
		t.Errorf("board_ux_js_wasm.go must emit notifications via toast.Emit")
	}
	if strings.Contains(boardUXSrc, "CustomEvent") {
		t.Errorf("board_ux_js_wasm.go still contains manual CustomEvent constructor boilerplate")
	}
}
