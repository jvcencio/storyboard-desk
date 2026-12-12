package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type checkpointInventory struct {
	project  string
	identity os.FileInfo
	folders  []string
	files    []workspaceFile
	bytes    uint64
}
type workspaceFile struct {
	name string
	info os.FileInfo
}

func checkpointParent(target string) (string, error) {
	parent, e := filepath.Abs(filepath.Dir(target))
	if e != nil {
		return "", e
	}
	parent, e = filepath.EvalSymlinks(parent)
	if e != nil {
		return "", e
	}
	if e = checkStorageVolume(parent); e != nil {
		return "", e
	}
	for d := parent; ; d = filepath.Dir(d) {
		for _, marker := range []string{storageLockName, "project.json"} {
			if _, err := os.Lstat(filepath.Join(d, marker)); err == nil {
				return "", fmt.Errorf("choose a location outside existing Storyboard Desk workspaces")
			} else if !os.IsNotExist(err) {
				return "", err
			}
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	return parent, nil
}

// Older workspaces may predate the ownership file. Check the selected output
// folder for the original project layout without opening any project document.
// Do not enumerate unrelated ancestors or the system temporary directory.
func checkpointOutputParent(target string) (string, error) {
	parent, e := checkpointParent(target)
	if e != nil {
		return "", e
	}
	for dir := parent; ; dir = filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if !entry.IsDir() || !projectIDPattern.MatchString(entry.Name()) {
				continue
			}
			project := filepath.Join(dir, entry.Name())
			if _, err := os.Lstat(filepath.Join(project, "project.json")); err == nil {
				if media, err := os.Lstat(filepath.Join(project, "media")); err == nil && media.IsDir() {
					return "", fmt.Errorf("choose a location outside existing Storyboard Desk workspaces")
				}
			}
		}
		switch filepath.Base(dir) {
		case "cloud", "jobs", "runtime":
			continue
		}
		return parent, nil
	}
}

func checkpointSpace(parent string, required uint64) error {
	free, e := storageFree(parent)
	if e != nil {
		return e
	}
	if free < required {
		return fmt.Errorf("insufficient space for the copy · %.1f MiB needed · %.1f MiB free", float64(required)/(1<<20), float64(free)/(1<<20))
	}
	return nil
}

// Walk first so unsupported files, low disk space and oversized inventories
// are detected before writing a potentially large archive.
func inventoryWorkspace(s *ProjectStore) (checkpointInventory, error) {
	result, e := inventoryTree(s.root, workspaceScope)
	if e != nil {
		return result, e
	}
	return result, s.check()
}

// A project trial reads just the selected board and its media. In particular
// it never brings over worker queues, exports, ledgers or workspace settings.
type inventoryScope int

const (
	workspaceScope inventoryScope = iota
	trialScope
	projectScope
)

func inventoryTree(root *os.Root, scope inventoryScope) (checkpointInventory, error) {
	return inventoryTreeContext(context.Background(), root, scope)
}

func inventoryTreeContext(ctx context.Context, root *os.Root, scope inventoryScope) (checkpointInventory, error) {
	var result checkpointInventory
	e := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if name == storageLockName || name == "cloud/worker.lock" {
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("invalid workspace lock %q", name)
			}
			return nil
		}
		if scope != workspaceScope && !includeProjectPath(name, d.IsDir(), scope) {
			if name == "project.json" || name == "media" || scope == projectScope && name == "exports" {
				return fmt.Errorf("unexpected file type for %q", name)
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if name == "runtime" && d.IsDir() {
			return fs.SkipDir
		}
		if !checkpointPath(name) {
			return fmt.Errorf("cannot checkpoint path %q", name)
		}
		if d.IsDir() {
			result.folders = append(result.folders, name)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot checkpoint a link or special file %q", name)
		}
		if info.Size() < 0 || ^uint64(0)-result.bytes < uint64(info.Size()) {
			return fmt.Errorf("invalid workspace size")
		}
		result.bytes += uint64(info.Size())
		result.files = append(result.files, workspaceFile{name, info})
		return nil
	})
	if e != nil {
		return result, e
	}
	if len(result.files) == 0 {
		return result, fmt.Errorf("workspace has no saved files")
	}
	return result, nil
}

func (inv checkpointInventory) manifest() (checkpoint, error) {
	c := checkpoint{Format: checkpointFormat, Created: stamp(), Project: inv.project, Folders: inv.folders, Files: make([]checkpointFile, len(inv.files))}
	placeholder := strings.Repeat("0", 64)
	for i, f := range inv.files {
		c.Files[i] = checkpointFile{f.name, f.info.Size(), placeholder}
	}
	if b, e := json.Marshal(c); e != nil || len(b)+1 > checkpointManifestLimit {
		return c, fmt.Errorf("too many files for this checkpoint format")
	}
	return c, nil
}

func (inv checkpointInventory) unchanged(s *ProjectStore) error {
	var now checkpointInventory
	var e error
	if inv.project != "" {
		now, e = inventoryProject(s, inv.project)
	} else {
		now, e = inventoryWorkspace(s)
	}
	if e != nil {
		return e
	}
	return inv.compare(now)
}

func (inv checkpointInventory) compare(now checkpointInventory) error {
	if inv.project != now.project || inv.project != "" && !os.SameFile(inv.identity, now.identity) || !slices.Equal(inv.folders, now.folders) || len(inv.files) != len(now.files) {
		return fmt.Errorf("workspace contents changed during checkpoint")
	}
	for i, src := range inv.files {
		dst := now.files[i]
		if src.name != dst.name || !sameRegularFile(src.info, dst.info) {
			return fmt.Errorf("file changed during checkpoint: %q", src.name)
		}
	}
	return nil
}

func writeCheckpointMember(progress *transferProgress, z *zip.Writer, s *ProjectStore, src workspaceFile, item *checkpointFile) error {
	out, e := z.CreateHeader(&zip.FileHeader{Name: "data/" + src.name, Method: zip.Store})
	if e != nil {
		return e
	}
	return digestWorkspaceFile(s, src, item, io.MultiWriter(out, progress))
}

func digestWorkspaceFile(s *ProjectStore, src workspaceFile, item *checkpointFile, out io.Writer) error {
	file, e := s.root.Open(filepath.FromSlash(src.name))
	if e != nil {
		return e
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil || !sameRegularFile(src.info, info) || info.Size() != item.Size {
		return fmt.Errorf("file changed during checkpoint: %q", src.name)
	}
	h := sha256.New()
	n, e := io.CopyN(io.MultiWriter(out, h), file, item.Size)
	if e != nil {
		return e
	}
	info, e = file.Stat()
	if n != item.Size || e != nil || !sameRegularFile(src.info, info) {
		return fmt.Errorf("file changed during checkpoint: %q", src.name)
	}
	item.Hash = hex.EncodeToString(h.Sum(nil))
	return nil
}
