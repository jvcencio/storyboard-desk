package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckpointScouts(t *testing.T) {
	s := testStore(t)
	moments := addScoutStills(t, s)
	root := s.path
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	dest := t.TempDir()
	earlier := filepath.Join(dest, "intact.zip")
	c, e := createCheckpoint(root, earlier)
	if e != nil || c.health.scoutMatched != 4 || c.health.issues != 0 {
		t.Fatal(c.health, e)
	}
	// One shortcoming in the source index, one overwritten file and one missing.
	first := filepath.Join(root, shotText(moments[0], "path"))
	data, e := os.ReadFile(first)
	if e != nil {
		t.Fatal(e)
	}
	data[len(data)-1] ^= 1
	if e = os.WriteFile(first, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(filepath.Join(root, shotText(moments[1], "path")), filepath.Join(dest, "held.png")); e != nil {
		t.Fatal(e)
	}
	delete(moments[2], "sha256")
	if e = os.WriteFile(filepath.Join(root, scoutIndex), rawValue(moments), 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, root)
	var out bytes.Buffer
	if e = reportWorkspace(t.Context(), &out, earlier, root); e != nil || !strings.Contains(out.String(), "Scouting library · Contents changed") || !strings.Contains(out.String(), "Missing file") || !strings.Contains(out.String(), "1 without saved checksums") || strings.Contains(out.String(), "Valley studies") {
		t.Fatal(e, out.String())
	}
	damaged := filepath.Join(dest, "later.zip")
	c, e = createCheckpoint(root, damaged)
	if e != nil || c.health.issues != 2 || c.health.scoutUnknown != 1 || c.health.scoutMatched != 1 {
		t.Fatal(c.health, e)
	}
	verified, e := checkArchive(damaged, "")
	if e != nil || !reflect.DeepEqual(c.health, verified.health) || !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal(e, verified.health)
	}
	for _, broken := range [][]byte{[]byte("["), []byte("null"), []byte("[]true"), rawValue([]ProjectDocument{moments[0], moments[0]})} {
		var health checkpointHealth
		health.inspectScouts(broken, map[string]checkpointFile{shotText(moments[0], "path"): {Size: 2, Hash: shotText(moments[0], "sha256")}})
		if health.issues != 1 {
			t.Fatal(health)
		}
	}
}

func TestScoutVerifyAndPromote(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := createTestProject(t, s)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	moments := addScoutStills(t, s)
	first := filepath.Join(s.path, shotText(moments[0], "path"))
	data, e := os.ReadFile(first)
	if e != nil {
		t.Fatal(e)
	}
	data[len(data)-1] ^= 1
	if e = os.WriteFile(first, data, 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	path := pageURL(pid, "scouting", sid, "") + "&check=hashes"
	h := &workspaceHandler{store: s, csrf: "test"}
	if body := labPage(t, h, path, 200); !strings.Contains(body, "3 of 4 files match") || !strings.Contains(body, "Contents changed") || strings.Count(body, "Copy to shot") != 3 {
		t.Fatal("failed check offered promotion")
	}
	if body := labPage(t, h, path+"&q=valley-3", 200); !strings.Contains(body, "1 of 1 files match") || strings.Contains(body, "Contents changed") {
		t.Fatal("verification escaped filters")
	}
	if _, e = s.promoteScout(pid, sid, shotText(moments[0], "id"), documentRevision(p)); e == nil || !strings.Contains(e.Error(), "fingerprint changed") {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("byte mismatch published a new take or altered saved files")
	}
	if _, e = s.promoteScout(pid, sid, shotText(moments[1], "id"), documentRevision(p)); e != nil {
		t.Fatal(e)
	}
}
