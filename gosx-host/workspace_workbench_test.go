package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/command"
)

func TestWorkbenchAssetManifestAndPrecompression(t *testing.T) {
	manifest, err := editorManifest()
	if err != nil {
		t.Fatal(err)
	}
	workbenchAsset, ok := manifest.Runtime.Features["workbench"]
	if !ok || workbenchAsset.File == "" {
		t.Fatalf("manifest missing runtime feature workbench: %+v", manifest.Runtime.Features)
	}
	for name, asset := range map[string]struct {
		file             string
		gzipSize, brSize int64
	}{
		"workbench": {
			file:     workbenchAsset.File,
			gzipSize: workbenchAsset.GzipSize,
			brSize:   workbenchAsset.BrotliSize,
		},
		"controllers": {
			file:     manifest.Runtime.BootstrapFeatureControllers.File,
			gzipSize: manifest.Runtime.BootstrapFeatureControllers.GzipSize,
			brSize:   manifest.Runtime.BootstrapFeatureControllers.BrotliSize,
		},
		"scene3d-zoom": {
			file:     manifest.Runtime.BootstrapFeatureScene3DZoom.File,
			gzipSize: manifest.Runtime.BootstrapFeatureScene3DZoom.GzipSize,
			brSize:   manifest.Runtime.BootstrapFeatureScene3DZoom.BrotliSize,
		},
		"controller-input": {
			file:     manifest.Runtime.BootstrapControllerInput.File,
			gzipSize: manifest.Runtime.BootstrapControllerInput.GzipSize,
			brSize:   manifest.Runtime.BootstrapControllerInput.BrotliSize,
		},
	} {
		if asset.file == "" {
			t.Fatalf("%s asset file is empty", name)
		}
		if asset.gzipSize <= 0 || asset.brSize <= 0 {
			t.Fatalf("%s asset missing precompressed sizes: gz=%d br=%d", name, asset.gzipSize, asset.brSize)
		}
		h := &workspaceHandler{}
		for _, enc := range []struct{ accept, want string }{
			{"", ""},
			{"gzip", "gzip"},
			{"gzip, br", "br"},
		} {
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/client/assets/runtime/"+asset.file, nil)
			if enc.accept != "" {
				r.Header.Set("Accept-Encoding", enc.accept)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("%s (%q): status=%d", name, enc.accept, w.Code)
			}
			if got := w.Header().Get("Content-Encoding"); got != enc.want {
				t.Fatalf("%s (%q): Content-Encoding=%q want %q", name, enc.accept, got, enc.want)
			}
			if w.Body.Len() == 0 {
				t.Fatalf("%s (%q): empty body", name, enc.accept)
			}
		}
	}
}

func TestWorkspaceWorkbenchCommandsContract(t *testing.T) {
	page := workspacePage{
		view:    "board",
		project: ProjectDocument{"id": rawValue("p1"), "title": rawValue("Demo")},
		shot:    ProjectDocument{"id": rawValue("s1"), "title": rawValue("Shot 1")},
	}
	cmds := workspaceWorkbenchCommands(page)
	if err := command.Validate(cmds); err != nil {
		t.Fatalf("commands failed validation: %v", err)
	}

	wantChords := map[string]string{
		"shot.save":      "Mod+S",
		"nav.board":      "Alt+1",
		"nav.review":     "Alt+2",
		"nav.library":    "Alt+3",
		"nav.generate":   "Alt+4",
		"nav.music":      "Alt+5",
		"nav.sections":   "Alt+6",
		"blocking.open":  "Alt+B",
		"theme.toggle":   "Mod+Shift+L",
		"help.shortcuts": "?",
	}
	seen := map[string]command.Command{}
	for _, cmd := range cmds {
		seen[cmd.ID] = cmd
	}
	for id, chord := range wantChords {
		cmd, ok := seen[id]
		if !ok {
			t.Fatalf("missing registered command %q", id)
		}
		if len(cmd.Keys) == 0 || cmd.Keys[0] != chord {
			t.Fatalf("command %q keys = %v, want %q", id, cmd.Keys, chord)
		}
		if _, err := command.ParseChord(chord); err != nil {
			t.Fatalf("command %q chord %q invalid: %v", id, chord, err)
		}
	}
	if !seen["shot.save"].AllowEditable {
		t.Fatal("shot.save must allow editable targets so Mod+S works while typing in the shot brief")
	}
	if seen["shot.save"].Action.Submit != `#shot-editor form[action="/save"]` {
		t.Fatalf("board shot.save submit selector = %q", seen["shot.save"].Action.Submit)
	}

	// Verify view-specific save submit selectors stay safe across views.
	for _, tc := range []struct {
		view, wantSubmit string
	}{
		{"direction", `form[action="/project"]`},
		{"blocking", `form[action="/blocking/save"]`},
		{"review", ""},
	} {
		p := page
		p.view = tc.view
		if got := workbenchSaveAction(p).Submit; got != tc.wantSubmit {
			t.Fatalf("view %q save submit = %q, want %q", tc.view, got, tc.wantSubmit)
		}
	}
}

