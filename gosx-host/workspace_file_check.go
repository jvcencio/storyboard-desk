package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"m31labs.dev/gosx"
)

// Only explicit checks touch media. Check one source at a time and release
// the project store lock before reading its contents.
type fileReport struct {
	interrupted               string
	hashes                    bool
	checked, matched, unknown int
	problems                  []fileProblem
	copies                    *copyReport
	selected                  map[string]string
}
type fileProblem struct{ Name, Path, Reason, Href string }

type mediaReader struct {
	ctx  context.Context
	file io.Reader
	read func(int)
}

func (r mediaReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, e := r.file.Read(p)
	if r.read != nil {
		r.read(n)
	}
	return n, e
}

func (s *ProjectStore) checkSource(ctx context.Context, pid string, a ProjectDocument, buf []byte) string {
	return s.checkSourceProgress(ctx, pid, a, buf, nil)
}

func (s *ProjectStore) checkSourceProgress(ctx context.Context, pid string, a ProjectDocument, buf []byte, progress func(int64, int64)) string {
	key := sourceKey(a)
	if !key.valid() {
		return "Invalid source path"
	}
	return verifyLocalSource(ctx, key, func() (*os.File, error) { return s.OpenMedia(pid, key.path) }, buf, progress)
}

// Reopen through the same scope-specific path checks after hashing.
func verifyLocalSource(ctx context.Context, key sourceID, open func() (*os.File, error), buf []byte, progress func(int64, int64)) string {
	f, err := open()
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
	reader := mediaReader{ctx: ctx, file: f}
	if progress != nil {
		var done int64
		reader.read = func(n int) { done += int64(n); progress(done, info.Size()) }
	}
	n, err := io.CopyBuffer(h, reader, buf)
	if err != nil || n != info.Size() {
		return "Could not read the entire file"
	}
	// An atomic replacement can leave the original open descriptor unchanged.
	// Check the path again after hashing as well as the inode we read.
	current, err := open()
	if err != nil {
		return "File changed during verification"
	}
	after, err := current.Stat()
	current.Close()
	if err != nil || !sameRegularFile(info, after) {
		return "File changed during verification"
	}
	return key.checkHash(fmt.Sprintf("%x", h.Sum(nil)))
}

func (w workspacePage) checkFiles(ctx context.Context, hashes bool) *fileReport {
	return w.scanFiles(ctx, hashes, nil)
}

func (w workspacePage) scanFiles(ctx context.Context, hashes bool, progress func(int, int, float64, string)) *fileReport {
	report := &fileReport{hashes: hashes}
	pid := shotText(w.project, "id")
	var buf []byte
	if hashes {
		buf = make([]byte, 256<<10)
	}
	if ctx.Err() != nil {
		return &fileReport{interrupted: "Check canceled."}
	}
	bad := map[sourceID]string{}
	var verified verifiedCopies
	withCopies := hashes && (w.labMode() || w.inspection())
	records := sourceRecords(w.project, w.shots)
	total := 0
	if progress != nil {
		all := slices.Collect(records)
		total = len(all)
		records = slices.Values(all)
	}
	for r := range records {
		if ctx.Err() != nil {
			return &fileReport{interrupted: "Check canceled."}
		}
		var bytesRead func(int64, int64)
		key := sourceKey(r.asset)
		size := key.size
		if progress != nil {
			progress(report.checked, total, 0, r.label)
		}
		if progress != nil || (withCopies && size <= 0) {
			bytesRead = func(done, actual int64) {
				size = actual
				if progress != nil {
					progress(report.checked, total, float64(done)/float64(actual), r.label)
				}
			}
		}
		reason := w.store.checkSourceProgress(ctx, pid, r.asset, buf, bytesRead)
		report.checked++
		if reason == "" {
			report.matched++
			if withCopies {
				verified.add(key, size, r)
			}
			continue
		}
		if reason == "No saved checksum" {
			report.unknown++
		}
		href := ""
		if r.shot != "" {
			href = w.takeLink(r.shot, shotText(r.asset, "id"))
		}
		bad[key] = reason
		path := key.path
		if !key.valid() {
			path = ""
		}
		report.problems = append(report.problems, fileProblem{r.label, path, reason, href})
	}
	if ctx.Err() != nil {
		return &fileReport{interrupted: "Check canceled."}
	}
	if len(bad) > 0 {
		report.selected = selectedWarnings(w.shots, bad)
	}
	if withCopies {
		report.copies = verified.report(w, progress != nil)
	}
	current, err := w.store.Load(pid)
	if err != nil || documentRevision(current) != documentRevision(w.project) {
		return &fileReport{interrupted: "The saved board changed or became unavailable during this check. Refresh and try again."}
	}
	return report
}

