package main

import (
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func TestTakeUsesAcrossShotsAndSections(t *testing.T) {
	clip := ProjectDocument{"kind": rawValue("clip"), "take": rawValue(1), "id": rawValue("source"), "keyframe_id": rawValue("starter")}
	starter := ProjectDocument{"kind": rawValue("keyframe"), "id": rawValue("starter")}
	a := ProjectDocument{"id": rawValue("a"), "title": rawValue("Source"), "assets": rawValue([]ProjectDocument{clip, starter}), "selected_clip": clip["id"], "selected_keyframe": starter["id"]}
	placement := ProjectDocument{"id": rawValue("placed"), "take": rawValue(2), "kind": rawValue("clip"), "keyframe_id": starter["id"], "source_ref": rawValue(map[string]string{"shot_id": "a", "asset_id": "source"})}
	b := ProjectDocument{"id": rawValue("b"), "title": rawValue("Destination"), "assets": rawValue([]ProjectDocument{clip, starter, placement}), "selected_clip": placement["id"]}
	row := ProjectDocument{"source_shot": a["id"], "source_asset": clip["id"], "in_seconds": rawValue(.75), "out_seconds": rawValue(1.5)}
	section := ProjectDocument{"id": rawValue("first"), "label": rawValue("Bridge"), "coverage": rawValue([]ProjectDocument{row}), "clips": rawValue([]ProjectDocument{row})}
	w := workspacePage{project: ProjectDocument{"id": rawValue("song"), "music_sections": rawValue([]ProjectDocument{section})}, shot: a, shots: []ProjectDocument{a, b}, view: "library", library: readLibraryQuery(nil)}
	a["approval"] = rawValue(map[string]string{"fingerprint": imageFingerprint(w.project, a)})
	visible := []libraryTake{{a, clip}, {a, starter}, {b, clip}, {b, starter}}
	before := rawValue(w.shots)
	uses := w.linkedUses(visible)
	if len(uses["a:source"]) != 3 || len(uses["a:starter"]) != 1 || len(uses["b:starter"]) != 1 || len(uses["b:source"]) != 0 {
		t.Fatalf("wrong take joins %+v", uses)
	}
	html := gosx.RenderHTML(w.takeCard(clip, uses["a:source"]))
	for _, want := range []string{"Where this take is used (3)", "Placed in 020 · Destination", "Coverage · Bridge", "Rough assembly · Bridge", "0.75–1.50 s", "view=sections", "take-b:placed", "Song sections still reference", "current clip selection"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(w.binImpact(starter, nil), "starter will need approval again") {
		t.Fatal("missing approval warning")
	}
	w.store = &ProjectStore{inspect: true}
	html = gosx.RenderHTML(w.takeCard(clip, w.linkedUses(visible)["a:source"]))
	if !strings.Contains(html, "section=first#section-first") || strings.Contains(html, `method="post"`) || strings.Contains(html, "Take bin") || !strings.Contains(html, "Coverage · Bridge") {
		t.Fatal("inspection exposed editing controls or hid the range")
	}
	w.shot = b
	html = gosx.RenderHTML(w.takeCard(placement, nil))
	if !strings.Contains(html, "Open original clip") || !strings.Contains(html, "take-a:source") {
		t.Fatal("cannot reach the original")
	}
	if !reflect.DeepEqual(before, rawValue(w.shots)) {
		t.Fatal("lookup changed metadata")
	}
}
