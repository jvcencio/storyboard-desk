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

func TestTrialWhileEditorOpen(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	data, err := labArtwork(0)
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.ImportMedia(id, sid, "keyframe", "art.png", int64(len(data)), bytes.NewReader(data), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	media := shotText(list(list(p, "shots")[0], "assets")[0], "path")
	if _, err = s.Create("Other board", "Other", "16:9"); err != nil {
		t.Fatal(err)
	}
	if err = s.writeAux("", "cloud/jobs/other.json", []byte("private worker file")); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(s.path, id, "exports"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.path, id, "exports", "review.zip"), []byte("export"), 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	before := storeHashes(t, s.path)
	var out bytes.Buffer
	tmp := t.TempDir()
	if wrong, err := projectLab(s, id, tmp, &out); err == nil {
		wrong.Close()
		t.Fatal("used a writer as the source")
	}
	copy, err := projectLab(reader, id, tmp, &out)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	if !copy.lab || copy.inspect || !strings.Contains(out.String(), "1 source file verified") || strings.Contains(copy.labNote, "source issue") {
		t.Fatalf("trial flags %s %s", copy.labNote, out.String())
	}
	files := storeHashes(t, copy.path)
	if len(files) != 2 {
		t.Fatalf("trial included other workspace files: %d", len(files))
	}
	for _, name := range []string{filepath.Join(id, "project.json"), filepath.Join(id, media)} {
		if files[name] != before[name] {
			t.Fatalf("different copy of %s", name)
		}
		a, e1 := os.Stat(filepath.Join(s.path, name))
		b, e2 := os.Stat(filepath.Join(copy.path, name))
		if e1 != nil || e2 != nil || os.SameFile(a, b) {
			t.Fatalf("shared file %s", name)
		}
	}
	if _, err = copy.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Trial only")}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(copy.path, id, media), []byte("lab edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("trial changed the open workspace")
	}
	if _, err = s.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Editor only")}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := copy.Load(id)
	if err != nil || shotText(list(reloaded, "shots")[0], "title") != "Trial only" {
		t.Fatal("trial followed later saves")
	}
}

type whenCopyStarts func()

func (fn whenCopyStarts) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("Copying")) {
		fn()
	}
	return len(b), nil
}

func TestTrialRefusesConcurrentChanges(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	reader, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	tmp := t.TempDir()
	for _, change := range []func(){
		func() {
			var e error
			p, e = s.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Saved mid-copy")})
			if e != nil {
				t.Fatal(e)
			}
		},
		func() {
			if e := os.MkdirAll(filepath.Join(s.path, id, "media"), 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(filepath.Join(s.path, id, "media", "new.png"), []byte("new"), 0600); e != nil {
				t.Fatal(e)
			}
		},
	} {
		trial, err := projectLab(reader, id, tmp, whenCopyStarts(change))
		if err == nil {
			trial.Close()
			t.Fatal("opened a mixed revision")
		}
		if !strings.Contains(err.Error(), "changed during copy") {
			t.Fatal(err)
		}
		if entries, e := os.ReadDir(tmp); e != nil || len(entries) != 0 {
			t.Fatal("partial trial left behind")
		}
	}
}

func TestTrialPickerDamageAndNesting(t *testing.T) {
	root, id := legacyFixtureCopy(t)
	s, e := openInspection(root)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var out bytes.Buffer
	if err := os.Mkdir(filepath.Join(root, "damaged"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "damaged", "project.json"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	chosen, e := pickSavedProject(s, strings.NewReader("invalid\n0\n1\n"), &out)
	if e != nil || chosen != id || !strings.Contains(out.String(), "Skipped") {
		t.Fatalf("picker %q %v · %s", chosen, e, out.String())
	}
	if chosen, e = pickSavedProject(s, strings.NewReader("\n"), io.Discard); e != nil || chosen != "" {
		t.Fatal("failed to cancel")
	}
	before := storeHashes(t, root)
	for _, target := range []string{root, filepath.Join(root, id)} {
		if _, err := projectLab(s, id, target, io.Discard); err == nil {
			t.Fatal("allowed nested temp folder")
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("picker wrote to a workspace without a lock")
	}
	if _, err := os.Stat(filepath.Join(root, storageLockName)); !os.IsNotExist(err) {
		t.Fatal("created a lock")
	}
	media := filepath.Join(root, id, "media", "first", "e2d9cf447f23.png")
	if err := os.Rename(media, media+".missing"); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	lab, e := projectLab(s, id, tmp, &out)
	if e != nil {
		t.Fatal(e)
	}
	defer lab.Close()
	if !strings.Contains(lab.labNote, "source issue") || !strings.Contains(out.String(), "Missing file") {
		t.Fatalf("missing file went unreported: %s", out.String())
	}
	if e = os.Symlink(media+".missing", media); e != nil {
		t.Skip("symlink unavailable")
	}
	if _, e = projectLab(s, id, tmp, &out); e == nil {
		t.Fatal("trial followed a symlink")
	}
}
