package main

import (
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/command"
	"m31labs.dev/gosx/controller"
	"m31labs.dev/gosx/island"
)

const (
	workbenchSidebarDefault   = 228
	workbenchSidebarMin       = 180
	workbenchSidebarMax       = 420
	workbenchStorageNamespace = "storyboard:studio"
	workbenchSignalSidebar    = "$layout.sidebar"
	workbenchSignalTheme      = "$studio.theme"
	workbenchSignalShortcuts  = "$layout.shortcutsOpen"
)

// workspaceWorkbenchCommands defines the platform-aware keyboard command
// registry for Storyboard Desk's studio workbench.
func workspaceWorkbenchCommands(w workspacePage) []command.Command {
	return []command.Command{
		{
			ID:            "shot.save",
			Title:         "Save shot brief",
			Group:         "Editing",
			Keys:          []string{"Mod+S"},
			AllowEditable: true,
			Action:        workbenchSaveAction(w),
		},
		{
			ID:     "nav.board",
			Title:  "Storyboard",
			Group:  "Navigate",
			Keys:   []string{"Alt+1"},
			Action: command.Action{Signal: "$studio.nav", Value: "board"},
		},
		{
			ID:     "nav.review",
			Title:  "Review sequence",
			Group:  "Navigate",
			Keys:   []string{"Alt+2"},
			Action: command.Action{Signal: "$studio.nav", Value: "review"},
		},
		{
			ID:     "nav.library",
			Title:  "Media Library",
			Group:  "Navigate",
			Keys:   []string{"Alt+3"},
			Action: command.Action{Signal: "$studio.nav", Value: "library"},
		},
		{
			ID:     "nav.generate",
			Title:  "Generate",
			Group:  "Navigate",
			Keys:   []string{"Alt+4"},
			Action: command.Action{Signal: "$studio.nav", Value: "generate"},
		},
		{
			ID:     "nav.music",
			Title:  "Music & lyrics",
			Group:  "Navigate",
			Keys:   []string{"Alt+5"},
			Action: command.Action{Signal: "$studio.nav", Value: "music"},
		},
		{
			ID:     "nav.sections",
			Title:  "Song sections",
			Group:  "Navigate",
			Keys:   []string{"Alt+6"},
			Action: command.Action{Signal: "$studio.nav", Value: "sections"},
		},
		{
			ID:     "blocking.open",
			Title:  "Open 3D blocking",
			Group:  "Workspace",
			Keys:   []string{"Alt+B"},
			Action: command.Action{Signal: "$studio.nav", Value: "blocking"},
		},
		{
			ID:            "theme.toggle",
			Title:         "Screening-room theme",
			Group:         "Appearance",
			Keys:          []string{"Mod+Shift+L"},
			AllowEditable: true,
			Action:        command.Action{Signal: "$studio.command", Value: "theme.toggle"},
		},
		{
			ID:     "help.shortcuts",
			Title:  "Keyboard shortcuts",
			Group:  "Help",
			Keys:   []string{"?"},
			Action: command.Action{Signal: "$studio.command", Value: "help.shortcuts"},
		},
	}
}

func workbenchSaveAction(w workspacePage) command.Action {
	action := command.Action{Signal: "$studio.command", Value: "shot.save"}
	switch w.view {
	case "board":
		if w.shot != nil {
			action.Submit = `#shot-editor form[action="/save"]`
		}
	case "direction":
		if w.project != nil {
			action.Submit = `form[action="/project"]`
		}
	case "blocking":
		if w.shot != nil {
			action.Submit = `form[action="/blocking/save"]`
		}
	}
	return action
}

// workspaceWorkbenchController returns the declarative GoSX controller that
// persists studio layout and theme signals in browser localStorage.
func workspaceWorkbenchController() controller.Config {
	return controller.Config{
		Name: "studio-workbench",
		Root: "body",
		Storage: &controller.Storage{
			Area:      "local",
			Namespace: workbenchStorageNamespace,
			Load: []controller.StorageSlot{
				{Key: "sidebar", Signal: workbenchSignalSidebar},
				{Key: "theme", Signal: workbenchSignalTheme},
				{Key: "shortcuts", Signal: workbenchSignalShortcuts},
			},
			Save: []controller.StorageSlot{
				{Key: "sidebar", Signal: workbenchSignalSidebar},
				{Key: "theme", Signal: workbenchSignalTheme},
				{Key: "shortcuts", Signal: workbenchSignalShortcuts},
			},
		},
	}
}

