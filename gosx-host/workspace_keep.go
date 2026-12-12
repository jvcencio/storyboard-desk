package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"m31labs.dev/gosx"
)

func (w workspacePage) keepProjectForm() gosx.Node {
	rev := strconv.Itoa(documentRevision(w.project))
	return cls("details", "keep-project", el("summary", txt("Keep this project")),
		el("form", attrs("method", "post", "action", "/keep-project", "target", "_blank", "rel", "noopener", "data-draft-form", ""),
			hidden("project", shotText(w.project, "id")), hidden("revision", rev), hidden("csrf", w.csrf),
			el("p", el("strong", txt(shotText(w.project, "title")+" · saved revision "+rev)), txt(" · Board, all media and exports. Save any draft changes first. Browser auditions and other projects stay out.")),
			el("p", txt("Keep this unencrypted ZIP private. Allow space for a temporary copy and the download. Verification checks the copy and preserves any existing damage.")),
			button("Download project ZIP"), el("p", el("a", attrs("href", "/?view=overview&sizes=1#space-"+shotText(w.project, "id"), "target", "_blank", "rel", "noopener", "class", "ready-link"), txt("Estimate copy sizes in a new tab"))),
			el("p", txt("Open the ZIP with Storyboard Desk Tools option 6 for a new trial. Use option 3 to check for missing or changed files."))))
}

// This endpoint is only available on a temporary lab. It accepts an identity
// and saved revision, never an input folder or an output path from the page.
func (h *workspaceHandler) keepLabProject(rw http.ResponseWriter, r *http.Request) {
	s := h.store
	if !s.lab || s.inspect || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.NotFound(rw, r)
		return
	}
	if !h.labDownloadMu.TryLock() {
		http.Error(rw, "A project download is already running in this lab. Try again when it finishes.", http.StatusConflict)
		return
	}
	defer h.labDownloadMu.Unlock()
	id := r.PostForm.Get("project")
	reader, e := openInspection(s.path)
	if e != nil {
		http.Error(rw, "The temporary workspace is unavailable.", http.StatusConflict)
		return
	}
	defer reader.Close()
	if !os.SameFile(s.identity, reader.identity) {
		http.Error(rw, "The temporary workspace changed.", http.StatusConflict)
		return
	}
	inv, e := inventoryProject(reader, id)
	if e != nil {
		http.Error(rw, "Could not read the saved project and its media. Check this project in Readiness.", http.StatusConflict)
		return
	}
	p, e := reader.Load(id)
	if e != nil || r.PostForm.Get("revision") != strconv.Itoa(documentRevision(p)) {
		http.Error(rw, "The saved board changed. Review any unsaved edits, then refresh before downloading.", http.StatusConflict)
		return
	}
	parent, e := trialParent(reader, os.TempDir())
	if e != nil {
		http.Error(rw, "Choose a ZIP outside the workspace using Tools option 11.", http.StatusInternalServerError)
		return
	}
	scratch, e := os.MkdirTemp(parent, "storyboard-download-")
	if e != nil {
		http.Error(rw, "No temporary space available. Try Tools option 11.", http.StatusInternalServerError)
		return
	}
	// Remove only this operation's ZIP and now-empty private directory.
	defer os.Remove(scratch)
	file := filepath.Join(scratch, "copy.zip")
	c, e := saveCheckpointContext(r.Context(), reader, inv, file)
	if e != nil {
		http.Error(rw, "The lab could not finish the copy. Wait for any saves to finish and check free space. Tools option 11 can also save one project.", http.StatusConflict)
		return
	}
	defer os.Remove(file)
	f, e := os.Open(file)
	if e != nil {
		http.Error(rw, "Temporary copy unavailable.", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	name := fmt.Sprintf("storyboard-%s-r%d", id, documentRevision(p))
	if c.health.issues > 0 {
		name += "-needs-review"
	}
	name += ".zip"
	rw.Header().Set("Content-Type", "application/zip")
	rw.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	http.ServeContent(rw, r, name, time.Time{}, f)
}
