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
	return w.shot != nil && w.canReviewDraft("/save") && shotText(w.shot, "id") != "" && w.submission.Result.Values["shot"] == shotText(w.shot, "id")
}

func (w workspacePage) canReviewProject() bool {
	return w.view == "direction" && w.canReviewDraft("/project")
}

func (w workspacePage) canReviewDraft(action string) bool {
	if !w.labMode() || w.inspection() || w.shared || w.submission.Name != action || w.submission.Status != http.StatusConflict {
		return false
	}
	v := w.submission.Result.Values
	scope := w.formScope()
	rev, err := strconv.Atoi(v["revision"])
	return err == nil && rev > 0 && rev < documentRevision(w.project) &&
		scope.ProjectID != "" && v["project"] == scope.ProjectID
}

func (w workspacePage) shotRecovery(saved map[string]string) gosx.Node {
	if !w.canReviewShot() {
		return gosx.Fragment()
	}
	return w.briefRecovery(saved, append([]string{"duration"}, shotFields...), fieldLabels)
}

func (w workspacePage) briefRecovery(saved map[string]string, keys []string, labels map[string]string) gosx.Node {
	v := w.submission.Result.Values
	current := w.formScope().Revision
	children := []any{attrs("id", "review-brief", "data-revision", current),
		cls("p", "eyebrow", txt("UNSAVED BRIEF")),
		el("h2", txt("Review your draft")),
		el("p", txt(fmt.Sprintf("You edited revision %s. The board is now at revision %s.", v["revision"], current))),
	}
	var rows []any
	for _, key := range keys {
		draft, present := v[key]
		latest := saved[key]
		if !present || sameFormText(draft, latest) {
			continue
		}
		label := labels[key]
		if key == "duration" || key == "runtime_limit_seconds" {
			if n, err := strconv.ParseFloat(draft, 64); err == nil && fmt.Sprint(n) == latest {
				continue
			}
			if key == "duration" {
				label = "Target duration (seconds)"
			}
		}
		if key == "music_video" {
			if draft == "true" {
				draft = "On"
			} else {
				draft = "Off"
			}
			if latest == "true" {
				latest = "On"
			} else {
				latest = "Off"
			}
		}
		choice := func(kind, title, value string) gosx.Node {
			if value == "" {
				value = "(empty)"
			}
			return el("label", el("input", attrs("name", "choice-"+key, "type", "radio", "value", kind, "autocomplete", "off")), el("span", el("strong", txt(title)), txt(value)))
		}
		rows = append(rows, el("fieldset", attrs("data-field", key, "data-saved", saved[key]),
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
