package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"m31labs.dev/gosx"
)

// A reader never creates or takes an ownership lock. Each page shows a fresh
// saved revision. Concurrent saves can appear between requests.
func openInspection(dir string) (*ProjectStore, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	if err = checkStorageVolume(abs); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	identity, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	return &ProjectStore{root: root, path: abs, identity: identity, inspect: true}, nil
}

func inspectionView(view string) bool {
	switch view {
	case "", "board", "readiness", "episode", "library", "review", "sections", "music", "exports":
		return true
	}
	return false
}

func inspectionRequest(r *http.Request) bool {
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	switch r.URL.Path {
	case "/":
		return inspectionView(r.URL.Query().Get("view"))
	case "/workspace.css", "/download/readiness":
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/client/assets/") || strings.HasPrefix(r.URL.Path, "/media/")
}
func (w workspacePage) inspection() bool { return w.store != nil && w.store.inspect }

func (w *workspacePage) loadInspection() {
	if w.view != "readiness" || w.project == nil {
		return
	}
	jobs, err := w.store.auxDocuments("cloud/jobs")
	if err != nil {
		w.cloudError = err.Error()
		return
	}
	var own []ProjectDocument
	for _, job := range jobs {
		if shotText(job, "project_id") == shotText(w.project, "id") {
			own = append(own, job)
		}
	}
	w.cloudState = ProjectDocument{"jobs": rawValue(own)}
}

func (w workspacePage) inspectShot() gosx.Node {
	parts := []any{attrs("id", "shot-editor"), w.briefNavigation(), cls("p", "eyebrow", txt("Saved shot brief")), el("h2", txt(shotText(w.shot, "title")))}
	for _, k := range shotFields {
		if v := shotText(w.shot, k); k != "title" && v != "" {
			parts = append(parts, el("h3", txt(fieldLabels[k])), cls("p", "plan-text", txt(v)))
		}
	}
	parts = append(parts, link("View takes", w.href("library", shotText(w.shot, "id"))+"#takes", "button secondary"))
	return cls("aside", "paper shot-editor", parts...)
}
