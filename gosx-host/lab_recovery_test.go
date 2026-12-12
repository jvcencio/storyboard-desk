package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type recoveryFixture struct {
	root, id, archive string
	original          map[string][]byte
	before            map[string][32]byte
}

func newRecoveryFixture(t *testing.T) recoveryFixture {
	t.Helper()
	s := testStore(t)
	p, err := s.CreateTemplate(ProjectDocument{"title": rawValue("Along the divide"), "shots": rawValue([]ProjectDocument{{"title": rawValue("Looking west"), "duration": rawValue(5)}})})
	if err != nil {
		t.Fatal(err)
	}
	root, id, sid := s.path, shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	original := map[string][]byte{}
	var names []string
	for i := range 5 {
		body, e := labArtwork(i)
		if e != nil {
			t.Fatal(e)
		}
		p, e = s.ImportMedia(id, sid, "keyframe", fmt.Sprintf("View %d.png", i+1), int64(len(body)), bytes.NewReader(body), documentRevision(p), "", "")
		if e != nil {
			t.Fatal(e)
		}
		name := shotText(list(list(p, "shots")[0], "assets")[i], "path")
		names = append(names, name)
		original[name] = body
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "before.zip")
	if _, err = createCheckpoint(root, archive); err != nil {
		t.Fatal(err)
	}
	writer, err := OpenProjectStore(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { writer.Close() })
	if _, err = writer.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("View from the pass")}); err != nil {
		t.Fatal(err)
	}
	path := func(n int) string { return filepath.Join(root, id, names[n]) }
	write := func(n int, data []byte) {
		t.Helper()
		if err := os.WriteFile(path(n), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(0, original[names[1]])
	write(1, original[names[0]])
	if err = os.Rename(path(2), path(2)+".moved"); err != nil {
		t.Fatal(err)
	}
	wrong := bytes.Clone(original[names[3]])
	wrong[12] ^= 1
	write(3, wrong)
	if err = os.Rename(path(4), filepath.Join(t.TempDir(), "gone.png")); err != nil {
		t.Fatal(err)
	}
	return recoveryFixture{root, id, archive, original, storeHashes(t, root)}
}

func (f recoveryFixture) trial(t *testing.T, archive string) *ProjectStore {
	t.Helper()
	reader, e := openInspection(f.root)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	trial, e := copyProjectTrial(reader, f.id, t.TempDir(), io.Discard, archive)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { trial.Close() })
	return trial
}

