package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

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
	key := sourceKey(a)
	if !key.valid() {
		return "Invalid source path"
	}
	f, err := s.OpenMedia(pid, key.path)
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
	if reason := key.checkSize(info.Size()); reason != "" {
		return reason
	}
	if buf == nil {
		return ""
	}
	if key.checksum == "" {
		return "No saved checksum"
	}
	h := sha256.New()
	n, err := io.CopyBuffer(h, mediaReader{ctx, f}, buf)
	if err != nil || n != info.Size() {
		return "Could not read the entire file"
	}
	after, err := f.Stat()
	if err != nil || !after.ModTime().Equal(info.ModTime()) || after.Size() != info.Size() {
		return "File changed during verification"
	}
	return key.checkHash(fmt.Sprintf("%x", h.Sum(nil)))
}

func (w workspacePage) checkFiles(ctx context.Context, hashes bool) *fileReport {
	report := &fileReport{hashes: hashes}
	pid := shotText(w.project, "id")
	var buf []byte
	if hashes {
		buf = make([]byte, 256<<10)
	}
	for r := range sourceRecords(w.project, w.shots) {
		if ctx.Err() != nil {
			break
		}
		report.checked++
		reason := w.store.checkSource(ctx, pid, r.asset, buf)
		if reason == "" {
			report.matched++
			continue
		}
		if reason == "No saved checksum" {
			report.unknown++
		}
		href := ""
		if r.shot != "" {
			href = w.takeLink(r.shot, shotText(r.asset, "id"))
		}
		report.problems = append(report.problems, fileProblem{r.label, shotText(r.asset, "path"), reason, href})
	}
	return report
}

func (w workspacePage) fileChecks(base string) gosx.Node {
	summary := "Check source files"
	children := []any{attrs("class", "file-checks", "id", "file-checks")}
	report := w.files
	if report != nil {
		summary = fmt.Sprintf("Source files · %d checked · %s", report.checked, countLabel(len(report.problems)-report.unknown, "issue"))
		if report.hashes {
			summary += fmt.Sprintf(" · %d verified · %d without checksums", report.matched, report.unknown)
		}
		children = append(children, attrs("open", "open"))
	}
	children = append(children, el("summary", txt(summary)),
		cls("p", "fine", txt("Checks every shot take, including binned takes, plus visual references, scene audio, saved soundtracks and release files. The quick check looks for missing, unreadable or resized files. Verify contents reads each file with a saved checksum and can take several minutes.")),
		cls("div", "file-actions", link("Quick check", base+"&check=files#file-checks", "button secondary"), link("Verify contents", base+"&check=hashes#file-checks", "button secondary")))
	if report != nil {
		message := fmt.Sprintf("Revision %d · %s passed the quick check.", documentRevision(w.project), countLabel(report.matched, "file"))
		if report.hashes {
			message = fmt.Sprintf("Revision %d · %s matched the saved SHA-256 checksums.", documentRevision(w.project), countLabel(report.matched, "file"))
		}
		if report.checked == 0 {
			message = "No source files are attached."
		}
		children = append(children, el("p", txt(message)))
		if report.checked > report.matched+report.unknown && (w.inspection() || w.labMode()) {
			children = append(children, cls("p", "fine", txt("For missing or damaged media with a saved checksum, choose 10 in Storyboard Desk Tools. It looks for exact matches in the same project or a checkpoint and opens a separate recovery trial.")))
		}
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
