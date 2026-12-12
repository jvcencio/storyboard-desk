package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type importMatch struct{ Label, Status, Href string }
type importMatches struct {
	Message string
	Items   []importMatch
}

// The browser submits only a fingerprint and form identity. Look in the
// selected project, verify up to three matching sources and recheck revision.
func (h *workspaceHandler) checkImport(rw http.ResponseWriter, r *http.Request) {
	if !h.store.lab || h.store.inspect {
		http.NotFound(rw, r)
		return
	}
	v := r.PostForm
	rev, e := strconv.Atoi(v.Get("revision"))
	hash := strings.ToLower(v.Get("sha256"))
	if _, bad := hex.DecodeString(hash); e != nil || len(hash) != 64 || bad != nil {
		http.Error(rw, "Invalid fingerprint or revision", 400)
		return
	}
	id := v.Get("project")
	snapshot, e := h.store.snapshot(id)
	if e != nil || documentRevision(snapshot.document) != rev {
		http.Error(rw, "The saved board changed. Refresh before importing.", 409)
		return
	}
	w := workspacePage{project: snapshot.document, shots: snapshot.shots, store: h.store}
	result := importMatches{}
	paths := map[string]bool{}
	buf := make([]byte, 256<<10)
	for rec := range sourceRecords(w.project, w.shots) {
		if r.Context().Err() != nil {
			return
		}
		key := sourceKey(rec.asset)
		if key.checksum != hash || !key.valid() || paths[key.path] {
			continue
		}
		paths[key.path] = true
		if len(result.Items) >= 3 {
			continue
		}
		item := importMatch{Label: rec.label}
		if rec.shot != "" {
			item.Href = w.takeLink(rec.shot, shotText(rec.asset, "id"))
		}
		if reason := h.store.checkSource(r.Context(), id, rec.asset, buf); reason != "" {
			item.Status = "Saved fingerprint only · " + reason
		} else if key.path == shotText(object(w.project, "soundtrack"), "path") {
			item.Status = "Verified · already the current WAV"
		} else {
			item.Status = "Verified identical file"
		}
		result.Items = append(result.Items, item)
	}
	if r.Context().Err() != nil {
		return
	}
	current, e := h.store.snapshot(id)
	if e != nil || documentRevision(current.document) != rev {
		http.Error(rw, "The saved board changed. Refresh before importing.", 409)
		return
	}
	switch n := len(paths); n {
	case 0:
		result.Message = "No matching fingerprint in this project. Older files without checksums are excluded."
	default:
		result.Message = fmt.Sprintf("This fingerprint is on %s in this project.", countLabel(n, "saved file"))
		if n > len(result.Items) {
			result.Message += " Showing the first three."
		}
	}
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(rw).Encode(result)
}