func TestWorkspaceDocumentPublishesWorkbenchAndControllerContract(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "token"}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "board", "", ""), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET board status = %d", w.Code)
	}
	body := w.Body.String()

	// Extract and verify the #gosx-document contract JSON.
	start := strings.Index(body, `id="gosx-document"`)
	if start < 0 {
		t.Fatal("missing #gosx-document contract")
	}
	gt := strings.Index(body[start:], ">")
	end := strings.Index(body[start+gt+1:], "</script>")
	if gt < 0 || end < 0 {
		t.Fatal("malformed #gosx-document script")
	}
	var contract struct {
		Assets map[string]any `json:"assets"`
	}
	if err := json.Unmarshal([]byte(body[start+gt+1:start+gt+1+end]), &contract); err != nil {
		t.Fatalf("unmarshal document contract: %v", err)
	}
	for _, key := range []string{
		"bootstrapFeatureWorkbenchPath",
		"bootstrapFeatureControllersPath",
		"bootstrapControllerInputPath",
	} {
		val, _ := contract.Assets[key].(string)
		if !strings.HasPrefix(val, "/client/assets/runtime/") {
			t.Fatalf("document contract %s = %q, want /client/assets/runtime/... URL", key, val)
		}
	}

	// Verify registered commands, features, and controller storage appear in the hydration manifest.
	for _, want := range []string{
		`"features":["workbench"]`,
		`"id":"shot.save"`,
		`"id":"nav.board"`,
		`"id":"blocking.open"`,
		`"id":"theme.toggle"`,
		`"id":"help.shortcuts"`,
		`"namespace":"storyboard:studio"`,
		`"signal":"$layout.sidebar"`,
		`"signal":"$studio.theme"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page HTML missing manifest entry %s", want)
		}
	}

	// Verify resizable split-pane markup, theme toggle, aria-keyshortcuts, and shortcuts drawer.
	for _, want := range []string{
		`id="studio-shell"`,
		`data-gosx-bind-style="--sbd-sidebar:$layout.sidebar:px"`,
		`data-gosx-drag="$layout.sidebar"`,
		`data-gosx-drag-axis="x"`,
		`data-gosx-drag-scale="1"`,
		`role="separator"`,
		`data-gosx-command="theme.toggle"`,
		`data-studio-theme-toggle="true"`,
		`aria-keyshortcuts="Control+Shift+L Meta+Shift+L"`,
		`data-gosx-command="help.shortcuts"`,
		`aria-keyshortcuts="?"`,
		`aria-keyshortcuts="Alt+1"`,
		`aria-keyshortcuts="Alt+6"`,
		`aria-keyshortcuts="Control+S Meta+S"`,
		`id="studio-shortcuts-drawer"`,
		`data-gosx-collapsible="$layout.shortcutsOpen"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page HTML missing workbench markup %s", want)
		}
	}

	// Verify CSP safety: no inline style="..." attribute emitted by workbench markup.
	if strings.Contains(body, ` style="`) {
		t.Error("page HTML emitted inline style attribute, which violates style-src 'self' CSP")
	}
}

func TestWorkbenchCSSIncludesSidebarVariableAndScreeningRoomTheme(t *testing.T) {
	data, err := workspaceAssets.ReadFile("workspace.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	for _, want := range []string{
		"--sbd-sidebar:228px",
		"var(--sbd-sidebar,228px)",
		".studio-splitter",
		"touch-action: none",
		`[data-theme="screening"]`,
		".studio-shortcuts-drawer",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("workspace.css missing %q", want)
		}
	}
}

