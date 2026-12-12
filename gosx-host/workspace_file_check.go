package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"m31labs.dev/gosx"
)

// Only explicit checks touch media. Keep one file open at a time and release
// the project store lock before reading its contents.
type fileReport struct {
	hashes                    bool
	checked, matched, unknown int
	problems                  []fileProblem
}
type fileProblem struct{ name, path, reason, href string }

type mediaReader struct {
	ctx  context.Context
	file *os.File
}

func (r mediaReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}

func (s *ProjectStore) checkSource(ctx context.Context, pid string, a ProjectDocument, buf []byte) string {
	path := shotText(a, "path")
	if !strings.HasPrefix(path, "media/") {
		return "Invalid source path"
	}
	f, err := s.OpenMedia(pid, path)
	if errors.Is(err, os.ErrNotExist) {
		return "Missing file"
	}
	if err != nil {
		return "Cannot open safely"
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "Cannot read file"
	}
	if info.Size() == 0 {
		return "Empty file"
	}
	if n := number(a, "bytes"); n > 0 && int64(n) != info.Size() {
		return "Size changed"
	}
	if buf == nil {
		return ""
	}
	expected := shotText(a, "sha256")
	if expected == "" {
		return "No saved checksum"
	}
	h := sha256.New()
	n, err := io.CopyBuffer(h, mediaReader{ctx, f}, buf)
	if err != nil || n != info.Size() {
		return "Could not read the entire file"
	}
	if !strings.EqualFold(expected, fmt.Sprintf("%x", h.Sum(nil))) {
		return "Contents changed"
	}
	return ""
}

func (w workspacePage) checkFiles(ctx context.Context, hashes bool) *fileReport {
	report := &fileReport{hashes: hashes}
	pid := shotText(w.project, "id")
	var buf []byte
	if hashes {
		buf = make([]byte, 256<<10)
	}
	check := func(a ProjectDocument, name, href string) {
		if ctx.Err() != nil {
			return
		}
		report.checked++
		reason := w.store.checkSource(ctx, pid, a, buf)
		if reason == "" {
			report.matched++
			return
		}
		if reason == "No saved checksum" {
			report.unknown++
		}
		report.problems = append(report.problems, fileProblem{name, shotText(a, "path"), reason, href})
	}
	if track := object(w.project, "soundtrack"); track != nil {
		check(track, "Soundtrack", "")
	}
	for _, ref := range list(w.project, "visual_references") {
		check(ref, "Visual reference · "+shotText(ref, "title"), "")
	}
	for _, take := range list(w.project, "scene_audio_takes") {
		check(take, "Scene audio · "+shotText(take, "scene"), "")
	}
	for i, shot := range w.shots {
		if ctx.Err() != nil {
			break
		}
		sid := shotText(shot, "id")
		for _, a := range list(shot, "assets") {
			take := libraryTake{shot, a}
			name := fmt.Sprintf("%03d · %s", (i+1)*10, take.label())
			if shotText(a, "binned_at") != "" {
				name += " · binned"
			} else if shotText(shot, "selected_"+shotText(a, "kind")) == shotText(a, "id") {
				name += " · selected"
			}
			q := readLibraryQuery(nil)
			q.focus = take.key()
			check(a, name, q.href(pid, sid, "", w.promptProvider))
		}
	}
	return report
}

func (w workspacePage) fileChecks(base string) gosx.Node {
	summary := "Check source files"
	children := []any{attrs("class", "file-checks", "id", "file-checks")}
	report := w.files
	if report != nil {
		summary = fmt.Sprintf("Source files · %d checked · %d issues", report.checked, len(report.problems)-report.unknown)
		if report.hashes {
			summary += fmt.Sprintf(" · %d verified · %d without checksums", report.matched, report.unknown)
		}
		children = append(children, attrs("open", "open"))
	}
	children = append(children, el("summary", txt(summary)),
		cls("p", "fine", txt("Checks every shot take, including binned takes, plus visual references, scene audio and the current soundtrack. The quick check looks for missing, unreadable or resized files. Verify contents reads each file with a saved checksum and can take several minutes.")),
		cls("div", "file-actions", link("Quick check", base+"&check=files#file-checks", "button secondary"), link("Verify contents", base+"&check=hashes#file-checks", "button secondary")))
	if report != nil {
		message := fmt.Sprintf("Revision %d · %d files passed the quick check.", documentRevision(w.project), report.matched)
		if report.hashes {
			message = fmt.Sprintf("Revision %d · %d files matched their saved SHA-256 checksums.", documentRevision(w.project), report.matched)
		}
		if report.checked == 0 {
			message = "No source files are attached."
		}
		children = append(children, el("p", txt(message)))
		for _, issue := range report.problems {
			var title gosx.Node = el("span", txt(issue.name))
			if issue.href != "" {
				title = link(issue.name, issue.href, "ready-link")
			}
			children = append(children, cls("div", "file-problem", el("div", title, cls("div", "fine", txt(issue.path))), el("strong", txt(issue.reason))))
		}
		children = append(children, link("Dismiss report", base+"#file-checks", "ready-link"))
	}
	return el("details", children...)
}
