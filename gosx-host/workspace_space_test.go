package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func spaceFixture(t *testing.T, s *ProjectStore) string {
	t.Helper()
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	other, e := s.Create("Smaller project", "Idea", "16:9")
	if e != nil {
		t.Fatal(e)
	}
	for name, n := range map[string]int64{id + "/exports/final.zip": (1 << 30) + 312, id + "/media/source.mp4": 14 << 20, shotText(other, "id") + "/media/shot.webm": 5 << 20, "media/scouting/clip.mp4": 4 << 20, "runtime/ignored": 32 << 20, id + "/jobs/run.bin": 7800} {
		path := filepath.Join(s.path, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if e = errors.Join(f.Truncate(n), f.Close()); e != nil {
			t.Fatal(e)
		}
	}
	return id
}

func TestWorkspaceSpaceInventory(t *testing.T) {
	s := testStore(t)
	s.lab = true
	id := spaceFixture(t, s)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	idx := workspaceIndex{overview: map[string]*projectOverview{}}
	if _, e = reader.workspaceProjects(&idx); e != nil {
		t.Fatal(e)
	}
	all, e := inventoryTree(s.root, workspaceScope)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range []*ProjectStore{s, reader} {
		report := estimateWorkspace(t.Context(), r, idx.overview)
		if report.problem != "" || len(report.projects) != 2 || report.total != all.bytes || report.shared != 7800 || report.scouting != 4<<20 || report.count != len(all.files) || report.projects[0].id != id || report.projects[0].exports != 1<<30+312 {
			t.Fatalf("workspace size: %+v", report)
		}
		counted := report.shared + report.scouting
		for _, row := range report.projects {
			project, err := inventoryProject(reader, row.id)
			if err != nil || row.payload() != project.bytes || row.files != len(project.files) {
				t.Fatal(row, err)
			}
			dir, err := projectDirectory(reader.root, row.id)
			if err != nil {
				t.Fatal(err)
			}
			trial, err := inventoryTree(dir, trialScope)
			dir.Close()
			if err != nil || row.trial != trial.bytes {
				t.Fatal(row, err)
			}
			counted += row.payload()
		}
		if counted != all.bytes {
			t.Fatal(counted, all.bytes)
		}
		h := &workspaceHandler{store: r, csrf: "test"}
		path := "/?view=overview&show=audio"
		if html := labPage(t, h, path, 200); strings.Contains(html, "Full workspace") || !strings.Contains(html, "Estimate copy sizes") {
			t.Fatal("unexpected automatic storage check")
		}
		html := labPage(t, h, path+"&sizes=1", 200)
		if !strings.Contains(html, "1.00 GiB") || !strings.Contains(html, "space-"+id) || strings.Contains(html, "source.mp4") || strings.Contains(html, "final.zip") || strings.Contains(html, "ignored") || r.inspect && strings.Contains(html, `method="post"`) {
			t.Fatal("missing or private information")
		}
	}
	after, e := inventoryTree(s.root, workspaceScope)
	if e != nil || all.compare(after) != nil || reader.owner != nil {
		t.Fatal("scan changed files")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report := estimateWorkspace(ctx, s, idx.overview); report.problem == "" || report.total != 0 || len(report.projects) > 0 {
		t.Fatal("partial result")
	}
	if spaceSize(1<<43) != "8.00 TiB" || spaceSize(1<<34) != "16.00 GiB" || spaceSize(1024) != "1.0 KiB" {
		t.Fatal("size conversion")
	}
}

func TestWorkspaceSpaceIncomplete(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic link privileges")
	}
	s := testStore(t)
	id := shotText(createTestProject(t, s), "id")
	s.lab = true
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(s.path, id, "external")); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, outside)
	body := labPage(t, &workspaceHandler{store: s}, "/?view=overview&sizes=1", 200)
	if !strings.Contains(body, "Could not measure a complete checkpoint") || strings.Contains(body, "Full workspace") || strings.Contains(body, outside) || !reflect.DeepEqual(before, storeHashes(t, outside)) {
		t.Fatal("unsafe entry reported as a complete measurement")
	}
}
