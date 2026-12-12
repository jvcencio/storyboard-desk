package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const checkpointManifest = "storyboard-checkpoint.json"
const checkpointFormat = "storyboard-desk-checkpoint-v1"
const checkpointManifestLimit = 32 << 20

type checkpointFile struct {
	Name string `json:"name"`
	Size int64  `json:"bytes"`
	Hash string `json:"sha256"`
}
type checkpoint struct {
	Format  string           `json:"format"`
	Created string           `json:"created"`
	Project string           `json:"project,omitempty"`
	Files   []checkpointFile `json:"files"`
	Folders []string         `json:"folders,omitempty"`
	health  checkpointHealth
}

func checkpointPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	// Runtime locks and logs are recreated locally.
	lower := strings.ToLower(name)
	for _, reserved := range []string{storageLockName, "cloud/worker.lock", "runtime"} {
		if lower == reserved || strings.HasPrefix(lower, reserved+"/") {
			return false
		}
	}
	return true
}

// Checkpoints are offline snapshots. Do not create an owner file in an
// arbitrary supplied folder or start providers, workers, or automatic recovery.
func checkpointSource(dir string) (*ProjectStore, error) {
	abs, e := filepath.Abs(dir)
	if e != nil {
		return nil, e
	}
	abs, e = filepath.EvalSymlinks(abs)
	if e != nil {
		return nil, e
	}
	if e = checkStorageVolume(abs); e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(abs)
	if e != nil {
		return nil, e
	}
	s := &ProjectStore{root: root, path: abs}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	s.identity, e = root.Stat(".")
	if e != nil {
		return nil, e
	}
	info, e := root.Lstat(storageLockName)
	if e != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("choose an existing Storyboard Desk data folder with its ownership file")
	}
	s.owner, e = root.OpenFile(storageLockName, os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = lockStorage(s.owner); e != nil {
		return nil, fmt.Errorf("%w: close the workspace before taking a checkpoint", errProjectStoreOwned)
	}
	if e = s.check(); e != nil {
		return nil, e
	}
	if e = s.holdLegacyWorker(); e != nil {
		return nil, e
	}
	ok = true
	return s, nil
}

func createCheckpoint(dir, dest string) (checkpoint, error) {
	return createCheckpointContext(context.Background(), dir, dest)
}

func createCheckpointContext(ctx context.Context, dir, dest string) (checkpoint, error) {
	var result checkpoint
	s, e := checkpointSource(dir)
	if e != nil {
		return result, e
	}
	defer s.Close()
	inventory, e := inventoryWorkspace(s)
	if e != nil {
		return result, e
	}
	return saveCheckpointContext(ctx, s, inventory, dest)
}

func saveCheckpoint(s *ProjectStore, inventory checkpointInventory, dest string) (checkpoint, error) {
	return saveCheckpointContext(context.Background(), s, inventory, dest)
}

// Browser downloads must stop copying large media when a tab is closed.
type checkpointWriter struct {
	ctx context.Context
	io.Writer
}

func (w checkpointWriter) Write(p []byte) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	return w.Writer.Write(p)
}

func saveCheckpointContext(ctx context.Context, s *ProjectStore, inventory checkpointInventory, dest string) (result checkpoint, failure error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	parent, e := checkpointOutputParent(dest)
	if e != nil {
		return result, e
	}
	if !strings.EqualFold(filepath.Ext(dest), ".zip") {
		return result, fmt.Errorf("choose a new .zip file")
	}
	if inventory.project != "" {
		if err := outsideSource(s, parent); err != nil {
			return result, err
		}
	} else if e = s.check(); e != nil {
		return result, e
	}
	result, e = inventory.manifest()
	if e != nil {
		return result, e
	}
	if e = checkpointSpace(parent, inventory.bytes); e != nil {
		return result, e
	}
	dest = filepath.Join(parent, filepath.Base(dest))
	file, e := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return result, e
	}
	created, e := file.Stat()
	if e != nil {
		file.Close()
		return result, e
	}
	complete := false
	defer func() {
		file.Close()
		if info, err := os.Lstat(dest); !complete && err == nil && os.SameFile(created, info) {
			failure = errors.Join(failure, os.Remove(dest))
		}
	}()
	z := zip.NewWriter(checkpointWriter{ctx, file})
	progress := beginTransfer(ctx, "Write checkpoint", float64(inventory.bytes))
	for i, src := range inventory.files {
		if e = ctx.Err(); e != nil {
			return result, e
		}
		if e = writeCheckpointMember(progress, z, s, src, &result.Files[i]); e != nil {
			return result, e
		}
	}
	if e = inventory.unchanged(s); e != nil {
		return result, e
	}
	out, e := z.CreateHeader(&zip.FileHeader{Name: checkpointManifest, Method: zip.Store})
	if e != nil {
		return result, e
	}
	if e = json.NewEncoder(out).Encode(result); e != nil {
		return result, e
	}
	if e = z.Close(); e != nil {
		return result, e
	}
	if e = file.Sync(); e != nil {
		return result, e
	}
	if e = file.Close(); e != nil {
		return result, e
	}
	verified, e := checkArchiveContext(ctx, dest, "")
	if e != nil {
		return result, e
	}
	if e = ctx.Err(); e != nil {
		return result, e
	}
	if saved, err := os.Lstat(dest); err != nil || !os.SameFile(created, saved) {
		return result, fmt.Errorf("checkpoint destination changed during verification")
	}
	if e = inventory.unchanged(s); e != nil {
		return result, e
	}
	if e = ctx.Err(); e != nil {
		return result, e
	}
	complete = true
	return verified, nil
}

