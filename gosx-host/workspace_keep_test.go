package main

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestKeepLabProject(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id, rev := shotText(p, "id"), strconv.Itoa(documentRevision(p))
	if _, e = s.Create("Unrelated", "Private", "16:9"); e != nil {
		t.Fatal(e)
	}
	if e = s.writeAux(id, "jobs/pending.json", []byte("job")); e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "test"}
	v := url.Values{"project": {id}, "revision": {rev}, "csrf": {"test"}}
	refuse := func(status int) {
		t.Helper()
		r := workspacePost(h, "/keep-project", v)
		if r.Code != status || r.Header().Get("Content-Disposition") != "" {
			t.Fatal(r.Code)
		}
	}
	s.lab = false
	refuse(404)
	inspect, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer inspect.Close()
	if r := workspacePost(&workspaceHandler{store: inspect, csrf: "test"}, "/keep-project", v); r.Code != 403 {
		t.Fatal(r.Code)
	}
	s.lab = true
	v.Set("csrf", "wrong")
	refuse(403)
	v.Set("csrf", "test")
	v.Set("project", "../outside")
	refuse(409)
	v.Set("project", id)
	v.Set("revision", "0")
	refuse(409)
	v.Set("revision", rev)
	h.labDownloadMu.Lock()
	refuse(409)
	h.labDownloadMu.Unlock()
	r := workspacePost(h, "/keep-project", v)
	if r.Code != 200 || !strings.Contains(r.Header().Get("Content-Disposition"), "storyboard-"+id+"-r"+rev+".zip") {
		t.Fatal(r.Code, r.Header())
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("download scratch left over", files, err)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("lab project changed during download")
	}
	zip := filepath.Join(dir, "one.zip")
	if e = os.WriteFile(zip, r.Body.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := checkArchive(zip, "")
	if e != nil || c.Project != id || len(c.Files) != 7 || c.health.issues != 0 {
		t.Fatal(c, e)
	}
	// A client which disconnects during generation leaves no partial archive.
	inv, e := inventoryProject(inspect, id)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	failed := filepath.Join(dir, "canceled.zip")
	if _, e = saveCheckpointContext(ctx, inspect, inv, failed); e == nil {
		t.Fatal("continued after cancellation")
	}
	if _, e = os.Stat(failed); !os.IsNotExist(e) {
		t.Fatal("partial archive left behind")
	}
	first := list(list(p, "shots")[0], "assets")[0]
	path := filepath.Join(s.path, id, shotText(first, "path"))
	if e = os.Rename(path, path+".missing"); e != nil {
		t.Fatal(e)
	}
	if res := workspacePost(h, "/keep-project", v); res.Code != 200 || !strings.Contains(res.Header().Get("Content-Disposition"), "-needs-review.zip") {
		t.Fatal("download omitted damage warning")
	}
}
