package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func matchingFixture(t *testing.T, s *ProjectStore) ProjectDocument {
	t.Helper()
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	data, e := labArtwork(0)
	if e != nil {
		t.Fatal(e)
	}
	for _, i := range []int{2, 4} {
		sid := shotText(list(p, "shots")[i], "id")
		p, e = s.ImportMedia(id, sid, "keyframe", "Same mountain.png", int64(len(data)), bytes.NewReader(data), documentRevision(p), "", "")
		if e != nil {
			t.Fatal(e)
		}
		if i == 4 {
			a := list(list(p, "shots")[i], "assets")[0]
			p, e = s.Bin(id, sid, shotText(a, "id"), "Alternate framing", false, documentRevision(p))
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	return p
}

func TestVerifiedCopies(t *testing.T) {
	s := testStore(t)
	p := matchingFixture(t, s)
	id := shotText(p, "id")
	shots := list(p, "shots")
	reused := list(shots[0], "assets")[0]
	delete(reused, "bytes")
	shots = append(shots, ProjectDocument{"id": rawValue("placement"), "assets": rawValue([]ProjectDocument{reused})})
	w := workspacePage{store: s, project: p, shots: shots}
	before := storeHashes(t, s.path)
	quick := w.checkFiles(context.Background(), false)
	if quick.copies != nil {
		t.Fatal("quick check claimed verified copies")
	}
	checked := w.checkFiles(context.Background(), true)
	if checked.copies == nil || len(checked.copies.Groups) != 1 || len(checked.copies.Groups[0].Paths) != 3 || len(checked.problems) > 0 {
		t.Fatalf("wrong verified copies: %+v", checked.copies)
	}
	group := checked.copies.Groups[0]
	if !strings.Contains(group.Paths[2].Name, "binned") || !strings.Contains(group.Paths[0].Name, "selected") || !strings.HasPrefix(group.Paths[1].Href, "/?") || group.additional() != 2*uint64(number(list(shots[0], "assets")[0], "bytes")) {
		t.Fatal(group)
	}
	h := &workspaceHandler{store: s, csrf: "check"}
	if body := labPage(t, h, pageURL(id, "readiness", "", "")+"&check=hashes", 200); !strings.Contains(body, "Identical contents · 3 files in 1 group") || !strings.Contains(body, "0 issues") {
		t.Fatal("static check missed copies")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("verified check mutated files")
	}
	f := filepath.Join(s.path, id, group.Paths[2].Path)
	data, e := os.ReadFile(f)
	if e != nil {
		t.Fatal(e)
	}
	data[40] ^= 1
	if e = os.WriteFile(f, data, 0600); e != nil {
		t.Fatal(e)
	}
	report := w.checkFiles(context.Background(), true)
	if len(report.problems) != 1 || report.copies == nil || len(report.copies.Groups[0].Paths) != 2 {
		t.Fatal("corrupt copy counted")
	}
	ctx, stop := context.WithCancel(context.Background())
	interrupted := w.scanFiles(ctx, true, func(n, total int, part float64, label string) {
		if n >= 6 {
			stop()
		}
	})
	if interrupted.copies != nil || interrupted.interrupted == "" {
		t.Fatal("partial results displayed")
	}
}

func TestMatchingPathsBounded(t *testing.T) {
	var tracker verifiedCopies
	for i := 1; i <= 30; i++ {
		for j := range 8 {
			tracker.add(sourceID{path: fmt.Sprintf("media/%d/%d", i, j), checksum: fmt.Sprint(i)}, int64(i), sourceRecord{label: "=title, 雪"})
		}
	}
	report := tracker.report(workspacePage{}, true)
	if len(report.Groups) != 12 || len(report.Groups[0].Paths) != 6 || report.Groups[0].bytes != 30 || !strings.Contains(report.Note, "12 groups") {
		t.Fatal("unbounded or unsorted report")
	}
	rows, e := csv.NewReader(strings.NewReader(report.CSV)).ReadAll()
	if e != nil || len(rows) != 241 || rows[1][1] != "'=title, 雪" || rows[240][2] != "media/1/7" {
		t.Fatal("incomplete export", e, len(rows))
	}
}
