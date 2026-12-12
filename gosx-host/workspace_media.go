package main

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"m31labs.dev/gosx"
)

func mediaURL(id, rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/media/" + url.PathEscape(id) + "/" + strings.Join(parts, "/")
}
func (s *ProjectStore) OpenMedia(id, rel string) (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkReader(); err != nil {
		return nil, err
	}
	if !(strings.HasPrefix(rel, "media/") || strings.HasPrefix(rel, "exports/")) {
		return nil, fmt.Errorf("invalid media path")
	}
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if err = safeProjectPath(dir, rel, false); err != nil {
		return nil, err
	}
	return dir.Open(rel)
}
func (h *workspaceHandler) media(rw http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/media/"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(rw, r)
		return
	}
	f, err := h.store.OpenMedia(parts[0], parts[1])
	if err != nil {
		http.Error(rw, "Media unavailable", 404)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(rw, r)
		return
	}
	h.serveMediaFile(rw, r, parts[1], r.URL.Path, f, info)
}

func (h *workspaceHandler) serveMediaFile(rw http.ResponseWriter, r *http.Request, rel, cacheKey string, f *os.File, info os.FileInfo) {
	if r.URL.Query().Get("preview") == "grid" && shareablePreview(rel) {
		p := h.previews.get(r.Context(), cacheKey, f, info)
		if r.Context().Err() != nil {
			return
		}
		if len(p.data) > 0 {
			rw.Header().Set("Content-Type", p.mime)
			http.ServeContent(rw, r, info.Name(), info.ModTime(), bytes.NewReader(p.data))
			return
		}
	}
	rw.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(rel)))
	if strings.HasPrefix(rel, "exports/") {
		rw.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(rel)+`"`)
	}
	http.ServeContent(rw, r, info.Name(), info.ModTime(), f)
}
func (h *workspaceHandler) upload(rw http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(rw, r.Body, maxUpload+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		http.Error(rw, "Upload is missing or too large", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(h.csrf)) != 1 {
		http.Error(rw, "Invalid token", 403)
		return
	}
	values := r.PostForm
	rev, err := strconv.Atoi(values.Get("revision"))
	if err != nil {
		http.Error(rw, "Invalid revision", 400)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(rw, "Choose a media file", 400)
		return
	}
	defer file.Close()
	if r.URL.Path == "/recording-copy" {
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if h.saveFile == nil || !containsField([]string{".webm", ".m4a", ".wav"}, ext) || header.Size <= 0 || header.Size > maxUpload {
			http.Error(rw, "Choose a microphone recording", 400)
			return
		}
		if err := h.saveDownload(rw, r, filepath.Base(header.Filename), file); err != nil {
			http.Error(rw, err.Error(), 400)
		}
		return
	}
	if values.Get("kind") == "scouting" {
		err = h.store.saveScout(values, header.Filename, header.Size, file)
	} else if values.Get("kind") == "release_file" {
		_, err = h.store.importReleaseFile(values.Get("project"), rev, values.Get("role"), header.Filename, header.Size, file)
	} else if values.Get("kind") == "scene_audio" {
		_, err = h.store.importPerformance(values.Get("project"), values.Get("shot"), header.Filename, header.Size, file, rev, performanceImport{source: values.Get("source"), parent: values.Get("parent"), note: values.Get("notes"), captureID: values.Get("capture_id"), captureScene: values.Get("capture_scene")})
	} else {
		_, err = h.store.ImportMedia(values.Get("project"), values.Get("shot"), values.Get("kind"), header.Filename, header.Size, file, rev, values.Get("title"), values.Get("notes"))
	}
	if err != nil {
		status := 400
		if err == ErrRevision {
			status = 409
		}
		if r.Header.Get("Accept") == "application/json" {
			http.Error(rw, err.Error(), status)
			return
		}
		q := r.URL.Query()
		q.Set("project", values.Get("project"))
		q.Set("shot", values.Get("shot"))
		q.Set("view", values.Get("view"))
		r.URL.RawQuery = q.Encode()
		h.render(rw, r, status, formFailure("/upload", formValues(values), err))
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		rw.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(rw, r, pageURL(values.Get("project"), values.Get("view"), values.Get("shot"), values.Get("scene_filter")), 303)
}
func (w workspacePage) uploadForm(kind string) gosx.Node {
	options := []string{"sketch", "keyframe", "clip"}
	children := w.controls("/upload")
	children = append(children, attrs("enctype", "multipart/form-data"))
	if kind == "" {
		target := "clip"
		if w.view == "library" && containsField(options, w.library.kind) {
			target = w.library.kind
		}
		children = append(children, w.selectField("/upload", "Import as", "kind", target, options))
	} else {
		children = append(children, hidden("kind", kind))
	}
	accept := ".png,.jpg,.jpeg,.webp,.mp4,.mov,.webm"
	if kind == "reference" {
		accept = ".png,.jpg,.jpeg,.webp"
		children = append(children, w.field("/upload", "Reference title", "title", "", "text"), w.field("/upload", "Reference notes", "notes", "", "textarea"))
	}
	action := "Copy into project"
	if kind == "soundtrack" {
		accept = ".wav"
		if object(w.project, "soundtrack") != nil {
			action = "Make this WAV the current song"
		}
	}
	children = append(children, el("label", txt("Choose a file · up to 256 MiB"), el("input", attrs("type", "file", "name", "file", "accept", accept, "required", "required"))))
	if w.labMode() {
		children = append(children, cls("div", "import-check", attrs("data-match-import", "", "hidden", ""),
			cls("div", "import-warning", attrs("data-import-warning", "", "role", "alert", "hidden", ""),
				el("strong"), cls("div", "move-confirm", el("button", attrs("type", "button", "class", "button secondary", "data-use-kind", "clip"), txt("Use as clip")), el("button", attrs("type", "button", "class", "button secondary", "data-use-kind", "keyframe"), txt("Use as keyframe")), el("button", attrs("type", "button", "class", "button secondary", "data-use-kind", "sketch"), txt("Use as sketch")))),
			el("button", attrs("type", "button", "class", "button secondary", "data-check-file", ""), txt("Check for an existing copy")),
			cls("p", "fine", txt("Checks this project using a fingerprint. The chosen file stays in your browser until you import it.")),
			el("div", attrs("role", "status"))))
	}
	children = append(children, button(action))
	return el("form", children...)
}
func (w workspacePage) assetPreview(a ProjectDocument) gosx.Node {
	src := mediaURL(shotText(w.project, "id"), shotText(a, "path"))
	if shotText(a, "kind") == "clip" {
		preload := "metadata"
		if (w.view == "library" || w.view == "sections") && number(a, "duration_seconds") > 0 {
			preload = "none"
		}
		video := attrs("src", src, "controls", "controls", "preload", preload, "muted", "muted", "playsinline", "playsinline")
		if poster := shotText(a, "poster_path"); poster != "" {
			video = append(video, gosx.Attr("poster", mediaURL(shotText(w.project, "id"), poster)))
		}
		return el("video", video)
	}
	return el("img", attrs("src", src, "alt", shotText(a, "original_name"), "loading", "lazy"))
}

type boardTake struct {
	ID         string `json:"id"`
	BinnedAt   string `json:"binned_at"`
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	PosterPath string `json:"poster_path"`
}

func previewPath(kind, source, poster string) string {
	if kind == "clip" {
		return poster
	}
	return source
}

func boardPreview(s ProjectDocument) (string, bool) {
	raw := s["assets"]
	if len(raw) == 0 {
		return "", false
	}
	kinds := []string{"keyframe", "sketch", "clip"}
	var takes []*boardTake
	if err := jsonv2.Unmarshal(raw, &takes); err != nil {
		// Keep the document reader's behavior for legacy values the typed
		// projection cannot decode, such as duplicate or non-string fields.
		a := selectedAsset(s, kinds...)
		if a == nil {
			return "", false
		}
		return previewPath(shotText(a, "kind"), shotText(a, "path"), shotText(a, "poster_path")), true
	}
	for _, kind := range kinds {
		id := shotText(s, "selected_"+kind)
		for _, take := range takes {
			if take == nil {
				if id == "" {
					return "", false
				}
				continue
			}
			if take.ID == id && take.BinnedAt == "" {
				return previewPath(take.Kind, take.Path, take.PosterPath), true
			}
		}
	}
	return "", false
}

func (w workspacePage) cardArt(s ProjectDocument, projectID, href, title string) gosx.Node {
	path, hasPreview := boardPreview(s)
	if w.shared {
		hasPreview = hasPreview && shareablePreview(path)
	}
	if !hasPreview {
		if poster, state := blockingPoster(w.project, s); !w.shared && state == blockingPosterCurrent {
			return el("a", attrs("href", href, "class", "card-art"), el("img", attrs("src", mediaURL(projectID, shotText(poster, "path")), "alt", "Blocking study for "+title, "loading", "lazy")))
		}
		return el("a", attrs("href", href, "class", "card-art"), blockingDiagram(s, shotText(w.project, "aspect")))
	}
	if path == "" {
		return link("▶", href, "card-art")
	}
	src := mediaURL(projectID, path)
	if !w.shared {
		src += "?preview=grid"
	}
	return el("a", attrs("href", href, "class", "card-art"), el("img", attrs("src", src, "alt", title, "loading", "lazy", "decoding", "async")))
}
func (w workspacePage) shotSelector(name, selected string) gosx.Node {
	options := []any{attrs("name", name)}
	found := false
	for i, s := range w.shots {
		a := []any{attrs("value", shotText(s, "id"))}
		if name == "shot" && w.view == "library" {
			// Supply timing once per page, even with twelve placement forms.
			a = append(a, attrs("data-target-seconds", fmt.Sprint(number(s, "duration")), "data-selected-clip", shotText(s, "selected_clip")))
		}
		if shotText(s, "id") == selected {
			a = append(a, attrs("selected", "selected"))
			found = true
		}
		title := shotText(s, "title")
		if w.view == "library" {
			title = fmt.Sprintf("%03d · %s", (i+1)*10, title)
		}
		options = append(options, el("option", append(a, txt(title))...))
	}
	if !found && selected != "" {
		options = append(options, el("option", attrs("value", selected, "selected", "selected"), txt("Unavailable shot")))
	}
	label := "Shot"
	if name == "target" {
		label = "Destination shot"
	}
	return el("label", txt(label), el("select", options...))
}

func (w workspacePage) rangeTools(endpoint, start, end string) gosx.Node {
	mark := func(action, label, title string) gosx.Node {
		return el("button", attrs("type", "button", "data-range-action", action, "title", title, "disabled", "disabled"), txt(label))
	}
	return cls("div", "clip-tools",
		cls("div", "trim-values", w.field(endpoint, "Source in (s)", "start", start, "number"), w.field(endpoint, "Source out (s)", "end", end, "number")),
		cls("div", "trim-actions",
			mark("in", "Set in", "Use the current video position as the start"),
			mark("out", "Set out", "Use the current video position as the end"),
			mark("full", "Full clip", "Use the entire video"),
			mark("fit", "Fit to shot", "Use the target duration. Keep the in point or move it earlier if needed. Preview before saving."),
			mark("play", "Play range", "Play the chosen range without saving")),
		el("p", attrs("data-range-impact", "true", "role", "status", "class", "range-impact"), txt("Check the in and out points before saving.")))
}
func (w workspacePage) takeCard(a ProjectDocument, uses []takeUse) gosx.Node {
	w = w.scoped("asset", shotText(a, "id")).scoped("shot", shotText(w.shot, "id"))
	w = w.scoped("source_asset", shotText(a, "id")).scoped("source_shot", shotText(w.shot, "id"))
	kind, aid := shotText(a, "kind"), shotText(a, "id")
	binned := shotText(a, "binned_at") != ""
	label := w.takeHeading(fmt.Sprintf("%s · take %g · %s", kind, number(a, "take"), shotText(w.shot, "title")))
	if binned {
		label += " · binned"
	}
	if shotText(w.shot, "selected_"+kind) == aid {
		label += " · selected"
	}
	children := []any{attrs("data-asset", aid, "id", "take-"+(libraryTake{w.shot, a}).key()), el("h3", txt(label)), w.assetPreview(a), cls("p", "fine", txt(shotText(a, "original_name"))), cls("p", "fine", txt(shotText(a, "probe_error")))}
	children = append(children, w.compareTakeLink(a))
	if ref := object(a, "source_ref"); ref != nil {
		children = append(children, el("p", link("Open original clip", w.takeLink(shotText(ref, "shot_id"), shotText(ref, "asset_id")), "ready-link")))
	}
	if len(uses) > 0 {
		children = append(children, takeUsage(uses))
	}
	if w.inspection() {
		if kind == "keyframe" && shotText(w.shot, "selected_keyframe") == aid && imageApproved(w.project, w.shot) {
			children = append(children, cls("p", "status", txt("Approved starting image")))
		}
		if review := object(a, "editorial_review"); review != nil {
			children = append(children, el("p", txt(shotText(review, "status")+" · "+shotText(review, "note"))))
		}
		return cls("article", "paper take-card", children...)
	}
	if !binned {
		selects := w.controls("/select")
		selects = append(selects, hidden("asset", aid), hidden("kind", kind), button("Select this take"))
		if kind == "keyframe" {
			selects = append(selects, el("button", attrs("name", "approve", "value", "true"), txt("Select & approve starter")))
		}
		children = append(children, el("form", selects...))
	}
	if kind == "keyframe" && shotText(w.shot, "selected_keyframe") == aid {
		ready := "Approval needs review"
		if imageApproved(w.project, w.shot) {
			ready = "Approved starting image"
		}
		children = append(children, cls("p", "status", txt(ready)))
	}
	if kind == "clip" && !binned {
		if len(list(w.project, "music_sections")) > 0 {
			children = append(children, w.collectForm(a))
		}
		end := ""
		if rangeEnd(a) > 0 {
			end = fmt.Sprint(rangeEnd(a))
		}
		trim := w.controls("/clip-range")
		trim = append(trim, hidden("asset", aid), hidden("measured", fmt.Sprint(number(a, "duration_seconds"))), w.rangeTools("/clip-range", fmt.Sprint(number(a, "in_seconds")), end), button("Save source range"))
		children = append(children, el("form", trim...))
		place := w.controls("/place")
		place = append(place, hidden("asset", aid), hidden("measured", fmt.Sprint(number(a, "duration_seconds"))), w.shotSelector("target", w.form("/place").value("target", shotText(w.shot, "id"))), w.rangeTools("/place", fmt.Sprint(number(a, "in_seconds")), end), button("Place footage in shot"))
		children = append(children, w.takeDetails("/place", "Use this source elsewhere", el("form", place...)))
		if object(a, "source_ref") == nil {
			review := object(a, "editorial_review")
			f := w.controls("/review-clip")
			f = append(f, hidden("asset", aid), w.selectField("/review-clip", "Review status", "status", shotText(review, "status"), []string{"pending", "candidate", "avoid"}), w.field("/review-clip", "Setup / angle", "setup", shotText(review, "setup"), "text"), w.field("/review-clip", "Story phase", "phase", shotText(review, "phase"), "text"), w.field("/review-clip", "Review notes", "note", shotText(review, "note"), "textarea"), button("Save review"))
			children = append(children, w.takeDetails("/review-clip", "Editorial review", el("form", f...)))
		}
	}
	bin := w.controls("/bin")
	bin = append(bin, hidden("asset", aid))
	if binned {
		bin = append(bin, hidden("restore", "true"), button("Restore take"))
	} else {
		if note := w.binImpact(a, uses); note != "" {
			bin = append(bin, cls("p", "needs-work", txt(note)))
		}
		bin = append(bin, w.field("/bin", "Reason · optional", "reason", "", "text"), button("Move take to bin"))
	}
	children = append(children, w.takeDetails("/bin", "Take bin", el("form", bin...)))
	return cls("article", "paper take-card", children...)
}
