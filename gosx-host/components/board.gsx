package main

type ShotCardProps struct {
	Title       string
	Purpose     string
	Composition string
	Action      string
	Camera      string
}

component ShotCard(props: ShotCardProps) {
	return <article class="shot-card">
		<h2>{props.Title}</h2>
		<p><strong>Purpose:</strong> {props.Purpose}</p>
		<p><strong>Composition:</strong> {props.Composition}</p>
		<p><strong>Action:</strong> {props.Action}</p>
		<p><strong>Camera:</strong> {props.Camera}</p>
	</article>
}

type ProjectHeaderProps struct {
	Eyebrow string
	Title   string
	Brief   string
	Stats   string
}

component ProjectHeader(props: ProjectHeaderProps) {
	return <div class="studio-project-header">
		<section class="project-heading">
			<p class="eyebrow">{props.Eyebrow}</p>
			<h1>{props.Title}</h1>
			<p>{props.Brief}</p>
		</section>
		<div class="project-bar">{props.Stats}</div>
	</div>
}

type WorkspaceBadgeProps struct {
	ID    string
	Class string
	Role  string
	Text  string
}

component WorkspaceBadge(props: WorkspaceBadgeProps) {
	return <span id={props.ID} class={props.Class} role={props.Role}>{props.Text}</span>
}

type StudioSplitterProps struct {
	Signal string
	Label  string
	Min    string
	Max    string
	Value  string
	Reset  string
}

component StudioSplitter(props: StudioSplitterProps) {
	return <div
		class="studio-splitter"
		role="separator"
		tabindex="0"
		aria-orientation="vertical"
		aria-label={props.Label}
		aria-valuemin={props.Min}
		aria-valuemax={props.Max}
		aria-valuenow={props.Value}
		data-gosx-drag={props.Signal}
		data-gosx-drag-axis="x"
		data-gosx-drag-min={props.Min}
		data-gosx-drag-max={props.Max}
		data-gosx-drag-step="8"
		data-gosx-drag-scale="1"
		data-gosx-drag-reset={props.Reset}
	></div>
}

type ShortcutRowProps struct {
	CommandID    string
	Group        string
	Title        string
	KeyLabel     string
	KeyShortcuts string
}

component ShortcutRow(props: ShortcutRowProps) {
	return <div class="studio-shortcut-row">
		<span class="studio-shortcut-group">{props.Group}</span>
		<button
			type="button"
			class="studio-shortcut-trigger"
			data-gosx-command={props.CommandID}
			aria-keyshortcuts={props.KeyShortcuts}
		>{props.Title}</button>
		<kbd class="studio-kbd">{props.KeyLabel}</kbd>
	</div>
}

type ShortcutBarProps struct {
	ThemeCommandID    string
	ThemeKeyShortcuts string
	ThemeLabel        string
	HelpCommandID     string
	HelpKeyShortcuts  string
	HelpLabel         string
}

component ShortcutBar(props: ShortcutBarProps) {
	return <div class="studio-shortcut-bar" role="toolbar" aria-label="Studio workbench controls">
		<button
			type="button"
			class="button secondary studio-tool-button"
			data-gosx-command={props.ThemeCommandID}
			data-studio-theme-toggle="true"
			aria-keyshortcuts={props.ThemeKeyShortcuts}
			aria-pressed="false"
		>{props.ThemeLabel}</button>
		<button
			type="button"
			class="button secondary studio-tool-button"
			data-gosx-command={props.HelpCommandID}
			data-studio-shortcuts-toggle="true"
			aria-keyshortcuts={props.HelpKeyShortcuts}
		>{props.HelpLabel}</button>
	</div>
}