// registerWorkspaceWorkbench enables the opt-in GoSX workbench chunk, studio
// keyboard commands, and persistent layout/theme controller on local pages.
func registerWorkspaceWorkbench(renderer *island.Renderer, w workspacePage) {
	if renderer == nil || w.shared {
		return
	}
	_ = renderer.AddCommands(workspaceWorkbenchCommands(w)...)
	_ = renderer.RequireFeature("workbench")
	renderer.RegisterController(workspaceWorkbenchController())
}

func workbenchViewShortcut(view string) string {
	switch view {
	case "board":
		return "Alt+1"
	case "review":
		return "Alt+2"
	case "library":
		return "Alt+3"
	case "generate":
		return "Alt+4"
	case "music":
		return "Alt+5"
	case "sections":
		return "Alt+6"
	case "blocking":
		return "Alt+B"
	default:
		return ""
	}
}

func (w workspacePage) viewTabLink(view, label, class string) gosx.Node {
	pairs := []string{"href", w.href(view, ""), "class", class, "data-studio-view", view}
	if chord := workbenchViewShortcut(view); chord != "" {
		if shortcuts := command.KeyShortcuts(chord); shortcuts != "" {
			pairs = append(pairs, "aria-keyshortcuts", shortcuts)
		}
	}
	return el("a", attrs(pairs...), txt(label))
}

func (w workspacePage) workbenchTopbar(saveStatus string) gosx.Node {
	return cls("header", "topbar",
		cls("span", "topbar-title", txt("WORKBENCH / "+shotText(w.project, "title"))),
		cls("div", "topbar-actions",
			WorkspaceBadge(WorkspaceBadgeProps{ID: "download-status", Class: "fine", Role: "status", Text: ""}),
			w.workbenchShortcutBar(),
			cls("span", "status", attrs("id", "save-status"), txt(saveStatus)),
		),
	)
}

func (w workspacePage) workbenchShortcutBar() gosx.Node {
	return ShortcutBar(ShortcutBarProps{
		ThemeCommandID:    "theme.toggle",
		ThemeKeyShortcuts: command.KeyShortcuts("Mod+Shift+L"),
		ThemeLabel:        "Screening room",
		HelpCommandID:     "help.shortcuts",
		HelpKeyShortcuts:  command.KeyShortcuts("?"),
		HelpLabel:         "Shortcuts ?",
	})
}

func (w workspacePage) workbenchShortcutsDrawer() gosx.Node {
	cmds := workspaceWorkbenchCommands(w)
	rows := make([]gosx.Node, 0, len(cmds))
	for _, cmd := range cmds {
		keyLabel := strings.Join(cmd.Keys, " / ")
		rows = append(rows, ShortcutRow(ShortcutRowProps{
			CommandID:    cmd.ID,
			Group:        cmd.Group,
			Title:        cmd.Title,
			KeyLabel:     keyLabel,
			KeyShortcuts: command.KeyShortcuts(cmd.Keys...),
		}))
	}
	return el("details",
		attrs(
			"id", "studio-shortcuts-drawer",
			"class", "paper studio-shortcuts-drawer",
			"data-gosx-collapsible", workbenchSignalShortcuts,
		),
		el("summary",
			attrs("class", "studio-shortcuts-summary"),
			txt("Studio keyboard shortcuts"),
			el("kbd", attrs("class", "studio-kbd"), txt("?")),
		),
		cls("div", "studio-shortcuts-grid", gosx.Fragment(rows...)),
		cls("p", "fine studio-shortcuts-hint", txt("Mod uses Cmd on macOS and Ctrl on Linux/Windows. Drag the sidebar divider or focus it with Arrow keys to resize; double-click or press Backspace to reset.")),
	)
}

func studioToastRegion() gosx.Node {
	return el("div", attrs(
		"id", "studio-toast-region",
		"class", "studio-toast-region",
		"role", "status",
		"aria-live", "polite",
		"aria-atomic", "false",
	))
}

func (w workspacePage) workbenchShell(sidebar, workspace gosx.Node) gosx.Node {
	splitter := StudioSplitter(StudioSplitterProps{
		Signal: workbenchSignalSidebar,
		Label:  "Resize project sidebar",
		Min:    strconv.Itoa(workbenchSidebarMin),
		Max:    strconv.Itoa(workbenchSidebarMax),
		Value:  strconv.Itoa(workbenchSidebarDefault),
		Reset:  strconv.Itoa(workbenchSidebarDefault),
	})
	return el("div",
		attrs(
			"id", "studio-shell",
			"class", "studio-shell",
			"data-gosx-bind-style", "--sbd-sidebar:"+workbenchSignalSidebar+":px",
		),
		sidebar,
		splitter,
		workspace,
		studioToastRegion(),
	)
}
