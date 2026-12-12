package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckpointRoundTripAndCompare(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	s, e := OpenProjectStore(root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	target := t.TempDir()
	archive := filepath.Join(target, "Opening scene 雪.zip")
	if _, e = createCheckpoint(root, archive); !errors.Is(e, errProjectStoreOwned) {
		t.Fatalf("active writer not protected: %v", e)
	}
	if e = s.writeAux("", "cloud/jobs/archive.json", []byte("reviewed-job-receipt")); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, root)
	if _, e = createCheckpoint(root, filepath.Join(root, "nested.zip")); e == nil {
		t.Fatal("allowed checkpoint inside workspace")
	}
	a, e := createCheckpoint(root, archive)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = createCheckpoint(root, archive); e == nil {
		t.Fatal("overwrote an existing archive")
	}
	if _, e = checkArchive(archive, root); e == nil {
		t.Fatal("restored in place")
	}
	if _, e = checkArchive(archive, filepath.Join(root, "restore")); e == nil {
		t.Fatal("nested restore")
	}
	copyDir := filepath.Join(target, "Restored")
	b, e := checkArchive(archive, copyDir)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(before, storeHashes(t, root)) || !reflect.DeepEqual(before, storeHashes(t, copyDir)) {
		t.Fatal("checkpoint round trip changed data")
	}
	if _, e = checkArchive(archive, filepath.Join(copyDir, "nested")); e == nil {
		t.Fatal("nested restore allowed before the first editor launch")
	}
	if _, e = createCheckpoint(copyDir, filepath.Join(target, "fresh.zip")); e != nil {
		t.Fatal("newly restored workspace could not be checkpointed", e)
	}
	next, e := OpenProjectStore(copyDir, false)
	if e != nil {
		t.Fatal(e)
	}
	p, e := next.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = next.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("Alternate cut")}); e != nil {
		t.Fatal(e)
	}
	next.Close()
	changed, e := createCheckpoint(copyDir, filepath.Join(target, "second.zip"))
	if e != nil {
		t.Fatal(e)
	}
	if diff := compareCheckpoints(a, changed); len(diff) != 1 || diff[0] != "Changed "+id+"/project.json" {
		t.Fatalf("diff: %v", diff)
	}
	var summary bytes.Buffer
	if e = reportCheckpoints(t.Context(), &summary, archive, filepath.Join(target, "second.zip")); e != nil || !strings.Contains(summary.String(), "→ \"Alternate cut\"") || !strings.Contains(summary.String(), "1 file change") {
		t.Fatalf("report: %v %s", e, summary.String())
	}
	if !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("edit to restored copy affected source")
	}
	lab, e := prepareLab(t.TempDir(), archive)
	if e != nil {
		t.Fatal(e)
	}
	labProject, e := lab.Load(id)
	if e != nil || !lab.lab || !reflect.DeepEqual(before, storeHashes(t, lab.path)) {
		t.Fatalf("lab extraction: %v", e)
	}
	if _, e = lab.UpdateProject(id, documentRevision(labProject), ProjectDocument{"title": rawValue("Testing edits")}); e != nil {
		t.Fatal(e)
	}
	lab.Close()
	if !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("lab edit reached the source workspace")
	}
	if check, e := checkArchive(archive, ""); e != nil || !reflect.DeepEqual(a, check) {
		t.Fatal("lab changed the checkpoint")
	}
	data, e := os.ReadFile(archive)
	if e != nil {
		t.Fatal(e)
	}
	pos := bytes.Index(data, []byte("reviewed-job-receipt"))
	if pos < 0 {
		t.Fatal("receipt not stored")
	}
	data[pos] ^= 1
	broken := filepath.Join(target, "bad.zip")
	if e = os.WriteFile(broken, data, 0600); e != nil {
		t.Fatal(e)
	}
	refuse := filepath.Join(target, "do-not-create")
	if _, e = checkArchive(broken, refuse); e == nil {
		t.Fatal("restored a corrupt checkpoint")
	}
	if _, e = os.Stat(refuse); !os.IsNotExist(e) {
		t.Fatal("created destination before verification")
	}
	summary.Reset()
	if e = reportCheckpoints(t.Context(), &summary, archive, broken); e == nil || summary.Len() != 0 {
		t.Fatal("showed an unverified report")
	}
}

