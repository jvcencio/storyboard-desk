package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckpointSingleProject(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	other, e := s.Create("Private second board", "Other", "16:9")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.writeAux("", "cloud/jobs/private.json", []byte("worker queue")); e != nil {
		t.Fatal(e)
	}
	if e = s.writeAux(id, "jobs/private.json", []byte("pending job")); e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(filepath.Join(s.path, id, "exports", "empty"), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.path, id, "exports", "review.zip"), []byte("saved release"), 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	dir := t.TempDir()
	dest := filepath.Join(dir, "one.zip")
	var out bytes.Buffer
	if e = saveProjectCheckpoint(s.path, id, dest, nil, &out); e != nil || !strings.Contains(out.String(), "Verified project checkpoint") || strings.Contains(out.String(), "Private second") {
		t.Fatal(e, out.String())
	}
	if e = saveProjectCheckpoint(s.path, id, dest, nil, io.Discard); e == nil {
		t.Fatal("overwrote existing file")
	}
	restored := filepath.Join(dir, "restored")
	c, e := checkArchive(dest, restored)
	if e != nil || c.Project != id || c.health.projects != 1 || c.health.issues != 0 {
		t.Fatal(e, c)
	}
	if st, e := os.Stat(filepath.Join(restored, id, "exports", "empty")); e != nil || !st.IsDir() {
		t.Fatal(e)
	}
	files := storeHashes(t, restored)
	if len(files) != 8 {
		t.Fatalf("expected one board, six images and a release, got %v", files)
	}
	for name, hash := range files {
		if !projectCheckpointPath(id, filepath.ToSlash(name), false) || before[name] != hash {
			t.Fatalf("unexpected copy of %s", name)
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("checkpoint changed the source")
	}
	otherID := shotText(other, "id")
	if _, e = s.UpdateProject(otherID, documentRevision(other), ProjectDocument{"title": rawValue("Different project")}); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	if e = reportWorkspace(t.Context(), &out, dest, s.path); e != nil || !strings.Contains(out.String(), "0 file changes") || !strings.Contains(out.String(), id+" only") || strings.Contains(out.String(), otherID) {
		t.Fatal(e, out.String())
	}
	if _, e = s.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("Saved version 2")}); e != nil {
		t.Fatal(e)
	}
	second := filepath.Join(dir, "two.zip")
	if e = saveProjectCheckpoint(s.path, id, second, nil, io.Discard); e != nil {
		t.Fatal(e)
	}
	for _, compare := range []func() error{
		func() error { return reportWorkspace(t.Context(), &out, dest, s.path) },
		func() error { return reportCheckpoints(t.Context(), &out, dest, second) },
	} {
		out.Reset()
		if e = compare(); e != nil || !strings.Contains(out.String(), "1 file change") || !strings.Contains(out.String(), "Saved version 2") || strings.Contains(out.String(), otherID) {
			t.Fatal(e, out.String())
		}
	}
	different := filepath.Join(dir, "unrelated.zip")
	if e = saveProjectCheckpoint(s.path, otherID, different, nil, io.Discard); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	if e = reportCheckpoints(t.Context(), &out, dest, different); e == nil || out.Len() != 0 {
		t.Fatal("compared unrelated scopes")
	}
}

func TestCheckpointProjectRefusesMixedSave(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	inv, e := inventoryProject(r, id)
	if e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(t.TempDir(), "trial.zip")
	if _, e = s.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("Saved during backup")}); e != nil {
		t.Fatal(e)
	}
	if _, e = saveCheckpoint(r, inv, dest); e == nil {
		t.Fatal("accepted intervening save")
	}
	if _, e = os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("left a failed copy")
	}
	if e = saveProjectCheckpoint(s.path, ":pick", dest, strings.NewReader("\n"), io.Discard); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("created file on cancellation")
	}
	if e = saveProjectCheckpoint(s.path, ":pick", dest, strings.NewReader("1\n"), io.Discard); e != nil {
		t.Fatal(e)
	}
	if e = saveProjectCheckpoint(s.path, id, filepath.Join(s.path, "inside.zip"), nil, io.Discard); e == nil {
		t.Fatal("saved inside workspace")
	}
	for _, name := range []string{"project.json", "other/media/asset", id + "/jobs/private", id + "/private", id + "/media", id + "/exports", id + "/project.json/extra"} {
		if projectCheckpointPath(id, name, false) {
			t.Fatal("allowed", name)
		}
	}
}
