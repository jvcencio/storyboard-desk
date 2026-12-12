package main

import (
	"archive/zip"
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"m31labs.dev/gosx"
)

type exportFile struct {
	rel    string
	info   os.FileInfo
	report string
	failed bool
}

func (r exportFile) release() bool {
	return strings.HasPrefix(r.rel, "exports/release-") && strings.HasSuffix(r.rel, ".zip")
}

func (s *ProjectStore) Exports(id string) ([]exportFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkReader(); err != nil {
		return nil, err
	}
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat("exports")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("exports must be a real directory")
	}
	f, err := dir.Open("exports")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var rows []exportFile
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".part") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		rel := "exports/" + entry.Name()
		if err = safeProjectPath(dir, rel, false); err != nil {
			return nil, err
		}
		info, err := dir.Lstat(rel)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected an exported file")
		}
		rows = append(rows, exportFile{rel: rel, info: info})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.info.ModTime().Equal(b.info.ModTime()) {
			return a.rel < b.rel
		}
		return a.info.ModTime().After(b.info.ModTime())
	})
	return rows, nil
}

type releaseReader struct {
	ctx context.Context
	f   *os.File
}

func (r releaseReader) ReadAt(p []byte, off int64) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.f.ReadAt(p, off)
}

// Only a listed release archive may be checked. Hold no project lock while
// streaming its contents. Never extract a member or follow the manifest's paths.
func (s *ProjectStore) checkRelease(ctx context.Context, id string, row exportFile) (string, error) {
	f, err := s.OpenMedia(id, row.rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !sameRegularFile(row.info, info) {
		return "", fmt.Errorf("file changed before verification")
	}
	z, err := zip.NewReader(releaseReader{ctx, f}, info.Size())
	if err != nil {
		return "", err
	}
	version, n, err := verifyReleaseContents(z)
	if err != nil {
		return "", err
	}
	after, err := f.Stat()
	if err != nil || !sameRegularFile(info, after) {
		return "", fmt.Errorf("file changed during verification")
	}
	return fmt.Sprintf("Verified %s · %s matched the release manifest", version, countLabel(n, "file")), nil
}

func (w *workspacePage) loadExports(ctx context.Context, verify string) {
	id := shotText(w.project, "id")
	rows, e := w.store.Exports(id)
	if e != nil {
		w.message = e.Error()
		return
	}
	w.exportFiles = rows
	if verify == "" {
		return
	}
	for i, row := range rows {
		if row.rel != verify || !row.release() {
			continue
		}
		report, err := w.store.checkRelease(ctx, id, row)
		if err != nil {
			rows[i].failed = true
			report = "Could not verify · " + err.Error()
		}
		rows[i].report = report
		return
	}
	w.message = "That release ZIP is unavailable. Choose one from the list."
}

func (w workspacePage) releaseHistory() gosx.Node {
	parts := []any{attrs("id", "masters"), el("h2", txt("Release masters"))}
	masters := list(w.project, "release_masters")
	if len(masters) == 0 {
		parts = append(parts, el("p", txt("No recorded releases.")))
	}
	for i := len(masters) - 1; i >= 0; i-- {
		v := masters[i]
		files := list(v, "files")
		body := []any{el("summary", txt(fmt.Sprintf("%s · revision %d · %s", shotText(v, "version"), int(number(v, "revision")), countLabel(len(files), "file"))))}
		if i == len(masters)-1 {
			body = append(body, attrs("open", "open"))
		}
		for _, file := range files {
			body = append(body, el("p", el("strong", txt(shotText(file, "role")+" · ")), txt(shotText(file, "original_name")), cls("span", "fine", txt(" · "+excerpt(shotText(file, "sha256"), 12)))))
		}
		parts = append(parts, el("details", body...))
	}
	return cls("section", "paper recording-history", parts...)
}

func exportSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d bytes", size)
	}
	if size < 1<<20 {
		return fmt.Sprintf("%.1f KiB", float64(size)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
}
func (w workspacePage) exports() gosx.Node {
	rows := []any{attrs("id", "exports"), el("h2", txt("Exports")), el("p", txt("Newest first. Verify a release ZIP to compare its contents with the checksums saved inside it. This check leaves the project and ZIP unchanged."))}
	for _, file := range w.exportFiles {
		name := strings.TrimPrefix(file.rel, "exports/")
		meta := file.info.ModTime().Local().Format("2 Jan 2006 · 15:04") + " · " + exportSize(file.info.Size())
		parts := []any{el("div", el("strong", txt(name)), cls("div", "fine", txt(meta)))}
		if file.release() {
			parts = append(parts, link("Verify ZIP", w.href("exports", shotText(w.shot, "id"))+"&verify_release="+url.QueryEscape(file.rel)+"#release-check", "button secondary"))
		}
		parts = append(parts, link("Download ↓", mediaURL(shotText(w.project, "id"), file.rel), "button secondary"))
		if file.report != "" {
			style := "release-result"
			if file.failed {
				style += " failed"
			}
			parts = append(parts, cls("div", style, attrs("id", "release-check", "role", "status"), txt(file.report)))
		}
		rows = append(rows, cls("div", "export-file", parts...))
	}
	if len(w.exportFiles) == 0 {
		message := "Export a review package above, or create a reel/editor package from a song section."
		if w.inspection() {
			message = "No saved exports."
		} else if w.hasTrial() {
			message = "This trial only shows new exports. Existing exports stayed with the original project."
		}
		rows = append(rows, el("p", txt(message)))
	}
	return cls("section", "paper", rows...)
}