func TestCheckpointLegacyDestinations(t *testing.T) {
	legacy, id := legacyFixtureCopy(t)
	before := storeHashes(t, legacy)
	s := testStore(t)
	createTestProject(t, s)
	s.Close()
	out := t.TempDir()
	archive := filepath.Join(out, "source.zip")
	if _, e := createCheckpoint(s.path, archive); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{legacy, filepath.Join(legacy, id), filepath.Join(legacy, id, "media"), filepath.Join(legacy, "cloud", "jobs")} {
		if _, e := checkArchive(archive, filepath.Join(dir, "nested")); e == nil || !strings.Contains(e.Error(), "outside") {
			t.Fatalf("unsafe restore in %s: %v", dir, e)
		}
		if _, e := createCheckpoint(s.path, filepath.Join(dir, "nested.zip")); e == nil || !strings.Contains(e.Error(), "outside") {
			t.Fatalf("unsafe checkpoint in %s: %v", dir, e)
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, legacy)) {
		t.Fatal("modified a legacy project")
	}
	if _, e := os.Lstat(filepath.Join(legacy, storageLockName)); !os.IsNotExist(e) {
		t.Fatal("claimed legacy workspace")
	}
}

func TestCheckpointLiveComparison(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	shot := list(p, "shots")[0]
	path := id + "/" + shotText(list(shot, "assets")[0], "path")
	s.Close()
	archive := filepath.Join(t.TempDir(), "before.zip")
	if _, e = createCheckpoint(s.path, archive); e != nil {
		t.Fatal(e)
	}
	writer, e := OpenProjectStore(s.path, false)
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Close()
	var out bytes.Buffer
	if e = reportWorkspace(t.Context(), &out, archive, s.path); e != nil || !strings.Contains(out.String(), "0 file changes") {
		t.Fatalf("clean workspace: %v %s", e, out.String())
	}
	p, e = writer.UpdateShot(id, shotText(shot, "id"), documentRevision(p), ProjectDocument{"duration": rawValue(5), "composition": rawValue("Wind on the river")})
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(s.path, filepath.FromSlash(path))
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	data[1] ^= 1
	if e = os.WriteFile(file, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(s.path, id, "empty folder"), 0700); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	out.Reset()
	if e = reportWorkspace(t.Context(), &out, archive, s.path); e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"1 changed project document", "3.00 → 5.00 s", "starter approval lost", "2 file changes", "Changed " + path, "1 folder change", "Added folder", "Saved workspace", "1 issue"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q: %s", want, out.String())
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("report changed saved files")
	}
	z, e := zip.OpenReader(archive)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	previous, e := archiveSource(t.Context(), z, "Checkpoint")
	if e != nil {
		t.Fatal(e)
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	inv, e := inventoryTree(reader.root, workspaceScope)
	if e != nil {
		t.Fatal(e)
	}
	// Simulate another save after all hashes are read and before the report
	// is published. A stale partial summary would be misleading.
	original := previous.open
	saved := false
	previous.open = func(name string) (io.ReadCloser, error) {
		if _, err := writer.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("Another save")}); err != nil {
			t.Fatal(err)
		}
		saved = true
		return original(name)
	}
	out.Reset()
	if e = compareInventory(t.Context(), &out, previous, reader, inv); e == nil || !saved || out.Len() != 0 || !strings.Contains(e.Error(), "changed during comparison") {
		t.Fatalf("concurrent save: %v %t %s", e, saved, out.String())
	}
	if reader.owner != nil || reader.cloud != nil || reader.planner != nil {
		t.Fatal("opened writer or providers")
	}
}