func TestStrictGoSXComponentsRenderAndEscape(t *testing.T) {
	header := gosx.RenderHTML(ProjectHeader(ProjectHeaderProps{
		Eyebrow: "STUDIO",
		Title:   `Act <1> & "Intro"`,
		Brief:   "Opening beat",
		Stats:   "3 shots · 12.0 seconds",
	}))
	if !strings.Contains(header, "Act &lt;1&gt; &amp; &#34;Intro&#34;") || !strings.Contains(header, `class="project-bar"`) {
		t.Fatalf("unexpected ProjectHeader output: %s", header)
	}

	badge := gosx.RenderHTML(WorkspaceBadge(WorkspaceBadgeProps{
		ID:    "studio-status",
		Class: "status",
		Role:  "status",
		Text:  "Ready",
	}))
	if !strings.Contains(badge, `id="studio-status"`) || !strings.Contains(badge, ">Ready<") {
		t.Fatalf("unexpected WorkspaceBadge output: %s", badge)
	}

	splitter := gosx.RenderHTML(StudioSplitter(StudioSplitterProps{
		Signal: "$layout.sidebar",
		Label:  "Resize project sidebar",
		Min:    "180",
		Max:    "420",
		Value:  "228",
		Reset:  "228",
	}))
	for _, want := range []string{`role="separator"`, `data-gosx-drag="$layout.sidebar"`, `data-gosx-drag-scale="1"`, `data-gosx-drag-reset="228"`} {
		if !strings.Contains(splitter, want) {
			t.Fatalf("StudioSplitter missing %s: %s", want, splitter)
		}
	}

	bar := gosx.RenderHTML(ShortcutBar(ShortcutBarProps{
		ThemeCommandID:    "theme.toggle",
		ThemeKeyShortcuts: command.KeyShortcuts("Mod+Shift+L"),
		ThemeLabel:        "Screening room",
		HelpCommandID:     "help.shortcuts",
		HelpKeyShortcuts:  command.KeyShortcuts("?"),
		HelpLabel:         "Shortcuts ?",
	}))
	for _, want := range []string{`data-gosx-command="theme.toggle"`, `aria-keyshortcuts="Control+Shift+L Meta+Shift+L"`, `data-gosx-command="help.shortcuts"`} {
		if !strings.Contains(bar, want) {
			t.Fatalf("ShortcutBar missing %s: %s", want, bar)
		}
	}

	row := gosx.RenderHTML(ShortcutRow(ShortcutRowProps{
		CommandID:    "shot.save",
		Group:        "Editing",
		Title:        "Save shot brief",
		KeyLabel:     "Mod+S",
		KeyShortcuts: command.KeyShortcuts("Mod+S"),
	}))
	for _, want := range []string{`data-gosx-command="shot.save"`, `aria-keyshortcuts="Control+S Meta+S"`, `<kbd class="studio-kbd">Mod+S</kbd>`} {
		if !strings.Contains(row, want) {
			t.Fatalf("ShortcutRow missing %s: %s", want, row)
		}
	}
}

func TestWorkbenchBlockingViewAndSharedIsolation(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "token"}

	// Blocking view publishes workbench commands + theme/shortcuts controls without inline style.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "blocking", "", ""), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET blocking status = %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`bootstrapFeatureWorkbenchPath`,
		`"id":"shot.save"`,
		`"submit":"form[action=\"/blocking/save\"]"`,
		`data-gosx-command="theme.toggle"`,
		`id="studio-shortcuts-drawer"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("blocking page missing %s", want)
		}
	}

	// Shared room pages do not register local workbench storage/commands.
	renderer, err := editorRuntime()
	if err != nil {
		t.Fatal(err)
	}
	registerWorkspaceWorkbench(renderer, workspacePage{shared: true})
	if len(renderer.Manifest().Commands) != 0 || len(renderer.Manifest().Controllers) != 0 {
		t.Fatalf("shared page unexpectedly registered workbench commands=%d controllers=%d",
			len(renderer.Manifest().Commands), len(renderer.Manifest().Controllers))
	}
}
