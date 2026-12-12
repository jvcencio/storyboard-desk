package main

import (
	"archive/zip"
	"bytes"
	"errors"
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
	if e = reportCheckpoints(&summary, archive, filepath.Join(target, "second.zip")); e != nil || !strings.Contains(summary.String(), "→ \"Alternate cut\"") || !strings.Contains(summary.String(), "1 file changes") {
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
	if e = reportCheckpoints(&summary, archive, broken); e == nil || summary.Len() != 0 {
		t.Fatal("showed an unverified report")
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
	if e = reportCheckpoints(&out, one, two); e != nil {
		t.Fatal(e)
	}
	for _, part := range []string{"2 changed project documents", "Added project \"Another project\"", "3.00 → 6.00 s", "keyframe take 1", "take 2", "starter approval lost", "Runtime change · +3.00 s", "composition"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %s in %s", part, out.String())
		}
	}
	out.Reset()
	if e = reportCheckpoints(&out, two, one); e != nil || !strings.Contains(out.String(), "Removed project") || !strings.Contains(out.String(), "-3.00 s") {
		t.Fatalf("reverse report %s %v", out.String(), e)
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