func TestCheckpointShotReport(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	root := s.path
	s.Close()
	dir := t.TempDir()
	one, two := filepath.Join(dir, "take1.zip"), filepath.Join(dir, "take2.zip")
	if _, e = createCheckpoint(root, one); e != nil {
		t.Fatal(e)
	}
	s, e = OpenProjectStore(root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	shot := list(p, "shots")[0]
	pid, sid := shotText(p, "id"), shotText(shot, "id")
	p, e = s.UpdateShot(pid, sid, documentRevision(p), ProjectDocument{"duration": rawValue(6), "composition": rawValue("New composition")})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Choose(pid, sid, "keyframe", shotText(list(shot, "assets")[1], "id"), false, documentRevision(p)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Create("Another project", "New", "9:16"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	if _, e = createCheckpoint(root, two); e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e = reportCheckpoints(t.Context(), &out, one, two); e != nil {
		t.Fatal(e)
	}
	for _, part := range []string{"2 changed project documents", "Added project \"Another project\"", "3.00 → 6.00 s", "keyframe take 1", "take 2", "starter approval lost", "Runtime change · +3.00 s", "composition"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %s in %s", part, out.String())
		}
	}
	out.Reset()
	if e = reportCheckpoints(t.Context(), &out, two, one); e != nil || !strings.Contains(out.String(), "Removed project") || !strings.Contains(out.String(), "-3.00 s") {
		t.Fatalf("reverse report %s %v", out.String(), e)
	}
}

func TestCheckpointReportsPreexistingDamage(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	b := createTestProject(t, s)
	s.Close()
	archive := filepath.Join(t.TempDir(), "snapshot.zip")
	assets := list(list(p, "shots")[0], "assets")
	file := func(i int) string { return filepath.Join(s.path, shotText(p, "id"), shotText(assets[i], "path")) }
	data, e := os.ReadFile(file(0))
	if e != nil {
		t.Fatal(e)
	}
	data[0] ^= 1
	if e = os.WriteFile(file(0), data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(file(1), file(1)+".lost"); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.path, shotText(b, "id"), "project.json"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	c, e := createCheckpoint(s.path, archive)
	if e != nil {
		t.Fatal(e)
	}
	var report bytes.Buffer
	c.health.print(&report)
	for _, want := range []string{"1 readable project", "4 source files verified", "3 issues", "Missing file", "Contents changed", "unreadable project document"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("missing %q in %s", want, report.String())
		}
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if _, e = checkArchive(archive, dest); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) || !reflect.DeepEqual(before, storeHashes(t, dest)) {
		t.Fatal("overwrote or dropped a damaged file")
	}
}

func TestCheckpointRejectsLinksAndUnsafeMembers(t *testing.T) {
	s := testStore(t)
	createTestProject(t, s)
	s.Close()
	target := t.TempDir()
	if e := os.Symlink(target, filepath.Join(s.path, "link")); e == nil {
		if _, e = createCheckpoint(s.path, filepath.Join(target, "refused.zip")); e == nil {
			t.Fatal("followed a symlink")
		}
	}
	for _, name := range []string{"data/../escape", "data//absolute", "data/cloud/worker.lock", "data/dir\\file", "data/" + storageLockName, "data/folder:member", "data/runtime/log"} {
		if checkpointPath(strings.TrimPrefix(name, "data/")) {
			t.Errorf("unsafe name %q accepted", name)
		}
	}
	for _, name := range []string{"data/project.json", checkpointManifest} {
		file, e := os.CreateTemp(target, "duplicates-*.zip")
		if e != nil {
			t.Fatal(e)
		}
		z := zip.NewWriter(file)
		for i := 0; i < 2; i++ {
			if _, e = z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}); e != nil {
				t.Fatal(e)
			}
		}
		z.Close()
		file.Close()
		if _, e = checkArchive(file.Name(), ""); e == nil {
			t.Fatal("accepted duplicate entries")
		}
	}
}

func TestCheckpointFoldersAndInventory(t *testing.T) {
	s := testStore(t)
	pid := shotText(createTestProject(t, s), "id")
	folder := filepath.Join(pid, "media", "unused")
	if e := os.MkdirAll(filepath.Join(s.path, folder), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(filepath.Join(s.path, "runtime", "test"), 0700); e != nil {
		t.Fatal(e)
	}
	info, e := inventoryWorkspace(s)
	if e != nil {
		t.Fatal(e)
	}
	if e = info.unchanged(s); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.path, folder, "appeared"), []byte("snapshot"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = info.unchanged(s); e == nil {
		t.Fatal("missed file created during snapshot")
	}
	extra := filepath.Join(pid, "exports", "empty 雪")
	if e = os.MkdirAll(filepath.Join(s.path, extra), 0700); e != nil {
		t.Fatal(e)
	}
	s.Close()
	other := testStore(t)
	otherID := shotText(createTestProject(t, other), "id")
	before := storeHashes(t, other.path)
	if _, e = createCheckpoint(s.path, filepath.Join(other.path, otherID, "inside.zip")); e == nil {
		t.Fatal("wrote an archive inside another workspace")
	}
	base := t.TempDir()
	archive, dest := filepath.Join(base, "backup.zip"), filepath.Join(base, "copy")
	if _, e = createCheckpoint(s.path, archive); e != nil {
		t.Fatal(e)
	}
	if _, e = checkArchive(archive, filepath.Join(other.path, otherID, "inside")); e == nil {
		t.Fatal("restored inside another workspace")
	}
	if !reflect.DeepEqual(before, storeHashes(t, other.path)) {
		t.Fatal("other projects changed")
	}
	if _, e = checkArchive(archive, dest); e != nil {
		t.Fatal(e)
	}
	if st, e := os.Stat(filepath.Join(dest, extra)); e != nil || !st.IsDir() {
		t.Fatalf("lost empty folder %v", e)
	}
	if _, e = os.Stat(filepath.Join(dest, "runtime")); !os.IsNotExist(e) {
		t.Fatal("included runtime logs")
	}
	if e = checkpointSpace(base, ^uint64(0)); e == nil {
		t.Fatal("accepted impossible free space")
	}
	for _, name := range []string{storageLockName + "/hidden", "cloud/worker.lock/ignored", "../bad", "/root"} {
		if checkpointPath(name) {
			t.Fatalf("unsafe folder %q", name)
		}
	}
}
