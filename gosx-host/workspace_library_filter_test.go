package main

import (
	"strings"
	"testing"
)

func TestLibraryFilterRows(t *testing.T) {
	p := ProjectDocument{"id": rawValue("study")}
	one := ProjectDocument{"id": rawValue("one"), "scene": rawValue("Dawn"), "title": rawValue("Ridge"), "selected_keyframe": rawValue("kf"), "selected_clip": rawValue("good"),
		"assets": []byte(`[{"id":"good","kind":"clip","take":2,"editorial_review":{"status":"candidate","setup":"wide","phase":"final","note":"use wheat #gold"},"original_name":"Château.mp4","prompt_snapshot":{"extra":1}},
			{"id":"kf","kind":"keyframe"},{"id":"bad","kind":"clip","editorial_review":{"status":"avoid"}},
			{"id":"gone","kind":"clip","binned_at":"yesterday","editorial_review":{"status":"candidate"}},{"id":"copy","kind":"clip","source_ref":{"shot_id":"one"}}]`)}
	one["approval"] = rawValue(ProjectDocument{"fingerprint": rawValue(imageFingerprint(p, one))})
	two := ProjectDocument{"id": rawValue("two"), "title": rawValue("Crossing"), "scene": rawValue("River"), "selected_keyframe": rawValue("study"),
		"assets": []byte(`[{"id":"new","kind":"clip"},{"id":"study","kind":"keyframe"},{"id":"blank","kind":"clip","editorial_review":{}},{"id":"next","kind":"clip","editorial_review":{"status":"pending"}},{"id":"last","kind":"clip"}]`)}
	three := ProjectDocument{"id": rawValue("three"), "title": rawValue("Legacy"), "scene": rawValue("Dawn"), "assets": []byte(`[{"id":"old","id":"sk","kind":"sketch","original_name":23}]`)}
	w := workspacePage{project: p, shots: []ProjectDocument{one, two, three}, shot: one}
	for _, test := range []struct{ state, scope, kind, search, want string }{
		{"All takes", "", "", "", "copy gone bad kf good last next blank study new sk"},
		{"Selected", "", "", "", "kf good study"},
		{"Candidates", "", "", "", "good"},
		{"Avoid", "", "", "", "bad"},
		{"Pending review", "", "", "", "last next blank new"},
		{"Approved", "", "", "", "kf"},
		{"Needs approval", "", "", "", "study"},
		{"Binned", "", "", "", "gone"},
		{"", "", "keyframe", "", "kf study"},
		{"All takes", "This scene", "", "", "copy gone bad kf good sk"},
		{"", "This shot", "", "#020", ""},
		{"", "", "", "#020", "last next blank study new"},
		{"", "", "", "#0", ""},
		{"", "", "", "#10  take 2", "good"},
		{"", "", "", "#030", "sk"},
		{"", "", "", "#gold", "good"},
		{"", "", "", "CHÂTEAU", "good"},
		{"", "", "", "wide final", "good"},
		{"", "", "", "RIVER", "last next blank study new"},
		{"", "", "", "legacy", "sk"},
		{"", "", "", "Ridge · clip 2", "good"},
	} {
		w.library = libraryQuery{origin: "one", scope: test.scope, state: test.state, kind: test.kind, search: test.search, page: 70}
		rows, page, total := w.libraryRows()
		var got []string
		for _, row := range rows {
			id := shotText(row.asset, "id")
			if id == "good" && number(object(row.asset, "prompt_snapshot"), "extra") != 1 {
				t.Fatal("lost full take data")
			}
			got = append(got, id)
		}
		if strings.Join(got, " ") != test.want || page != 1 || total != len(got) {
			t.Errorf("%+v got %q page %d count %d", test, got, page, total)
		}
	}
}