func TestTrialMediaRecovery(t *testing.T) {
	f := newRecoveryFixture(t)
	archiveBefore := storeHashes(t, filepath.Dir(f.archive))
	plain := f.trial(t, "")
	if len(plain.labRecovered) != 0 || !strings.Contains(plain.labNote, "5 source issues") {
		t.Fatal(plain.labNote)
	}
	local := f.trial(t, ":local")
	if len(local.labRecovered) != 3 || !strings.Contains(local.labNote, "2 source issues") {
		t.Fatal(local.labNote)
	}
	trial := f.trial(t, f.archive)
	if len(trial.labRecovered) != 5 || strings.Contains(trial.labNote, "source issue") {
		t.Fatal(trial.labNote)
	}
	p, e := trial.Load(f.id)
	if e != nil {
		t.Fatal(e)
	}
	if shotText(list(p, "shots")[0], "title") != "View from the pass" || storeHashes(t, trial.path)[filepath.Join(f.id, "project.json")] != f.before[filepath.Join(f.id, "project.json")] {
		t.Fatal("rolled the board back")
	}
	w := workspacePage{store: trial, project: p, shots: list(p, "shots")}
	if r := w.checkFiles(context.Background(), true); r.matched != 5 || len(r.problems) != 0 {
		t.Fatal(r)
	}
	held := storeHashes(t, filepath.Join(filepath.Dir(trial.path), "held"))
	if len(held) != 3 {
		t.Fatalf("%d held copies", len(held))
	}
	h := &workspaceHandler{store: trial, csrf: "lab"}
	body := labPage(t, h, pageURL(f.id, "trial", "", ""), 200)
	if strings.Count(body, "Download copy") != 5 || !strings.Contains(body, "No editorial changes") {
		t.Fatal("wrong recovery summary")
	}
	download := func(id string, n, code int) []byte {
		t.Helper()
		req := httptest.NewRequest("GET", "http://127.0.0.1:4444/download/recovered?project="+id+"&item="+strconv.Itoa(n), nil)
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != code || code == 200 && !strings.HasPrefix(r.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("download %d wanted %d got %d", n, code, r.Code)
		}
		return r.Body.Bytes()
	}
	checkpoint := 0
	for i, file := range trial.labRecovered {
		if file.from == "checkpoint" {
			checkpoint++
		}
		if !bytes.Equal(download(f.id, i, 200), f.original[file.item.Name]) {
			t.Fatal("recovery bytes mismatch")
		}
	}
	if checkpoint != 2 {
		t.Fatal("did not prefer the copied workspace")
	}
	download("other", 0, 404)
	download(f.id, -1, 404)
	download(f.id, 5, 404)
	file := trial.labRecovered[0].item
	wrong := bytes.Clone(f.original[file.Name])
	wrong[5] ^= 1
	if e = os.WriteFile(filepath.Join(trial.path, f.id, file.Name), wrong, 0600); e != nil {
		t.Fatal(e)
	}
	download(f.id, 0, 409)
	if !reflect.DeepEqual(f.before, storeHashes(t, f.root)) || !reflect.DeepEqual(archiveBefore, storeHashes(t, filepath.Dir(f.archive))) {
		t.Fatal("recovery touched original files")
	}
}

func TestRecoveryUnusableArchive(t *testing.T) {
	f := newRecoveryFixture(t)
	other := testStore(t)
	createTestProject(t, other)
	other.Close()
	archive := filepath.Join(t.TempDir(), "other.zip")
	if _, e := createCheckpoint(other.path, archive); e != nil {
		t.Fatal(e)
	}
	bad := filepath.Join(t.TempDir(), "bad.zip")
	if e := os.WriteFile(bad, []byte("incomplete"), 0600); e != nil {
		t.Fatal(e)
	}
	reader, e := openInspection(f.root)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	for _, file := range []string{archive, bad} {
		base := t.TempDir()
		if trial, e := copyProjectTrial(reader, f.id, base, io.Discard, file); e == nil {
			trial.Close()
			t.Fatal("accepted unusable checkpoint")
		}
		if entries, e := os.ReadDir(base); e != nil || len(entries) != 0 {
			t.Fatal("incomplete trial remained")
		}
	}
	if !reflect.DeepEqual(f.before, storeHashes(t, f.root)) {
		t.Fatal("failed recovery changed original")
	}
}

func TestRecoveryRefusesAmbiguousSources(t *testing.T) {
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("hello")))
	r := func(name, sum string, n int) ProjectDocument {
		return ProjectDocument{"path": rawValue(name), "sha256": rawValue(sum), "bytes": rawValue(n)}
	}
	rows := []ProjectDocument{r("media/x", hash, 5), r("media/x", strings.Repeat("f", 64), 5), r("media/unknown", "", 5), r("media/wrong", hash, 6), r("media/../bad", hash, 5), r("media/ok", hash, 5)}
	p := projectSnapshot{document: ProjectDocument{"visual_references": rawValue(rows)}}
	files := map[string]checkpointFile{"other/media/a": {Hash: hash, Size: 5}, "p/exports/a": {Hash: hash, Size: 5}}
	if plan := mediaRecoveryPlan("p", p, files, checkpoint{}, nil); len(plan) != 0 {
		t.Fatal(plan)
	}
	files["p/media/a"] = checkpointFile{Hash: hash, Size: 5}
	if plan := mediaRecoveryPlan("p", p, files, checkpoint{}, nil); len(plan) != 1 || plan[0].name != "p/media/ok" {
		t.Fatal(plan)
	}
}
