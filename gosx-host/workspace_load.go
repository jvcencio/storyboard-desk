package main

import "fmt"

func (h *workspaceHandler) workspaceProjects(id string) ([]ProjectDocument, projectSnapshot, error) {
	var selected projectSnapshot
	projects, err := h.store.listProjects(func(p projectSnapshot) {
		if id != "" {
			if shotText(p.document, "id") == id {
				selected = p
			}
			return
		}
		if selected.document == nil || projectBefore(p.document, selected.document) {
			selected = p
		}
	})
	return projects, selected, err
}

func (w *workspacePage) selectShot(id string) {
	if id != "" {
		for _, shot := range w.shots {
			if shotText(shot, "id") == id {
				w.shot = shot
				return
			}
		}
	}
	for _, shot := range w.shots {
		if w.scene == "" || shotText(shot, "scene") == w.scene {
			w.shot = shot
			return
		}
	}
}

func (h *workspaceHandler) loadPageFeatures(w *workspacePage) {
	if w.project == nil {
		return
	}
	id := shotText(w.project, "id")
	switch w.view {
	case "planning":
		service, err := h.store.Planning()
		if err == nil {
			// Initializing the service may have recovered a previous session.
			var p ProjectDocument
			p, err = h.store.Load(id)
			if err == nil {
				w.project = p
				w.planning, err = readPlanning(p)
			}
			w.planningVerified = service.providers[w.backend.Name].verified.Load()
			w.planningError = service.saveError(id)
		}
		if err == nil {
			w.planningToken, err = newStorageID()
		}
		if err != nil {
			w.planningError = err.Error()
		}
	case "exports":
		files, err := h.store.Exports(id)
		if err != nil {
			w.message = err.Error()
		} else {
			w.exportFiles = files
		}
	case "generate":
		cloud, err := h.store.Cloud()
		if err != nil {
			w.cloudError = err.Error()
			return
		}
		w.cloudState, err = cloud.Status(id)
		if err != nil {
			w.cloudError = err.Error()
			return
		}
		if w.quoteID != "" && preparedJobID.MatchString(w.quoteID) {
			w.quote, err = h.store.auxJSON("", "cloud/quotes/"+w.quoteID+".json", nil)
			if err != nil {
				w.cloudError = err.Error()
			} else if w.quote != nil && shotText(w.quote, "project_id") != id {
				w.quote = nil
				w.cloudError = "Prepared request belongs to another project"
			}
		}
	case "library":
		d, err := h.store.Drawing()
		if err != nil {
			w.drawError = err.Error()
		} else {
			w.drawJobs = d.Status(id)
		}
	case "handoff":
		text, err := claudeHandoff(w.project, w.scene, shotText(w.shot, "id"), cacheAttachments(h.store.cachedReferences(w.project))...)
		if err != nil {
			w.handoffClaude = fmt.Sprint(err)
		} else {
			w.handoffClaude = text
		}
		w.handoffIntake = planningHandoff(w.project, w.scene, shotText(w.shot, "id"))
	}
}