func parseCheckpoint(z *zip.ReadCloser) (checkpoint, map[string]*zip.File, error) {
	var c checkpoint
	entries := map[string]*zip.File{}
	var manifest *zip.File
	for _, f := range z.File {
		if !f.Mode().IsRegular() || f.Method != zip.Store || f.UncompressedSize64 != f.CompressedSize64 {
			return c, nil, fmt.Errorf("unexpected checkpoint entry")
		}
		if f.Name == checkpointManifest && manifest == nil {
			manifest = f
			continue
		}
		name, ok := strings.CutPrefix(f.Name, "data/")
		if !ok || !checkpointPath(name) || entries[name] != nil {
			return c, nil, fmt.Errorf("invalid or duplicate checkpoint path %q", name)
		}
		entries[name] = f
	}
	if len(entries) == 0 || manifest == nil || manifest.UncompressedSize64 > checkpointManifestLimit {
		return c, nil, fmt.Errorf("missing or invalid checkpoint manifest")
	}
	stream, e := manifest.Open()
	if e != nil {
		return c, nil, e
	}
	defer stream.Close()
	b, e := io.ReadAll(io.LimitReader(stream, checkpointManifestLimit+1))
	if e != nil || len(b) > checkpointManifestLimit || json.Unmarshal(b, &c) != nil || c.Format != checkpointFormat || len(entries) != len(c.Files) {
		return c, nil, fmt.Errorf("checkpoint manifest does not match archive")
	}
	seen := map[string]bool{}
	for _, f := range c.Files {
		file := entries[f.Name]
		if file == nil || seen[f.Name] || f.Size < 0 || uint64(f.Size) != file.UncompressedSize64 || len(f.Hash) != 64 {
			return c, nil, fmt.Errorf("invalid checkpoint inventory")
		}
		seen[f.Name] = true
	}
	for _, name := range c.Folders {
		if !checkpointPath(name) || seen[name] {
			return c, nil, fmt.Errorf("invalid checkpoint folder %q", name)
		}
		seen[name] = true
	}
	for name := range seen {
		if c.Project != "" && !projectCheckpointPath(c.Project, name, entries[name] == nil) {
			return c, nil, fmt.Errorf("unexpected entry in single-project checkpoint")
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if entries[dir] != nil {
				return c, nil, fmt.Errorf("checkpoint file conflicts with folder %q", dir)
			}
		}
	}
	if c.Project != "" && (!projectIDPattern.MatchString(c.Project) || entries[c.Project+"/project.json"] == nil) {
		return c, nil, fmt.Errorf("missing project document in single-project checkpoint")
	}
	return c, entries, nil
}

func verifyStream(r io.Reader, w io.Writer, expected checkpointFile) error {
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(w, hash), r)
	if errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
		return e
	}
	if e != nil || n != expected.Size || hex.EncodeToString(hash.Sum(nil)) != expected.Hash {
		return fmt.Errorf("checkpoint verification failed for %q", expected.Name)
	}
	return nil
}

func verifyCheckpointContext(ctx context.Context, z *zip.ReadCloser) (checkpoint, map[string]*zip.File, error) {
	if err := ctx.Err(); err != nil {
		return checkpoint{}, nil, err
	}
	c, entries, e := parseCheckpoint(z)
	if e != nil {
		return c, nil, e
	}
	files := make(map[string]checkpointFile, len(c.Files))
	var size float64
	for _, item := range c.Files {
		files[item.Name] = item
		size += float64(item.Size)
	}
	progress := beginTransfer(ctx, "Verify checkpoint", size)
	c.health.checkScoutIndex(files)
	for _, item := range c.Files {
		if e = ctx.Err(); e != nil {
			return c, nil, e
		}
		f, e := entries[item.Name].Open()
		if e != nil {
			return c, nil, e
		}
		var doc bytes.Buffer
		var output io.Writer = io.Discard
		id, ok := strings.CutSuffix(item.Name, "/project.json")
		project := ok && projectIDPattern.MatchString(id)
		if (project || item.Name == scoutIndex) && item.Size <= maxProjectBytes {
			output = &doc
		}
		e = verifyStream(progress.reader(f, 1), output, item)
		f.Close()
		if e != nil {
			return c, nil, e
		}
		if item.Name == scoutIndex {
			if item.Size > maxProjectBytes {
				c.health.warn("Scouting library · index too large to check")
			} else {
				c.health.inspectScouts(doc.Bytes(), files)
			}
		} else if project {
			if item.Size > maxProjectBytes {
				c.health.warn(fmt.Sprintf("Project %s · project document exceeds the editor size limit", id))
			} else {
				c.health.inspectProject(id, doc.Bytes(), files)
			}
		}
	}
	return c, entries, ctx.Err()
}

