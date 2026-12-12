package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestSectionSourceLookupPreservesRecords(t *testing.T) {
	large := strings.Repeat("霞 { ] , \"id\" : ", 5000)
	for _, n := range []int{0, 1, 2, 12, 48} {
		var rows []ProjectDocument
		for i := range n {
			a := ProjectDocument{"id": rawValue(fmt.Sprintf("take %d", i)), "kind": rawValue("clip"), "duration_seconds": rawValue(i + 1), "unfamiliar": rawValue([]any{nil, i, 0.234, true})}
			if i == 1 {
				a["prompt_snapshot"] = rawValue(large)
			}
			rows = append(rows, a)
		}
		indented, e := json.MarshalIndent(rows, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		for _, raw := range [][]byte{rawValue(rows), indented} {
			s := ProjectDocument{"id": rawValue("shot"), "assets": raw}
			idx := indexSectionMedia([]ProjectDocument{s})
			expected := list(s, "assets")
			for i := len(expected) - 1; i >= 0; i-- {
				k := [2]string{"shot", shotText(expected[i], "id")}
				for range 2 {
					if !reflect.DeepEqual(idx.assets(k), expected[i]) {
						t.Fatalf("lost original fields for %v", k)
					}
				}
			}
			if idx.assets([2]string{"shot", "absent"}) != nil || idx.assets([2]string{"absent", "take 1"}) != nil {
				t.Fatal("unrelated take returned")
			}
		}
	}
	// Irregular older JSON must follow the same semantics as the detail
	// reader, including the last occurrence of a duplicate ID.
	raw := fmt.Sprintf(`[{"id":"old","id":"new","opaque":%s},{"id":"tail","n":1},{"id":"tail","n":2}]`, rawValue(large))
	shot := ProjectDocument{"id": rawValue("s"), "assets": json.RawMessage(raw)}
	idx := indexSectionMedia([]ProjectDocument{shot})
	if idx.assets([2]string{"s", "old"}) != nil || shotText(idx.assets([2]string{"s", "new"}), "opaque") != large || number(idx.assets([2]string{"s", "tail"}), "n") != 2 {
		t.Fatal("legacy selection changed")
	}
}

func TestSectionSourceLookupFollowsPlacements(t *testing.T) {
	var shots []ProjectDocument
	for i := range 4 {
		a := ProjectDocument{"kind": rawValue("clip"), "id": rawValue("a"), "prompt_snapshot": rawValue(strings.Repeat("x", 8192))}
		if i == 3 {
			a["sha256"] = rawValue("original")
			a["duration_seconds"] = rawValue(2.125)
		} else {
			a["source_ref"] = rawValue(map[string]string{"shot_id": fmt.Sprint(i + 1), "asset_id": "a"})
		}
		shots = append(shots, ProjectDocument{"id": rawValue(fmt.Sprint(i)), "assets": rawValue([]ProjectDocument{a})})
	}
	idx := indexSectionMedia(shots)
	row := ProjectDocument{"source_shot": rawValue("0"), "source_asset": rawValue("a"), "source_sha256": rawValue("original"), "out_seconds": rawValue(2.125)}
	if source, msg := rangeSource(row, idx.assets); msg != "" || number(source, "duration_seconds") != 2.125 {
		t.Fatal("placement lost its source", msg)
	}
	row["out_seconds"] = rawValue(2.126)
	if _, msg := rangeSource(row, idx.assets); msg != "Check source range" {
		t.Fatal("ignored range check")
	}
}
