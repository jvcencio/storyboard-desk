package main

import (
	"fmt"
	"net/http"
	"strconv"

	"m31labs.dev/gosx"
)

// Use the identities of the loaded objects, never the fallback controls from
// a rejected form. A missing shot may have been replaced by a different one.
func (w workspacePage) canReviewShot() bool {
	if !w.labMode() || w.inspection() || w.shared || w.shot == nil || w.submission.Name != "/save" || w.submission.Status != http.StatusConflict {
		return false
	}
	v := w.submission.Result.Values
	scope := w.formScope()
	rev, err := strconv.Atoi(v["revision"])
	return err == nil && rev > 0 && rev < documentRevision(w.project) &&
		scope.ProjectID != "" && scope.ShotID != "" && v["project"] == scope.ProjectID && v["shot"] == scope.ShotID
}

func (w workspacePage) shotRecovery(saved map[string]string) gosx.Node {
	if !w.canReviewShot() {
		return gosx.Fragment()
	}
	v := w.submission.Result.Values
	current := w.formScope().Revision
	children := []any{attrs("id", "review-brief", "data-revision", current),
		cls("p", "eyebrow", txt("UNSAVED BRIEF")),
		el("h2", txt("Review your draft")),
		el("p", txt(fmt.Sprintf("You edited revision %s. The board is now at revision %s.", v["revision"], current))),
	}
	var rows []any
	for _, key := range append([]string{"duration"}, shotFields...) {
		draft, present := v[key]
		latest := saved[key]
		if !present || sameFormText(draft, latest) {
			continue
		}
		label := fieldLabels[key]
		if key == "duration" {
			if n, err := strconv.ParseFloat(draft, 64); err == nil && fmt.Sprint(n) == latest {
				continue
			}
			label = "Target duration (seconds)"
		}
		choice := func(kind, title, value string) gosx.Node {
			if value == "" {
				value = "(empty)"
			}
			return el("label", el("input", attrs("name", "choice-"+key, "type", "radio", "value", kind, "autocomplete", "off")), el("span", el("strong", txt(title)), txt(value)))
		}
		rows = append(rows, el("fieldset", attrs("data-field", key, "data-saved", latest),
			el("legend", txt(label)), choice("saved", "Use saved", latest), choice("draft", "Keep draft", draft)))
	}
	message := "Choose a value for every difference. Preparing a draft only updates this form. You can still edit before saving."
	if len(rows) == 0 {
		message = "The submitted fields already match the saved brief. Prepare a draft to keep editing."
	}
	children = append(children, el("p", attrs("role", "status"), txt(message)))
	children = append(children, rows...)
	return cls("section", "brief-review", append(children, el("button", attrs("type", "button", "disabled", "disabled"), txt("Prepare reviewed draft")))...)
}
