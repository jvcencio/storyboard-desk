package audition

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestManualPairs(t *testing.T) {
	a := []Cue{{100, "Chorus"}, {6400, "Chorus"}, {7000, "Exit"}, {9000, "End"}}
	b := []Cue{{900, "Hook"}, {7800, "Chorus"}, {8000, "Exit"}, {8100, "Fade"}}
	r := Compare(a, b, nil)
	if len(r.Pairs) != 1 || len(r.FreeA) != 3 || len(r.FreeB) != 3 || r.FreeB[0] != b[0] {
		t.Fatal(r)
	}
	chosen := []CuePair{{a[1], b[0]}, {a[1], b[1]}, {a[0], b[0]}, {a[2], b[3]}, {a[3], b[2]}, {Cue{160, "Chorus"}, b[1]}, {a[0], b[1]}}
	r = Compare(a, b, chosen)
	if len(r.Manual) != 2 || len(r.Pairs) != 3 || r.Pairs[0] != chosen[6] || r.Pairs[1] != chosen[0] || len(r.FreeA) != 1 || r.FreeA[0] != a[3] || len(r.FreeB) != 1 || r.FreeB[0] != b[3] {
		t.Fatal(r)
	}
	r = Compare(a, b, chosen[:1])
	if len(r.Pairs) != 2 || !r.Manual[chosen[0]] || r.Pairs[0].Delta(0, 0) != -5500 || len(r.FreeA) != 2 || len(r.FreeB) != 2 {
		t.Fatal(r)
	}
}

func TestAlternateMixAlignment(t *testing.T) {
	a := []Cue{{0, "Verse"}, {6000, "Chorus"}, {9000, "Hook"}, {12000, "Hook"}, {15000, "Last chord"}, {16000, "High"}}
	b := []Cue{{0, "Intro"}, {1500, "verse"}, {7500, "CHORUS"}, {14000, "Hook"}, {15100, "High"}, {15500, "High"}, {16625, " Last  chord "}}
	matches := MatchCues(a, b)
	if len(matches) != 3 || matches[1].A.Label != "Chorus" || matches[2].B.At != 16625 {
		t.Fatal(matches)
	}
	if x, y := matches[1].Align(0, 0, false); x != -1500 || y != 0 {
		t.Fatal("unreachable start", x, y)
	}
	for i := int64(0); i < 8000; i += 137 {
		for j := int64(0); j < 8000; j += 203 {
			for _, moveB := range []bool{true, false} {
				x, y := matches[1].Align(i, j, moveB)
				if moveB && i != x || !moveB && j != y || matches[1].Delta(x, y) != 0 || matches[2].Delta(x, y) != 125 {
					t.Fatalf("%d %d: %d %d", i, j, x, y)
				}
			}
		}
	}
	matches[0].A.Label = "=bad"
	raw := ComparisonCSV("+mix", "other", 0, 1500, matches, []Shot{{0, 6000, "First"}, {6000, 12000, "Second"}})
	rows, e := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if e != nil || len(rows) != 4 || rows[1][0] != "'=bad" || rows[1][2] != "'+mix" || rows[2][10] != "0.000" || rows[3][10] != "0.125" || !strings.HasPrefix(rows[2][11], "020 ·") || rows[3][12] != "After picture" {
		t.Fatal(rows, e)
	}
}
