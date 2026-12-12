package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestImportFingerprintScope(t *testing.T) {
	s := testStore(t)
	p := versionFixture(t, s, matchingFixture(t, s))
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "check"}
	key := sourceKey(list(list(p, "shots")[0], "assets")[0])
	v := url.Values{"csrf": {"check"}, "project": {id}, "revision": {strconv.Itoa(documentRevision(p))}, "sha256": {key.checksum}}
	ask := func(code int) importMatches {
		t.Helper()
		r := workspacePost(h, "/match-import", v)
		if r.Code != code {
			t.Fatal(r.Code, code, r.Body.String())
		}
		var m importMatches
		if code == 200 && (json.Unmarshal(r.Body.Bytes(), &m) != nil || strings.Contains(r.Body.String(), s.path)) {
			t.Fatal(r.Body.String())
		}
		return m
	}
	before := storeHashes(t, s.path)
	m := ask(200)
	if len(m.Items) != 3 || !strings.Contains(m.Items[2].Label, "binned") || !strings.HasPrefix(m.Items[0].Href, "/?") || m.Items[1].Status != "Verified identical file" {
		t.Fatal(m)
	}
	v.Set("sha256", shotText(object(p, "soundtrack"), "sha256"))
	if m = ask(200); len(m.Items) != 1 || !strings.Contains(m.Items[0].Status, "current WAV") {
		t.Fatal(m)
	}
	v.Set("sha256", "bad")
	ask(400)
	v.Set("sha256", key.checksum)
	v.Set("csrf", "bad")
	ask(403)
	v.Set("csrf", "check")
	s.lab = false
	ask(404)
	s.lab = true
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("check changed files")
	}
	if err := os.WriteFile(filepath.Join(s.path, id, key.path), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if m = ask(200); !strings.Contains(m.Items[0].Status, "Size changed") {
		t.Fatal(m)
	}
	other := createTestProject(t, s)
	v.Set("project", shotText(other, "id"))
	ask(409)
	v.Set("revision", strconv.Itoa(documentRevision(other)))
	if m = ask(200); len(m.Items) != 0 {
		t.Fatal("crossed project boundary", m)
	}
}
