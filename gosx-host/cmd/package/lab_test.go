package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabPackageContainsOnlyIsolatedTools(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Start Storyboard Lab.command", "Storyboard Desk Tools.command", "storyboard-lab", "storyboard-desk-go", "private-project.json"} {
		if e := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); e != nil {
			t.Fatal(e)
		}
	}
	archive := filepath.Join(root, "preview.zip")
	if e := packageLab(root, filepath.Join(root, "storyboard-lab"), archive); e != nil {
		t.Fatal(e)
	}
	r, e := zip.OpenReader(archive)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	want := map[string]string{"Read Me.txt": labGuide, "Start Storyboard Lab.command": "Start Storyboard Lab.command", "Storyboard Desk Tools.command": "Storyboard Desk Tools.command", "build/lab/storyboard-lab": "storyboard-lab"}
	for _, f := range r.File {
		name, ok := strings.CutPrefix(f.Name, "Storyboard Lab/")
		if !ok || want[name] == "" {
			t.Fatalf("unexpected member %q", f.Name)
		}
		if name != "Read Me.txt" && f.Mode().Perm() != 0755 {
			t.Errorf("lost executable mode for %s", name)
		}
		src, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(src)
		src.Close()
		if e != nil || string(data) != want[name] {
			t.Fatalf("wrong contents for %s", name)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Fatal("incomplete package")
	}
}
