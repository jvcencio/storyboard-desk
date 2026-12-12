package main

import (
	"archive/zip"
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
	Files   []checkpointFile `json:"files"`
}

func checkpointPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	// Runtime locks and logs are recreated locally.
	switch strings.ToLower(name) {
	case storageLockName, "cloud/worker.lock", "runtime":
		return false
	}
	return !strings.HasPrefix(strings.ToLower(name), "runtime/")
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
	var result checkpoint
	s, e := checkpointSource(dir)
	if e != nil {
		return result, e
	}
	defer s.Close()
	parent, e := filepath.Abs(filepath.Dir(dest))
	if e != nil {
		return result, e
	}
	parent, e = filepath.EvalSymlinks(parent)
	if e != nil {
		return result, e
	}
	if e = checkStorageVolume(parent); e != nil {
		return result, e
	}
	for d := parent; ; d = filepath.Dir(d) {
		info, err := os.Stat(d)
		if err != nil {
			return result, err
		}
		if os.SameFile(info, s.identity) {
			return result, fmt.Errorf("save the checkpoint outside the workspace")
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	if !strings.EqualFold(filepath.Ext(dest), ".zip") {
		return result, fmt.Errorf("choose a new .zip file")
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
			os.Remove(dest)
		}
	}()
	z := zip.NewWriter(file)
	result = checkpoint{Format: checkpointFormat, Created: stamp()}
	e = fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if name == "runtime" && d.IsDir() {
			return fs.SkipDir
		}
		if name == storageLockName || name == "cloud/worker.lock" {
			return nil
		}
		if !checkpointPath(name) {
			return fmt.Errorf("cannot checkpoint path %q", name)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot checkpoint a link or special file %q", name)
		}
		src, err := s.root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer src.Close()
		f, err := src.Stat()
		if err != nil || !os.SameFile(info, f) {
			return fmt.Errorf("file changed during checkpoint: %s", name)
		}
		out, err := z.CreateHeader(&zip.FileHeader{Name: "data/" + name, Method: zip.Store})
		if err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, hash), src)
		if err != nil {
			return err
		}
		after, err := src.Stat()
		current, statErr := s.root.Lstat(filepath.FromSlash(name))
		if err != nil || statErr != nil || !os.SameFile(info, current) || n != info.Size() || !after.ModTime().Equal(info.ModTime()) {
			return fmt.Errorf("file changed during checkpoint: %s", name)
		}
		result.Files = append(result.Files, checkpointFile{name, n, hex.EncodeToString(hash.Sum(nil))})
		return nil
	})
	if e != nil {
		return result, e
	}
	if e = s.check(); e != nil {
		return result, e
	}
	if len(result.Files) == 0 {
		return result, fmt.Errorf("workspace has no saved files")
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
	verified, e := checkArchive(dest, "")
	if e != nil {
		return result, e
	}
	if saved, err := os.Lstat(dest); err != nil || !os.SameFile(created, saved) {
		return result, fmt.Errorf("checkpoint destination changed during verification")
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
	return c, entries, nil
}

func verifyStream(r io.Reader, w io.Writer, expected checkpointFile) error {
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(w, hash), r)
	if e != nil || n != expected.Size || hex.EncodeToString(hash.Sum(nil)) != expected.Hash {
		return fmt.Errorf("checkpoint verification failed for %q", expected.Name)
	}
	return nil
}

func verifiedCheckpoint(z *zip.ReadCloser) (checkpoint, map[string]*zip.File, error) {
	c, entries, e := parseCheckpoint(z)
	if e != nil {
		return c, nil, e
	}
	for _, item := range c.Files {
		f, e := entries[item.Name].Open()
		if e != nil {
			return c, nil, e
		}
		e = verifyStream(f, io.Discard, item)
		f.Close()
		if e != nil {
			return c, nil, e
		}
	}
	return c, entries, nil
}

// Verify every byte before creating the destination. Read the files back
// after extraction, with private permissions and exclusive creation.
func checkArchive(archive, destination string) (checkpoint, error) {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return checkpoint{}, e
	}
	defer z.Close()
	c, entries, e := verifiedCheckpoint(z)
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
	parent, e := filepath.EvalSymlinks(filepath.Dir(dest))
	if e != nil {
		return c, e
	}
	if e = checkStorageVolume(parent); e != nil {
		return c, e
	}
	for d := parent; ; d = filepath.Dir(d) {
		_, err := os.Lstat(filepath.Join(d, storageLockName))
		if err == nil {
			return c, fmt.Errorf("choose a new directory outside existing Storyboard Desk workspaces")
		}
		if !os.IsNotExist(err) {
			return c, err
		}
		if d == filepath.Dir(d) {
			break
		}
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
	for _, item := range c.Files {
		if err := restoreCheckpointFile(root, item, entries[item.Name]); err != nil {
			return c, fmt.Errorf("incomplete restore in %s: %w", dest, err)
		}
	}
	return c, syncStorageDirectory(root)
}

func restoreCheckpointFile(root *os.Root, item checkpointFile, f *zip.File) error {
	name := filepath.FromSlash(item.Name)
	if err := root.MkdirAll(filepath.FromSlash(path.Dir(item.Name)), 0700); err != nil {
		return err
	}
	src, e := f.Open()
	if e != nil {
		return e
	}
	defer src.Close()
	out, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	e = verifyStream(src, out, item)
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
	return verifyStream(restored, io.Discard, item)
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
