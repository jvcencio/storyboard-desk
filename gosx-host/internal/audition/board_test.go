package audition

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
)

func TestCutGuides(t *testing.T) {
	cues := []Cue{{0, "=Intro"}, {500, "Echo"}, {3125, "雪, dawn"}, {15000, "Finale"}}
	for _, labels := range []bool{false, true} {
		d, err := DraftBoard(18250, 3000, cues, "16:9", labels)
		if err != nil {
			t.Fatal(err)
		}
		data, srt := d.CutGuides()
		rows, err := csv.NewReader(strings.NewReader(data)).ReadAll()
		if err != nil || len(rows) != 5 {
			t.Fatal(err, rows)
		}
		if rows[1][2] != "3.125" || rows[2][2] != "9.062" || rows[4][2] != "18.250" || rows[4][3] != "3.250" {
			t.Fatal(rows)
		}
		if labels && (rows[1][5] != "'=Intro" || !strings.Contains(rows[1][6], "Echo") || rows[2][5] != "雪, dawn") {
			t.Fatal(rows)
		}
		if !labels && strings.Contains(data, "Intro") || strings.Contains(srt, "Intro") || strings.Contains(srt, "雪") {
			t.Fatal(data, srt)
		}
		if !strings.HasSuffix(srt, "00:00:15,000 --> 00:00:18,250\r\nShot 040\r\n\r\n") {
			t.Fatal(srt)
		}
		sheet, e := ReadSheet(srt, "review.srt", "", 18250, 0, "")
		if e != nil || sheet.Count != 4 || !strings.Contains(sheet.Text, "9.062 | Shot 030") {
			t.Fatal(sheet, e)
		}
	}
}

func TestDraftTimings(t *testing.T) {
	cues := []Cue{{0, "First line"}, {1250, "Echo"}, {3625, "Chorus"}, {15000, "Outro"}, {15620, "End"}}
	d, e := DraftBoard(16000, 3000, cues, "9:16", true)
	if e != nil || len(d.Shots) != 3 || d.Shots[0].Title != "First line" || d.Shots[1].Title != "Chorus" || d.Shots[1].Start != 3625 || !strings.Contains(d.Shots[0].Sound, "1.250 s · Echo") || !strings.Contains(d.Shots[2].Sound, "15.620 s · End") {
		t.Fatal(d, e)
	}
	for _, min := range []int64{1000, 3000, 5000} {
		for length := int64(16000); length <= 124000; length += 313 {
			d, e := DraftBoard(length, min, cues, "1:1", false)
			if e != nil {
				t.Fatal(e)
			}
			var elapsed int64
			for _, s := range d.Shots {
				ms := Millis(s.Duration)
				if s.Start != elapsed || ms < min || ms > 10000 || s.Sound != "" {
					t.Fatalf("unexpected shot for %d: %+v", length, s)
				}
				elapsed += ms
			}
			if elapsed != length {
				t.Fatalf("%d ms became %d", length, elapsed)
			}
		}
	}
	d, e = DraftBoard(16000, 1000, cues, "16:9", false)
	raw, err := json.Marshal(d.Template())
	if err != nil || e != nil || !strings.Contains(string(raw), "storyboard-project-v1") || strings.Contains(string(raw), "Chorus") {
		t.Fatal(e, err, string(raw))
	}
	for _, bad := range [][]Cue{nil, {{-1, "x"}}, {{1000, "x"}, {1000, "y"}}, {{20000, "x"}}, {{0, strings.Repeat("a", 12001)}}} {
		if _, e = DraftBoard(19000, 1000, bad, "16:9", true); e == nil {
			t.Fatal("invalid cues accepted")
		}
	}
	if _, e = DraftBoard(6000001, 1000, cues, "16:9", false); e == nil {
		t.Fatal("oversized draft accepted")
	}
}
