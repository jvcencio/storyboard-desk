package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestFootageOptions(t *testing.T) {
	makeTake := func(id string, values ...any) ProjectDocument {
		a := ProjectDocument{"id": rawValue(id), "kind": rawValue("clip"), "duration_seconds": rawValue(5), "path": rawValue("media/" + id + ".mp4")}
		for i := 0; i < len(values); i += 2 {
			a[values[i].(string)] = rawValue(values[i+1])
		}
		return a
	}
	shot := ProjectDocument{"duration": rawValue(3), "selected_clip": rawValue("main"), "assets": rawValue([]ProjectDocument{
		makeTake("missing"), makeTake("ok"), makeTake("short", "in_seconds", 2.4), makeTake("negative", "in_seconds", -1),
		makeTake("placement", "source_ref", map[string]string{"shot_id": "other"}), makeTake("avoid", "editorial_review", map[string]string{"status": "avoid"}),
		makeTake("bin", "binned_at", "yesterday"), makeTake("still", "kind", "keyframe"), makeTake("probe", "probe_error", "unreadable"),
		makeTake("bad", "out_seconds", 6), makeTake("unknown", "duration_seconds", 0), makeTake("badpath", "path", "../a.mp4"),
		makeTake("main", "in_seconds", 3.0, "out_seconds", 4), makeTake("late"),
		makeTake("best", "editorial_review", map[string]string{"status": "candidate"}),
	})}
	var checks []string
	options := footageOptions(measureShot(shot, nil, 0), func(a ProjectDocument) bool {
		checks = append(checks, shotText(a, "id"))
		return shotText(a, "id") != "missing"
	})
	if len(options) != 3 || !reflect.DeepEqual(checks, []string{"main", "best", "missing", "ok"}) || options[0].start != 2 || options[0].end != 5 {
		t.Fatal(checks, options)
	}
	delete(shot, "selected_clip")
	got := footageOptions(measureShot(shot, nil, 0), func(a ProjectDocument) bool {
		return !containsField([]string{"missing", "best", "ok", "late"}, shotText(a, "id"))
	})
	if len(got) != 0 {
		t.Fatal(got)
	}
}

func TestFindFootageStaleAndReadOnly(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	w := workspacePage{project: p, shots: list(p, "shots"), store: s}
	_, e = s.mutate(id, documentRevision(p), func(p ProjectDocument) error { p["title"] = rawValue("Changed"); return nil })
	if e != nil {
		t.Fatal(e)
	}
	if result := w.findFootage(context.Background()); !result.interrupted || len(result.shots) > 0 {
		t.Fatal(result)
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: reader}
	path := pageURL(id, "readiness", "", "Ridge") + "&show=missing"
	if body := labPage(t, h, path, 200); strings.Contains(body, "No matching takes") || !strings.Contains(body, "Find footage for gaps") {
		t.Fatal("expected opt-in scan")
	}
	if body := labPage(t, h, path+"&check=options", 200); !strings.Contains(body, "No matching takes for 2 footage gaps") || strings.Contains(body, `method="post"`) {
		t.Fatal("expected scene scope and read-only results")
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("scan wrote to storage")
	}
}