// A single checked file can be selected by several shots. Keep approval and
// duration as saved, and display these findings separately beside each use.
func selectedWarnings(shots []ProjectDocument, bad map[sourceID]string) map[string]string {
	results := map[string]string{}
	for _, shot := range shots {
		sid := shotText(shot, "id")
		still, clip := shotText(shot, "selected_keyframe"), shotText(shot, "selected_clip")
		if still == "" && clip == "" {
			continue
		}
		for _, take := range list(shot, "assets") {
			id := shotText(take, "id")
			if id == "" || id != still && id != clip || shotText(take, "binned_at") != "" {
				continue
			}
			reason := bad[sourceKey(take)]
			if reason == "" {
				continue
			}
			kind := "Starter"
			if id == clip {
				kind = "Clip"
			}
			if results[sid] != "" {
				results[sid] += " · "
			}
			results[sid] += kind + " · " + reason
		}
	}
	return results
}

type sourceResults struct {
	Summary, Message, Help string
	Issues                 []fileProblem
	Copies                 *copyReport
	Selected               map[string]string
}

func (w workspacePage) sourceResults() sourceResults {
	report := w.files
	result := sourceResults{Summary: "Check source files"}
	if report == nil {
		return result
	}
	if report.interrupted != "" {
		result.Message = report.interrupted
		return result
	}
	result.Summary = fmt.Sprintf("Source files · %d checked · %s", report.checked, countLabel(len(report.problems)-report.unknown, "issue"))
	result.Message = fmt.Sprintf("Revision %d · %s passed the quick check.", documentRevision(w.project), countLabel(report.matched, "file"))
	if report.hashes {
		result.Summary += fmt.Sprintf(" · %d verified · %d without checksums", report.matched, report.unknown)
		result.Message = fmt.Sprintf("Revision %d · %s matched the saved SHA-256 checksums.", documentRevision(w.project), countLabel(report.matched, "file"))
	}
	if report.checked == 0 {
		result.Message = "No source files are attached."
	}
	if report.checked > report.matched+report.unknown && (w.inspection() || w.labMode()) {
		result.Help = "For missing or damaged media with a saved checksum, choose 10 in Storyboard Desk Tools. It looks for exact matches in the same project or a checkpoint and opens a separate recovery trial."
	}
	result.Issues = report.problems
	result.Copies = report.copies
	result.Selected = report.selected
	if n := len(report.selected); n > 0 {
		result.Message += " Selected media affected on " + countLabel(n, "shot") + "."
	}
	return result
}

func (w workspacePage) fileChecks(base string) gosx.Node {
	result := w.sourceResults()
	children := []any{attrs("class", "file-checks", "id", "file-checks")}
	if w.files != nil {
		children = append(children, attrs("open", "open"))
	}
	if w.labMode() || w.inspection() {
		children = append(children, attrs("data-check-events", fmt.Sprintf("/file-events?project=%s&revision=%d", shotText(w.project, "id"), documentRevision(w.project))))
	}
	children = append(children, el("summary", txt(result.Summary)),
		cls("p", "fine", txt("Checks every shot take, including binned takes, plus visual references, scene audio, saved soundtracks and release files. The quick check looks for missing, unreadable or resized files. Verify contents reads each file with a saved checksum and can take several minutes.")),
		cls("div", "file-actions", link("Quick check", base+"&check=files#file-checks", "button secondary"), link("Verify contents", base+"&check=hashes#file-checks", "button secondary")),
		cls("div", "check-progress", attrs("hidden", ""), el("progress", attrs("aria-label", "Checking source files", "max", "1")), el("button", attrs("type", "button"), txt("Cancel"))),
		el("div", attrs("role", "status", "class", "check-status")))
	if w.files != nil {
		children = append(children, el("p", attrs("data-file-result", ""), txt(result.Message)))
		if result.Help != "" {
			children = append(children, cls("p", "fine", attrs("data-file-result", ""), txt(result.Help)))
		}
		if result.Copies != nil {
			children = append(children, result.Copies.panel())
		}
		for _, issue := range result.Issues {
			var title gosx.Node = el("span", txt(issue.Name))
			if issue.Href != "" {
				title = link(issue.Name, issue.Href, "ready-link")
			}
			children = append(children, cls("div", "file-problem", attrs("data-file-result", ""), el("div", title, cls("div", "fine", txt(issue.Path))), el("strong", txt(issue.Reason))))
		}
	}
	a := attrs("href", base+"#file-checks", "class", "ready-link", "data-dismiss-check", "")
	if w.files == nil {
		a = append(a, attrs("hidden", "")...)
	}
	children = append(children, el("a", a, txt("Dismiss report")))
	return el("details", children...)
}
