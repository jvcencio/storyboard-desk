package main

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"m31labs.dev/gosx"
)

// Keep only the previous values owned by a single library command. One
// entry per project lives in the lab session. Nothing enters a checkpoint.
type takeEdit struct {
	shot, asset, action      string
	fields, media            ProjectDocument
	revision                 int
	name, before, after, key string
}

func previousValues(p ProjectDocument, keys ...string) ProjectDocument {
	out := ProjectDocument{}
	for _, k := range keys {
		out[k] = p[k]
	}
	return out
}

func (e *takeEdit) describe(p, shot, take ProjectDocument) string {
	kind := shotText(take, "kind")
	switch e.action {
	case "/select":
		selected := selectedAsset(shot, kind)
		if selected == nil {
			return "No selection"
		}
		note := fmt.Sprintf("Take %d", int(number(selected, "take")))
		if kind == "keyframe" {
			if imageApproved(p, shot) {
				note += " · Approved"
			} else {
				note += " · Needs review"
			}
		}
		return note
	case "/bin":
		if shotText(take, "binned_at") != "" {
			return "In bin"
		}
		if shotText(shot, "selected_"+kind) == e.asset {
			if kind == "keyframe" && imageApproved(p, shot) {
				return "Selected and approved"
			}
			return "Selected"
		}
		return "Available"
	case "/clip-range":
		if rangeEnd(take) <= 0 {
			return "Unmeasured clip"
		}
		return fmt.Sprintf("%.3f–%.3f s", number(take, "in_seconds"), rangeEnd(take))
	case "/review-clip":
		status := shotText(object(take, "editorial_review"), "status")
		if status == "" {
			return "No review"
		}
		return status
	}
	return ""
}

func (h *workspaceHandler) captureTake(action, id, sid, aid string, rev int) *takeEdit {
	switch action {
	case "/select", "/bin", "/clip-range", "/review-clip":
	default:
		return nil
	}
	saved, err := h.store.snapshot(id)
	if err != nil || documentRevision(saved.document) != rev {
		return nil
	}
	for i, shot := range saved.shots {
		if shotText(shot, "id") != sid {
			continue
		}
		take, err := findAsset(shot, aid)
		if err != nil {
			return nil
		}
		kind := shotText(take, "kind")
		if !containsField([]string{"keyframe", "sketch", "clip"}, kind) {
			return nil
		}
		e := &takeEdit{shot: sid, asset: aid, action: action, revision: rev + 1}
		e.name = fmt.Sprintf("%03d · %s · %s take %d", (i+1)*10, shotText(shot, "title"), kind, int(number(take, "take")))
		switch action {
		case "/select", "/bin":
			e.fields = previousValues(shot, "selected_"+kind)
			if kind == "keyframe" {
				e.fields["approval"] = shot["approval"]
			}
			if action == "/bin" {
				e.media = previousValues(take, "binned_at", "bin_reason")
			}
		case "/clip-range":
			e.media = previousValues(take, "duration_seconds", "duration_source", "in_seconds", "out_seconds")
		case "/review-clip":
			e.media = previousValues(take, "editorial_review")
		}
		e.before = e.describe(saved.document, shot, take)
		e.key = e.signature(shot)
		return e
	}
	return nil
}

func (e *takeEdit) signature(shot ProjectDocument) string {
	return fmt.Sprintf("%x", sha256.Sum256(rawValue([]any{e.shot, e.asset, e.action, e.revision, shot})))
}

func (h *workspaceHandler) rememberTake(e *takeEdit, saved ProjectDocument) {
	if documentRevision(saved) != e.revision {
		return
	}
	shot, err := findShot(saved, e.shot)
	if err != nil {
		return
	}
	asset, err := findAsset(shot, e.asset)
	if err != nil {
		return
	}
	current := e.signature(shot)
	if current == e.key {
		return
	}
	e.after = e.describe(saved, shot, asset)
	e.key = current
	id := shotText(saved, "id")
	h.takeUndoMu.Lock()
	defer h.takeUndoMu.Unlock()
	if h.takeEdits == nil {
		h.takeEdits = map[string]*takeEdit{}
	}
	if old := h.takeEdits[id]; old == nil || old.revision < e.revision {
		h.takeEdits[id] = e
	}
}

func (h *workspaceHandler) lastTake(id string, rev int) *takeEdit {
	h.takeUndoMu.Lock()
	defer h.takeUndoMu.Unlock()
	if e := h.takeEdits[id]; e != nil && e.revision == rev {
		return e
	}
	return nil
}

func restoreValues(p, fields ProjectDocument) {
	for k, v := range fields {
		if v == nil {
			delete(p, k)
		} else {
			p[k] = v
		}
	}
}

func (h *workspaceHandler) undoTake(id string, rev int, key string) (ProjectDocument, error) {
	e := h.lastTake(id, rev)
	if !h.store.lab || e == nil || key != e.key {
		return nil, ErrRevision
	}
	return h.store.mutate(id, rev, func(p ProjectDocument) error {
		err := editShotDocument(p, e.shot, func(shot ProjectDocument) error {
			if e.signature(shot) != key {
				return ErrRevision
			}
			restoreValues(shot, e.fields)
			if len(e.media) == 0 {
				return nil
			}
			assets := list(shot, "assets")
			for _, take := range assets {
				if shotText(take, "id") != e.asset {
					continue
				}
				restoreValues(take, e.media)
				if e.action == "/bin" {
					action := "restore"
					if shotText(take, "binned_at") != "" {
						action = "bin"
					}
					history := list(take, "bin_history")
					event := ProjectDocument{"action": rawValue(action), "at": rawValue(stamp()), "reason": rawValue("Undid the previous library change")}
					take["bin_history"] = rawValue(append(history, event))
				}
				shot["assets"] = rawValue(assets)
				return nil
			}
			return ErrNotFound
		})
		if err != nil {
			return err
		}
		return validateCoverageReservations(p)
	})
}

func (w workspacePage) undoTakeForm() gosx.Node {
	e := w.lastTake
	// The inspector may report a changed file even if the revision itself
	// was retained. Offer undo only while the exact saved shot still matches.
	var current ProjectDocument
	for _, shot := range w.shots {
		if shotText(shot, "id") == e.shot {
			current = shot
			break
		}
	}
	if current == nil || e.signature(current) != e.key {
		return gosx.Fragment()
	}
	label := map[string]string{"/select": "selection", "/bin": "bin change", "/clip-range": "trim", "/review-clip": "review"}[e.action]
	summary := e.before + " → " + e.after
	if e.before == e.after {
		summary = "Updated " + label + " · " + strings.TrimSpace(e.after)
	}
	f := append(w.controls("/undo-take"), hidden("edit", e.key), button("Undo "+label))
	return cls("div", "take-undo", el("div", el("strong", txt(e.name)), el("span", txt(summary)), cls("span", "fine", txt("Available until the next save on this board."))), el("form", f...))
}
