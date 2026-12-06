// Code generated from components/board.gsx by gosx compile; DO NOT EDIT.
package main

import gosx "m31labs.dev/gosx"

type ShotCardProps struct {
	Title       string
	Purpose     string
	Composition string
	Action      string
	Camera      string
}

func ShotCard(props ShotCardProps, children ...gosx.Node) gosx.Node {
	return gosx.El("article", gosx.Attrs(gosx.Attr("class", "shot-card")), gosx.El("h2", gosx.Expr(props.Title)), gosx.El("p", gosx.El("strong", gosx.Text("Purpose:")), gosx.Expr(props.Purpose)), gosx.El("p", gosx.El("strong", gosx.Text("Composition:")), gosx.Expr(props.Composition)), gosx.El("p", gosx.El("strong", gosx.Text("Action:")), gosx.Expr(props.Action)), gosx.El("p", gosx.El("strong", gosx.Text("Camera:")), gosx.Expr(props.Camera)))
}

type ProjectHeaderProps struct {
	Eyebrow string
	Title   string
	Brief   string
	Stats   string
}

func ProjectHeader(props ProjectHeaderProps, children ...gosx.Node) gosx.Node {
	return gosx.El("div", gosx.Attrs(gosx.Attr("class", "studio-project-header")), gosx.El("section", gosx.Attrs(gosx.Attr("class", "project-heading")), gosx.El("p", gosx.Attrs(gosx.Attr("class", "eyebrow")), gosx.Expr(props.Eyebrow)), gosx.El("h1", gosx.Expr(props.Title)), gosx.El("p", gosx.Expr(props.Brief))), gosx.El("div", gosx.Attrs(gosx.Attr("class", "project-bar")), gosx.Expr(props.Stats)))
}

type WorkspaceBadgeProps struct {
	ID    string
	Class string
	Role  string
	Text  string
}

func WorkspaceBadge(props WorkspaceBadgeProps, children ...gosx.Node) gosx.Node {
	return gosx.El("span", gosx.Attrs(gosx.Attr("id", props.ID), gosx.Attr("class", props.Class), gosx.Attr("role", props.Role)), gosx.Expr(props.Text))
}

type StudioSplitterProps struct {
	Signal string
	Label  string
	Min    string
	Max    string
	Value  string
	Reset  string
}

func StudioSplitter(props StudioSplitterProps, children ...gosx.Node) gosx.Node {
	return gosx.El("div", gosx.Attrs(gosx.Attr("class", "studio-splitter"), gosx.Attr("role", "separator"), gosx.Attr("tabindex", "0"), gosx.Attr("aria-orientation", "vertical"), gosx.Attr("aria-label", props.Label), gosx.Attr("aria-valuemin", props.Min), gosx.Attr("aria-valuemax", props.Max), gosx.Attr("aria-valuenow", props.Value), gosx.Attr("data-gosx-drag", props.Signal), gosx.Attr("data-gosx-drag-axis", "x"), gosx.Attr("data-gosx-drag-min", props.Min), gosx.Attr("data-gosx-drag-max", props.Max), gosx.Attr("data-gosx-drag-step", "8"), gosx.Attr("data-gosx-drag-scale", "1"), gosx.Attr("data-gosx-drag-reset", props.Reset)))
}

type ShortcutRowProps struct {
	CommandID    string
	Group        string
	Title        string
	KeyLabel     string
	KeyShortcuts string
}

func ShortcutRow(props ShortcutRowProps, children ...gosx.Node) gosx.Node {
	return gosx.El("div", gosx.Attrs(gosx.Attr("class", "studio-shortcut-row")), gosx.El("span", gosx.Attrs(gosx.Attr("class", "studio-shortcut-group")), gosx.Expr(props.Group)), gosx.El("button", gosx.Attrs(gosx.Attr("type", "button"), gosx.Attr("class", "studio-shortcut-trigger"), gosx.Attr("data-gosx-command", props.CommandID), gosx.Attr("aria-keyshortcuts", props.KeyShortcuts)), gosx.Expr(props.Title)), gosx.El("kbd", gosx.Attrs(gosx.Attr("class", "studio-kbd")), gosx.Expr(props.KeyLabel)))
}

type ShortcutBarProps struct {
	ThemeCommandID    string
	ThemeKeyShortcuts string
	ThemeLabel        string
	HelpCommandID     string
	HelpKeyShortcuts  string
	HelpLabel         string
}

func ShortcutBar(props ShortcutBarProps, children ...gosx.Node) gosx.Node {
	return gosx.El("div", gosx.Attrs(gosx.Attr("class", "studio-shortcut-bar"), gosx.Attr("role", "toolbar"), gosx.Attr("aria-label", "Studio workbench controls")), gosx.El("button", gosx.Attrs(gosx.Attr("type", "button"), gosx.Attr("class", "button secondary studio-tool-button"), gosx.Attr("data-gosx-command", props.ThemeCommandID), gosx.Attr("data-studio-theme-toggle", "true"), gosx.Attr("aria-keyshortcuts", props.ThemeKeyShortcuts), gosx.Attr("aria-pressed", "false")), gosx.Expr(props.ThemeLabel)), gosx.El("button", gosx.Attrs(gosx.Attr("type", "button"), gosx.Attr("class", "button secondary studio-tool-button"), gosx.Attr("data-gosx-command", props.HelpCommandID), gosx.Attr("data-studio-shortcuts-toggle", "true"), gosx.Attr("aria-keyshortcuts", props.HelpKeyShortcuts)), gosx.Expr(props.HelpLabel)))
}
