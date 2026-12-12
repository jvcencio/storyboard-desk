package main

import (
	"encoding/csv"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
	"m31labs.dev/gosx/desktop"
)

func TestReadinessSceneCSV(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	pid := shotText(p, "id")
	shot := list(p, "shots")[2]
	p, e = s.UpdateShot(pid, shotText(shot, "id"), documentRevision(p), ProjectDocument{"title": rawValue("=SUM(1,2) 雪")})
	if e != nil {
		t.Fatal(e)
	}
	rev := strconv.Itoa(documentRevision(p))
	v := url.Values{"project": {pid}, "revision": {rev}, "scene": {"Valley"}, "show": {"starter"}}
	active := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader, csrf: "test"}
	path := pageURL(pid, "readiness", "", "Valley")
	html := labPage(t, h, path+"&show=starter", 200)
	if !strings.Contains(html, "Download 1 shot · CSV") || strings.Contains(html, "First light") || strings.Contains(html, "SUM(1,2)") || !strings.Contains(html, "Long shadows") {
		t.Fatal("scene and status filter diverged")
	}
	export := func(code int) string { return labPage(t, h, "/download/readiness?"+v.Encode(), code) }
	data := export(200)
	parse := func(text string) [][]string {
		t.Helper()
		rows, e := csv.NewReader(strings.NewReader(text)).ReadAll()
		if e != nil {
			t.Fatal(e)
		}
		return rows
	}
	rows := parse(data)
	if len(rows) != 2 || rows[1][2] != "040" || rows[1][5] != "Long shadows" || rows[1][6] != "9.000" || rows[1][8] != "Review needed" {
		t.Fatalf("wrong shot list %v", rows)
	}
	v.Set("show", "missing")
	rows = parse(export(200))
	if len(rows) != 3 || rows[1][5] != "'=SUM(1,2) 雪" || rows[1][6] != "6.000" || rows[1][10] != "No clip" {
		t.Fatalf("escaping or scene timing %v", rows)
	}
	for _, name := range []string{" -name", "+1", "@name", "\t=1", "\ufeff=1"} {
		if !strings.HasPrefix(sheet.Text(name), "'") {
			t.Fatalf("unescaped field %q", name)
		}
	}
	v.Set("show", "invalid-filter")
	export(400)
	v.Set("show", "starter")
	v.Set("revision", "0")
	export(409)
	v.Set("revision", rev)
	destination := filepath.Join(t.TempDir(), "Valley.csv")
	native := &workspaceHandler{store: s, csrf: "test", saveFile: func(opt desktop.SaveFileOptions) (string, error) {
		if opt.DefaultExt != "csv" || !strings.HasSuffix(opt.InitialFilename, ".csv") {
			t.Fatal("CSV extension missing")
		}
		return destination, nil
	}}
	v.Set("kind", "readiness")
	v.Set("csrf", "test")
	if r := workspacePost(native, "/download", v); r.Code != 204 {
		t.Fatalf("native save returned %d", r.Code)
	}
	bytes, e := os.ReadFile(destination)
	if e != nil || string(bytes) != data {
		t.Fatalf("native file differs from inspector %v", e)
	}
	if !reflect.DeepEqual(active, storeHashes(t, s.path)) {
		t.Fatal("download wrote to the project store")
	}
}
