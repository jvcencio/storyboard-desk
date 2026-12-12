package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func startProjectLab(open bool, root, id, recoverMedia string) error {
	clearLabEnvironment()
	source, err := openInspection(root)
	if err != nil {
		return err
	}
	if id == ":pick" {
		id, err = pickSavedProject(source, os.Stdin, os.Stdout)
		if err != nil || id == "" {
			source.Close()
			return err
		}
	}
	ctx, stop := terminalTransfer(os.Stdout)
	trial, err := copyTrialContext(ctx, source, id, os.TempDir(), os.Stdout, recoverMedia)
	stop()
	source.Close()
	if err != nil {
		return err
	}
	return serveLab(trial, open)
}

func pickSavedProject(s *ProjectStore, in io.Reader, out io.Writer) (string, error) {
	var index workspaceIndex
	projects, err := s.workspaceProjects(&index)
	if err != nil {
		return "", err
	}
	for _, problem := range index.issues {
		fmt.Fprintf(out, "Skipped %q\n", problem)
	}
	if len(projects) == 0 {
		return "", fmt.Errorf("no readable saved projects in this folder")
	}
	fmt.Fprintln(out, "Choose a saved project. Unsaved changes stay in the original editor.")
	for i, p := range projects {
		fmt.Fprintf(out, "%d    %q · %s\n", i+1, shotText(p, "title"), shotText(p, "id"))
	}
	scanner := bufio.NewScanner(in)
	for {
		fmt.Fprint(out, "Project number or Return to cancel > ")
		if !scanner.Scan() {
			return "", scanner.Err()
		}
		answer := strings.TrimSpace(scanner.Text())
		if answer == "" {
			return "", nil
		}
		if i, e := strconv.Atoi(answer); e == nil && i > 0 && i <= len(projects) {
			return shotText(projects[i-1], "id"), nil
		}
		fmt.Fprintf(out, "Choose a number from 1 to %d.\n", len(projects))
	}
}

func trialParent(source *ProjectStore, temp string) (string, error) {
	if !source.inspect {
		return "", fmt.Errorf("project trials require a read-only source")
	}
	base, err := checkpointParent(filepath.Join(temp, "storyboard-lab"))
	if err != nil {
		return "", err
	}
	return base, outsideSource(source, base)
}

