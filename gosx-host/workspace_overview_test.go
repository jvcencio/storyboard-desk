package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func overviewFixture(t *testing.T, s *ProjectStore) string {
	p := activityFixture(t, s)
	for i, title := range []string{"A new refrain", "The station at dusk"} {
		a, err := s.Create(title, "Private idea", "16:9")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.mutate(shotText(a, "id"), 1, func(p ProjectDocument) error {
			shots := list(p, "shots")
			shot := shots[0]
			duration := 8
			if i == 0 {
				duration = 1
				p["music_video"] = rawValue(true)
				shot["direction_review"] = rawValue(ProjectDocument{"current_basis": rawValue("stale")})
			}
			asset := ProjectDocument{"id": rawValue("123abcdefabc"), "kind": rawValue("clip"), "duration_seconds": rawValue(duration)}
			shot["assets"] = rawValue([]ProjectDocument{asset})
			shot["selected_clip"] = asset["id"]
			p["shots"] = rawValue(shots)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return shotText(p, "id")
}

func TestWorkspaceOverviewReadOnly(t *testing.T) {
	s := testStore(t)
	id := overviewFixture(t, s)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	path := "/?view=overview"
	labPage(t, &workspaceHandler{store: s}, path, 404)
	h := &workspaceHandler{store: r}
	before := storeHashes(t, s.path)
	body := labPage(t, h, path, 200)
	for _, v := range []string{"Review 3 open items", "2 missing clips", "1 short clip", "1 outdated direction review", "1 of 1 shots covered", "Music video · No master", "1 generation request", "1 cut finding", "1 planning task"} {
		if !strings.Contains(body, v) {
			t.Errorf("missing %s", v)
		}
	}
	for _, v := range []string{"Private idea", "Private generation", "Private draft", "Hold the reflection", "<video", "<audio", "method=\"post\""} {
		if strings.Contains(body, v) {
			t.Errorf("leaked %s", v)
		}
	}
	for _, f := range []struct {
		key string
		n   int
	}{{"activity", 1}, {"footage", 2}, {"covered", 1}, {"direction", 1}, {"starter", 1}} {
		body = labPage(t, h, path+"&show="+f.key, 200)
		if n := strings.Count(body, "class=\"overview-row\""); n != f.n {
			t.Errorf("filter %s gave %d rows", f.key, n)
		}
	}
	if r.cloud != nil || r.planner != nil || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("inspecting opened a service or changed files")
	}
	if _, e = s.UpdateProject(id, 2, ProjectDocument{"title": rawValue("River at sunset")}); e != nil {
		t.Fatal(e)
	}
	if body = labPage(t, h, path, 200); !strings.Contains(body, "River at sunset") || !strings.Contains(body, "Revision 3") {
		t.Fatal("cached old overview")
	}
	if e = os.WriteFile(filepath.Join(s.path, "cloud", "jobs", "aabbccddeeff.json"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(s.path, id, "project.json"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	before = storeHashes(t, s.path)
	body = labPage(t, h, path, 200)
	if !strings.Contains(body, "Generation status unavailable") || !strings.Contains(body, "Unavailable projects (1)") || strings.Count(body, "class=\"overview-row\"") != 2 || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("overview hid errors or wrote to the workspace")
	}
}