// Verify every byte before creating the destination. Read the files back
// after extraction, with private permissions and exclusive creation.
func checkArchive(archive, destination string) (checkpoint, error) {
	return checkArchiveContext(context.Background(), archive, destination)
}

func checkArchiveContext(ctx context.Context, archive, destination string) (checkpoint, error) {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return checkpoint{}, e
	}
	defer z.Close()
	c, entries, e := verifyCheckpointContext(ctx, z)
	if e != nil {
		return c, e
	}
	if destination == "" {
		return c, nil
	}
	dest, e := filepath.Abs(destination)
	if e != nil {
		return c, e
	}
	parent, e := checkpointOutputParent(dest)
	if e != nil {
		return c, e
	}
	var total uint64
	for _, f := range c.Files {
		if ^uint64(0)-total < uint64(f.Size) {
			return c, fmt.Errorf("checkpoint size overflow")
		}
		total += uint64(f.Size)
	}
	if e = checkpointSpace(parent, total); e != nil {
		return c, e
	}
	if e = ctx.Err(); e != nil {
		return c, e
	}
	dest = filepath.Join(parent, filepath.Base(dest))
	if e = os.Mkdir(dest, 0700); e != nil {
		return c, fmt.Errorf("restore needs a new folder: %w", e)
	}
	root, e := os.OpenRoot(dest)
	if e != nil {
		return c, e
	}
	defer root.Close()
	// Reserve the new workspace before bringing in its first file. Neither a
	// second restore nor an editor should operate on a partial extraction.
	owner, e := root.OpenFile(storageLockName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return c, e
	}
	defer owner.Close()
	if e = lockStorage(owner); e != nil {
		return c, e
	}
	if _, e = owner.WriteAt([]byte{0}, 0); e != nil {
		return c, e
	}
	if e = owner.Sync(); e != nil {
		return c, e
	}
	for _, folder := range c.Folders {
		if e = ctx.Err(); e != nil {
			return c, fmt.Errorf("incomplete restore in %s: %w", dest, e)
		}
		if err := root.MkdirAll(filepath.FromSlash(folder), 0700); err != nil {
			return c, fmt.Errorf("incomplete restore in %s: %w", dest, err)
		}
	}
	progress := beginTransfer(ctx, "Restore and check files", float64(total))
	for _, item := range c.Files {
		if err := restoreCheckpointFile(progress, root, item, entries[item.Name]); err != nil {
			return c, fmt.Errorf("incomplete restore in %s: %w", dest, err)
		}
	}
	return c, syncStorageDirectory(root)
}

func restoreCheckpointFile(progress *transferProgress, root *os.Root, item checkpointFile, f *zip.File) error {
	src, e := f.Open()
	if e != nil {
		return e
	}
	defer src.Close()
	return restoreVerifiedFile(progress, root, item, src)
}

func restoreVerifiedFile(progress *transferProgress, root *os.Root, item checkpointFile, src io.Reader) error {
	if err := progress.ctx.Err(); err != nil {
		return err
	}
	name := filepath.FromSlash(item.Name)
	if err := root.MkdirAll(filepath.FromSlash(path.Dir(item.Name)), 0700); err != nil {
		return err
	}
	out, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	e = verifyStream(progress.reader(src, 2), out, item)
	if e == nil {
		e = out.Sync()
	}
	if e = errors.Join(e, out.Close()); e != nil {
		return e
	}
	restored, e := root.Open(name)
	if e != nil {
		return e
	}
	defer restored.Close()
	return verifyStream(progress.reader(restored, 2), io.Discard, item)
}

func compareCheckpoints(a, b checkpoint) []string {
	first := map[string]string{}
	for _, f := range a.Files {
		first[f.Name] = f.Hash
	}
	var changes []string
	for _, f := range b.Files {
		if hash, ok := first[f.Name]; !ok {
			changes = append(changes, "Added "+f.Name)
		} else if hash != f.Hash {
			changes = append(changes, "Changed "+f.Name)
		}
		delete(first, f.Name)
	}
	for name := range first {
		changes = append(changes, "Removed "+name)
	}
	sort.Strings(changes)
	return changes
}
