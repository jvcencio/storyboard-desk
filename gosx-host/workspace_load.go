package main

import "fmt"

func (h *workspaceHandler) workspaceProjects(id string, usage map[string][]scoutUse) ([]ProjectDocument, projectSnapshot, error) {
	var selected projectSnapshot
	projects, err := h.store.listProjects(func(p projectSnapshot) {
		if usage != nil {
			indexScoutUses(usage, p)
		}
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
	case "review", "compare":
		if w.view == "compare" {
			cs, e := h.store.Cloud()
			if e == nil {
				w.cloudState, e = cs.Status(id)
			}
			if e != nil {
				w.cloudError = e.Error()
			}
		}
		comparison, err := h.store.loadCutComparison(id)
		if err != nil {
			w.message = err.Error()
		} else {
			w.comparison = comparison
		}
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
	case "generate", "scene-audio":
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
			} else if w.quote != nil && (shotText(w.quote, "project_id") != id || voiceModel(shotText(w.quote, "model")) != (w.view == "scene-audio")) {
				w.quote = nil
				w.cloudError = "Prepared request belongs to another project"
			}
		}
		if w.view == "scene-audio" && w.quote != nil && w.shot != nil && shotText(w.quote, "scene") == shotText(w.shot, "scene") {
			w.voiceQuotes = []ProjectDocument{w.quote}
			if peer := shotText(w.quote, "paired_quote"); preparedJobID.MatchString(peer) {
				other, err := h.store.auxJSON("", "cloud/quotes/"+peer+".json", nil)
				if err != nil || other == nil || shotText(other, "project_id") != id || shotText(other, "paired_quote") != w.quoteID || shotText(other, "scene") != shotText(w.shot, "scene") {
					w.cloudError = "The paired estimate could not be loaded. Price the reads again."
				} else if shotText(w.quote, "model") == falVoiceChange {
					w.voiceQuotes = append(w.voiceQuotes, other)
				} else {
					w.voiceQuotes = []ProjectDocument{other, w.quote}
				}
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
