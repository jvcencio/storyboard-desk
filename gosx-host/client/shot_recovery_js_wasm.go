//go:build js && wasm

package main

import "syscall/js"

// The server has rejected the old revision. Keep both versions visible and
// the original fields intact until every difference has an explicit choice.
func (forms *formState) mountShotRecovery() {
	panel := query(forms.doc, "#review-brief[data-revision]")
	form := query(forms.doc, "#shot-editor form[data-rejected-draft][action='/save'],form[data-rejected-draft][action='/project']")
	if !panel.Truthy() || !form.Truthy() {
		return
	}
	button := query(panel, "button")
	var fields []js.Value
	each(form, "input:not([type=hidden]):enabled,textarea:enabled,select:enabled,button:enabled", func(field js.Value) {
		fields = append(fields, field)
		field.Set("disabled", true)
	})
	complete := func() bool { return !query(panel, "fieldset:not(:has(:checked))").Truthy() }
	refresh := func(js.Value) { button.Set("disabled", !complete()) }
	forms.on(panel, "change", refresh)
	refresh(js.Undefined())
	forms.on(button, "click", func(js.Value) {
		if !complete() {
			return
		}
		each(panel, "fieldset", func(row js.Value) {
			if query(row, "input[value=saved]:checked").Truthy() {
				field := form.Get("elements").Call("namedItem", attr(row, "data-field"))
				saved := attr(row, "data-saved")
				if field.Get("type").String() == "checkbox" {
					field.Set("checked", saved == "true")
					row.Set("hidden", true)
					return
				}
				if field.Get("tagName").String() == "SELECT" {
					// Preserve a custom value from an older board.
					field.Set("value", saved)
					if field.Get("selectedIndex").Int() < 0 {
						field.Call("add", js.Global().Get("Option").New(saved, saved))
					}
				}
				field.Set("value", saved)
			}
			row.Set("hidden", true)
		})
		current := attr(panel, "data-revision")
		query(form, "input[name=revision]").Set("value", current)
		for _, field := range fields {
			field.Set("disabled", false)
		}
		panel.Call("removeAttribute", "data-revision")
		button.Set("hidden", true)
		setText(query(panel, "h2"), "Draft ready for review")
		setText(query(panel, "[role=status]"), "Editing against revision "+current+". Preview impact or save the brief when ready.")
		query(forms.doc, "#revision-alert").Set("hidden", true)
		query(form, "input[name=title]").Call("focus")
	})
}
