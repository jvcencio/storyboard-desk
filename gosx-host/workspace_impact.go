package main

import (
	"errors"
	"fmt"
	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type changeImpact struct {
	Starters, Performances, Footage, Directions []string
	Delta                                       float64
	Revision                                    int
}

func previewButton(endpoint string) gosx.Node {
	return el("button", attrs("type", "submit", "formaction", "/preview"+endpoint, "class", "button secondary preview-impact"), txt("Preview impact"))
}

func (h *workspaceHandler) previewChanges(rw http.ResponseWriter, r *http.Request) {
	endpoint := strings.TrimPrefix(r.URL.Path, "/preview")
	view, ok := map[string]string{"/save": "board", "/project": "direction", "/plan": "handoff", "/scene-audio-cuts": "scene-audio"}[endpoint]
	if !ok {
		http.NotFound(rw, r)
		return
	}
	values := formValues(r.PostForm)
	values["view"] = view
	if endpoint == "/project" {
		values["music_video"] = strconv.FormatBool(values["music_video"] == "true")
	}
	id := values["project"]
	r.URL.RawQuery = url.Values{"project": {id}, "shot": {values["shot"]}, "view": {view}, "scene": {values["scene_filter"]}}.Encode()
	before, err := h.store.Load(id)
	if err != nil {
		http.Error(rw, "Project unavailable", 404)
		return
	}
	impact, err := previewEdit(before, endpoint, values)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrRevision) {
			status = http.StatusConflict
		}
		h.render(rw, r, status, formFailure(endpoint, values, err))
		return
	}
	h.render(rw, r, http.StatusOK, action.View{Name: endpoint, Status: http.StatusOK, Result: action.Result{Values: submittedValues(values), Data: rawValue(impact)}})
}

// Apply the exact edit to an isolated in-memory copy. Nothing from the preview
// is a write authorization. Saving rechecks the original revision and fields.
func previewEdit(before ProjectDocument, endpoint string, v map[string]string) (changeImpact, error) {
	var impact changeImpact
	rev, err := strconv.Atoi(v["revision"])
	if err != nil || documentRevision(before) != rev {
		return impact, ErrRevision
	}
	id := shotText(before, "id")
	var edit func(ProjectDocument) error
	switch endpoint {
	case "/save":
		command, fields := decodeShotEdit(v)
		if len(fields) != 0 {
			return impact, fmt.Errorf("check the shot brief fields before previewing")
		}
		edit = editShot(command.ShotID, command.patch())
	case "/project":
		command, fields := decodeProjectEdit(v)
		if len(fields) != 0 {
			return impact, fmt.Errorf("check the project fields before previewing")
		}
		edit = editProject(command.patch())
	case "/plan":
		plan, e := decodeDocument(v["plan"])
		if e != nil {
			return impact, e
		}
		edit = editPlan(id, plan)
	case "/scene-audio-cuts":
		edit = editSceneCuts(v["shot"], v)
	default:
		return impact, fmt.Errorf("unsupported preview")
	}
	after := cloneDocument(before)
	if err = edit(after); err != nil {
		return impact, err
	}
	if err = validateDocument(after, id); err != nil {
		return impact, err
	}
	return compareImpact(before, after), nil
}

func compareImpact(before, after ProjectDocument) changeImpact {
	impact := changeImpact{Revision: documentRevision(before)}
	next := map[string]ProjectDocument{}
	bs, as := list(before, "shots"), list(after, "shots")
	oldDirection, newDirection := newDirectionBatch(before, bs), newDirectionBatch(after, as)
	for _, s := range as {
		next[shotText(s, "id")] = s
		impact.Delta += number(s, "duration")
	}
	scenes := map[string]bool{}
	for i, s := range bs {
		name := fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title"))
		n := next[shotText(s, "id")]
		impact.Delta -= number(s, "duration")
		if imageApproved(before, s) && !imageApproved(after, n) {
			impact.Starters = append(impact.Starters, name)
		}
		if review := object(s, "direction_review"); review != nil && shotText(review, "current_basis") == oldDirection.basis(s) {
			updated := object(n, "direction_review")
			if updated == nil || shotText(updated, "current_basis") != newDirection.basis(n) {
				impact.Directions = append(impact.Directions, name)
			}
		}
		if number(n, "duration") > number(s, "duration") {
			if a := selectedAsset(s, "clip"); a != nil && rangeEnd(a) > 0 {
				missing := number(n, "duration") - (rangeEnd(a) - number(a, "in_seconds"))
				if missing > .0001 {
					impact.Footage = append(impact.Footage, fmt.Sprintf("%s · %.2f s short", name, missing))
				}
			}
		}
		scene := shotText(s, "scene")
		if !audioFirst(before) || scenes[scene] {
			continue
		}
		scenes[scene] = true
		id := shotText(s, "id")
		if oldDirection.playback[id].take != nil && (shotText(n, "scene") != scene || newDirection.playback[id].take == nil) {
			if scene == "" {
				scene = "Unnamed scene"
			}
			impact.Performances = append(impact.Performances, scene)
		}
	}
	impact.Delta = roundSeconds(impact.Delta)
	return impact
}

func (c changeImpact) panel() gosx.Node {
	items := []any{attrs("class", "paper impact", "role", "status"), cls("p", "eyebrow", txt(fmt.Sprintf("Preview only · revision %d · unsaved", c.Revision))), el("h2", txt("Impact of this draft"))}
	for _, g := range []struct {
		name   string
		labels []string
	}{{"Starters needing approval again", c.Starters}, {"Direction reviews becoming outdated", c.Directions}, {"Scenes needing an audio lock again", c.Performances}, {"Extended shots with a clip shortage", c.Footage}} {
		if len(g.labels) == 0 {
			continue
		}
		items = append(items, el("h3", txt(fmt.Sprintf("%s (%d)", g.name, len(g.labels)))), el("p", txt(strings.Join(g.labels, "  /  "))))
	}
	if len(items) == 3 {
		items = append(items, el("p", txt("No starter approvals, direction reviews or scene locks would become outdated. No known clip shortages would increase.")))
	}
	if c.Delta != 0 {
		items = append(items, el("p", txt(fmt.Sprintf("Total runtime change · %+.2f s", c.Delta))))
	}
	return el("section", append(items, cls("p", "fine", txt("Your draft is below. Preview again after making further edits, or use the existing save button to apply it.")))...)
}

func (w workspacePage) referenceImpact() gosx.Node {
	approved := []string{}
	for i, s := range w.shots {
		if imageApproved(w.project, s) {
			approved = append(approved, fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title")))
		}
	}
	if len(approved) == 0 {
		return el("span")
	}
	return cls("details", "impact", el("summary", txt("Adding a new image will require fresh starter approval on "+countLabel(len(approved), "shot"))), el("p", txt(strings.Join(approved, "  /  "))))
}
