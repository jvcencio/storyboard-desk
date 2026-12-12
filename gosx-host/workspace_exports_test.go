package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func releaseFixture(t *testing.T, s *ProjectStore) (ProjectDocument, string) {
	t.Helper()
	p := createTestProject(t, s)
	id := shotText(p, "id")
	form := url.Values{"version": {"River cut 2"}}
	cover, e := labArtwork(1)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct {
		role, name string
		data       []byte
	}{
		{"Picture master", "River final.mp4", productionClip(t, "blue")},
		{"Sound master", "River score.wav", fixtureWAV(3)},
		{"Captions", "River.srt", []byte("1\n00:00:00,000 --> 00:00:01,000\nThe river.\n")},
		{"Thumbnail", "River cover.png", cover},
	} {
		var err error
		p, err = s.importReleaseFile(id, documentRevision(p), v.role, v.name, int64(len(v.data)), bytes.NewReader(v.data))
		if err != nil {
			t.Fatal(err)
		}
		files := list(p, "release_files")
		form.Set(v.role, shotText(files[len(files)-1], "id"))
	}
	p, e = s.saveRelease(id, documentRevision(p), form)
	if e != nil {
		t.Fatal(e)
	}
	rel, e := s.releasePackage(id, shotText(list(p, "release_masters")[0], "id"))
	if e != nil {
		t.Fatal(e)
	}
	return p, rel
}

// Change a member but re-create the ZIP with valid CRCs. Only a comparison
// against the recorded hashes should reject this archive.
func changedRelease(t *testing.T, original, dest string) {
	t.Helper()
	src, e := zip.OpenReader(original)
	if e != nil {
		t.Fatal(e)
	}
	defer src.Close()
	var b bytes.Buffer
	out := zip.NewWriter(&b)
	for _, member := range src.File {
		data, e := fs.ReadFile(&src.Reader, member.Name)
		if e != nil {
			t.Fatal(e)
		}
		if strings.HasSuffix(member.Name, ".srt") {
			data[len(data)-2] ^= 1
		}
		w, e := out.Create(member.Name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	if e = out.Close(); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(dest, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestInspectReleaseIntegrity(t *testing.T) {
	s := testStore(t)
	p, rel := releaseFixture(t, s)
	id := shotText(p, "id")
	root := filepath.Join(s.path, id)
	original := filepath.Join(root, rel)
	broken := "exports/release-changed.zip"
	changedRelease(t, original, filepath.Join(root, broken))
	earlier := time.Now().Add(-time.Hour)
	if err := os.Chtimes(original, earlier, earlier); err != nil {
		t.Fatal(err)
	}
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	h := &workspaceHandler{store: r, csrf: "test"}
	before := storeHashes(t, s.path)
	path := pageURL(id, "exports", "", "")
	view := func(target string) string { return labPage(t, h, path+"&verify_release="+url.QueryEscape(target), 200) }
	page := view("")
	if strings.Contains(page, "<form") || !strings.Contains(page, "River cut 2") || !strings.Contains(page, "River score.wav") || strings.Contains(page, "Verified River") || strings.Index(page, "release-changed.zip") > strings.Index(page, filepath.Base(rel)) {
		t.Fatal("invalid release listing")
	}
	for input, want := range map[string]string{rel: "Verified River cut 2 · 4 files matched", broken: "Captions fingerprint changed", "exports/../project.json": "release ZIP is unavailable"} {
		if !strings.Contains(view(input), want) {
			t.Errorf("expected %q for %q", want, input)
		}
	}
	w := workspacePage{project: p, store: r}
	if report := w.checkFiles(context.Background(), true); report.checked != 4 || report.matched != 4 {
		t.Fatal(report)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("verification wrote files")
	}
	master := list(p, "release_masters")[0]
	attached := list(master, "files")
	damaged := attached[1]
	if e = os.WriteFile(filepath.Join(root, shotText(damaged, "path")), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if report := w.checkFiles(context.Background(), true); len(report.problems) != 1 || !strings.Contains(report.problems[0].Name, "River cut 2 · Sound master · River score.wav") {
		t.Fatal(report)
	}
	if !strings.Contains(view(rel), "Verified River cut 2") {
		t.Fatal("archive should still be intact")
	}
}