func outsideSource(source *ProjectStore, base string) error {
	if !source.inspect {
		return fmt.Errorf("use a read-only source for a project copy")
	}
	// Legacy folders may have no owner file. Also check identities instead of
	// comparing names so symlinks and case-insensitive aliases cannot nest it.
	for d := base; ; d = filepath.Dir(d) {
		info, err := os.Stat(d)
		if err != nil {
			return err
		}
		if os.SameFile(info, source.identity) {
			return fmt.Errorf("choose a location outside the source workspace")
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	return nil
}

// Copy a saved revision into a fresh private workspace. A trial is never
// linked back to the original. There is no merge or write-back path.
func projectLab(source *ProjectStore, id, temp string, out io.Writer) (*ProjectStore, error) {
	return copyProjectTrial(source, id, temp, out, "")
}

func copyProjectTrial(source *ProjectStore, id, temp string, out io.Writer, recoverMedia string) (*ProjectStore, error) {
	return copyTrialContext(context.Background(), source, id, temp, out, recoverMedia)
}

func copyTrialContext(ctx context.Context, source *ProjectStore, id, temp string, out io.Writer, recoverMedia string) (_ *ProjectStore, failure error) {
	base, err := trialParent(source, temp)
	if err != nil {
		return nil, err
	}
	if err = source.checkReader(); err != nil {
		return nil, err
	}
	src, err := projectDirectory(source.root, id)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	identity, err := src.Stat(".")
	if err != nil {
		return nil, err
	}
	original, err := src.Lstat("project.json")
	if err != nil {
		return nil, err
	}
	p, err := readProjectSnapshot(src, id)
	if err != nil {
		return nil, err
	}
	inv, err := inventoryTree(src, trialScope)
	if err != nil {
		return nil, err
	}
	if err = checkpointSpace(base, inv.bytes); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	title, rev := shotText(p.document, "title"), documentRevision(p.document)
	fmt.Fprintf(out, "Copying %q · revision %d · %d files · %.1f MiB\n", title, rev, len(inv.files), float64(inv.bytes)/(1<<20))
	parent, err := os.MkdirTemp(base, "storyboard-lab-")
	if err != nil {
		return nil, err
	}
	created, err := os.Lstat(parent)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if current, e := os.Lstat(parent); !complete && e == nil && os.SameFile(created, current) {
			failure = errors.Join(failure, os.RemoveAll(parent))
		}
	}()
	dir := filepath.Join(parent, "workspace")
	dest := filepath.Join(dir, id)
	if err = os.MkdirAll(dest, 0700); err != nil {
		return nil, err
	}
	files, err := copyTrialFiles(beginTransfer(ctx, "Copy and check project", float64(inv.bytes)), src, dest, id, inv)
	if err != nil {
		return nil, err
	}
	now, err := inventoryTree(src, trialScope)
	if err != nil {
		return nil, err
	}
	if err = inv.compare(now); err != nil {
		return nil, fmt.Errorf("project changed during copy. Try again after saving")
	}
	if err = source.checkReader(); err != nil {
		return nil, err
	}
	latest, err := source.root.Lstat(id)
	if err != nil || !os.SameFile(identity, latest) {
		return nil, fmt.Errorf("source folder changed during copy")
	}
	latest, err = src.Lstat("project.json")
	if err != nil || !sameRegularFile(original, latest) {
		return nil, fmt.Errorf("project changed during copy. Try again after saving")
	}
	document, err := os.ReadFile(filepath.Join(dest, "project.json"))
	if err != nil {
		return nil, err
	}
	copied, err := decodeProjectSnapshot(document, id)
	if err != nil {
		return nil, err
	}
	if documentRevision(copied.document) != rev {
		return nil, ErrRevision
	}
	var recovered []recoveredFile
	recoveryNote := ""
	if recoverMedia != "" {
		recovered, err = recoverTrialMedia(ctx, parent, id, copied, files, recoverMedia, out)
		if err != nil {
			return nil, err
		}
		recoveryNote = " · " + countLabel(len(recovered), "file") + " recovered in this trial"
		fmt.Fprintln(out, "Recovery finished in the temporary copy only"+recoveryNote)
	}
	var health checkpointHealth
	health.inspectSnapshot(id, copied, files)
	health.print(out)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	lab, err := openLabStore(dir, false)
	if err != nil {
		return nil, err
	}
	lab.labBaseline = copied
	lab.labRecovered = recovered
	lab.labNote = fmt.Sprintf("Independent copy from revision %d · no sync to original", rev) + recoveryNote
	if health.issues > 0 {
		lab.labNote += " · " + countLabel(health.issues, "source issue") + " at copy time. Check Readiness."
	}
	complete = true
	return lab, nil
}

func copyTrialFiles(progress *transferProgress, src *os.Root, dest, id string, inv checkpointInventory) (map[string]checkpointFile, error) {
	dst, err := os.OpenRoot(dest)
	if err != nil {
		return nil, err
	}
	defer dst.Close()
	for _, name := range inv.folders {
		if err = progress.ctx.Err(); err != nil {
			return nil, err
		}
		if err = dst.Mkdir(filepath.FromSlash(name), 0700); err != nil {
			return nil, err
		}
	}
	files := make(map[string]checkpointFile, len(inv.files))
	for _, entry := range inv.files {
		if err = progress.ctx.Err(); err != nil {
			return nil, err
		}
		item, err := copyTrialFile(progress, src, dst, entry)
		if err != nil {
			return nil, err
		}
		files[id+"/"+entry.name] = item
	}
	return files, nil
}

// Never hard-link a source file, even on the same volume. Verify the new
// bytes independently and limit the stream if the writer grows a file.
func copyTrialFile(progress *transferProgress, src, dst *os.Root, entry workspaceFile) (checkpointFile, error) {
	item := checkpointFile{Name: entry.name, Size: entry.info.Size()}
	name := filepath.FromSlash(entry.name)
	in, err := src.Open(name)
	if err != nil {
		return item, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !sameRegularFile(entry.info, info) {
		return item, fmt.Errorf("file changed during copy · %q", entry.name)
	}
	f, err := dst.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return item, err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), progress.reader(io.LimitReader(in, item.Size), 2))
	if err == nil && n != item.Size {
		err = fmt.Errorf("file changed during copy · %q", entry.name)
	}
	if err == nil {
		item.Hash = hex.EncodeToString(hash.Sum(nil))
		err = verifyStream(progress.reader(io.NewSectionReader(f, 0, n), 2), io.Discard, item)
	}
	return item, errors.Join(err, f.Close())
}
