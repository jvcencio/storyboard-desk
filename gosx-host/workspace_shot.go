package main

import (
	"fmt"

	"m31labs.dev/gosx"
)

type ShotEditorProps struct {
	Save, Insert FormView
	Values       map[string]string
	Base         string
	Navigation   gosx.Node
	Recovery     gosx.Node
}

func (w workspacePage) shotForm() gosx.Node {
	if w.inspection() {
		return w.inspectShot()
	}
	if w.shot == nil {
		return el("div")
	}
	values := make(map[string]string, len(shotFields)+1)
	for _, name := range shotFields {
		values[name] = shotText(w.shot, name)
	}
	values["duration"] = fmt.Sprint(number(w.shot, "duration"))
	save := w.form("/save")
	base := ""
	if w.shared {
		if save.Rejected != nil {
			base = save.Rejected.Values["shot_base"]
		} else {
			base = shotBriefVersion(w.shot)
		}
	}
	review := gosx.Fragment(w.shotRecovery(values), w.trialBrief(values))
	return ShotEditor(ShotEditorProps{Save: save, Insert: w.form("/insert"), Values: values, Base: base, Navigation: w.briefNavigation(), Recovery: review})
}

// ShotEditor renders a shot brief using explicit values and action state. It
// cannot load projects or mutate the store.
func ShotEditor(props ShotEditorProps) gosx.Node {
	form := props.Save
	children := form.controls()
	if props.Base != "" {
		children = append(children, hidden("shot_base", props.Base))
	}
	children = append(children, cls("p", "eyebrow", txt("THE SHOT BRIEF")), el("h2", txt(props.Values["title"])), button("Save shot brief"))
	for _, name := range shotFields {
		kind := "textarea"
		if name == "title" || name == "scene" {
			kind = "text"
		}
		var field gosx.Node
		switch name {
		case "story_status":
			field = form.selectField(fieldLabels[name], name, props.Values[name], []string{"", "proposed", "reported_existing", "existing_candidate"})
		case "blocking":
			field = form.selectField(fieldLabels[name], name, props.Values[name], []string{"", "selfie", "mirror", "terminal", "walkway", "sign", "reaction", "passenger", "pass", "help", "turbulence", "gate", "portal"})
		default:
			field = form.field(fieldLabels[name], name, props.Values[name], kind)
		}
		children = append(children, field)
		if name == "title" {
			children = append(children, form.field("Target duration (seconds)", "duration", props.Values["duration"], "number"))
		}
	}
	children = append(children, button("Save shot brief"))
	if props.Base == "" {
		children = append(children, previewButton("/save"))
	}
	insert := props.Insert.controls()
	insert = append(insert, el("button", attrs("name", "position", "value", "before"), txt("＋ Insert before")), el("button", attrs("name", "position", "value", "after"), txt("＋ Insert after")))
	return cls("aside", "paper shot-editor", attrs("id", "shot-editor"), props.Navigation, props.Recovery, el("form", children...), el("form", insert...))
}
