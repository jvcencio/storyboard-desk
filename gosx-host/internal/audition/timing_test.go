package audition

import (
	"encoding/csv"
	"reflect"
	"strings"
	"testing"
)

func TestCutsAndOffsets(t *testing.T) {
	shots := []Shot{{0, 3000, "A"}, {3000, 5100, "=formula"}, {5100, 7700, "Last"}}
	for ms, want := range map[int64]int{-1: -1, 0: 0, 2999: 0, 3000: 1, 5099: 1, 5100: 2, 7700: 3, 9000: 3} {
		if got := Locate(shots, ms); got != want {
			t.Errorf("at %d got %d want %d", ms, got, want)
		}
	}
	cues, e := Parse("\ufeff0 | Intro\r\n[00:03.25]Chorus\r\n\n 0:05.349\t =unsafe, \"new\" \n 8|End", 9000)
	if e != nil || !reflect.DeepEqual(cues, []Cue{{0, "Intro"}, {3250, "Chorus"}, {5349, "=unsafe, \"new\""}, {8000, "End"}}) {
		t.Fatal(e, cues)
	}
	rows, e := csv.NewReader(strings.NewReader(CSV("+song", 9000, 250, cues, shots, ""))).ReadAll()
	if e != nil || len(rows) != 5 {
		t.Fatal(e, rows)
	}
	if rows[1][8] != "Before picture" || rows[2][5] != "20" || rows[2][7] != "0.000" || rows[3][7] != "2.099" || rows[4][8] != "After picture" || rows[3][0] != "'+song" || rows[3][6] != "'=formula" || rows[3][3] != "'=unsafe, \"new\"" {
		t.Fatal(rows)
	}
	if got := Position(shots, 3250); got != "020 · =formula +0.250 s" {
		t.Fatal(got)
	}
	if Millis(3.2499999999) != 3250 {
		t.Fatal("rounding")
	}
}
func TestRetimePreservesLabelsAndOrder(t *testing.T) {
	raw := "\ufeff  [00:01.00]雪  \r\n\r\n 3.5 \tSecond | part\n 73   |  End"
	for _, tc := range []struct {
		old, new  int64
		was, want string
	}{
		{1000, 1510, "[00:01.00]", "[00:01.510]"},
		{3500, 62050, "3.5", "62.050"},
		{73000, 74000, "73", "74.000"},
	} {
		got, e := Retime(raw, tc.old, tc.new, 78000)
		if e != nil || got != strings.Replace(raw, tc.was, tc.want, 1) {
			t.Fatalf("%q %v", got, e)
		}
	}
	for _, pair := range [][2]int64{{1000, 3500}, {3500, 510}, {73000, 78000}, {42, 1000}, {1000, -1}} {
		if got, e := Retime(raw, pair[0], pair[1], 78000); e == nil || got != raw {
			t.Fatal(pair, got)
		}
	}
}

func TestShiftCuesPreservesLabelsAndOrder(t *testing.T) {
	raw := "\ufeff  [00:01.00]雪  \r\n\r\n 3.5 \tSecond | part\n 73   |  End"
	for scope, want := range map[string]string{
		"all":  "\ufeff  [00:00.000]雪  \r\n\r\n 2.500 \tSecond | part\n 72.000   |  End",
		"rest": "\ufeff  [00:01.00]雪  \r\n\r\n 2.500 \tSecond | part\n 72.000   |  End",
	} {
		if got, e := ShiftCues(raw, 3500, 2500, 78000, scope); e != nil || got != want {
			t.Fatal(scope, got, e)
		}
	}
	for _, tc := range []struct {
		scope string
		to    int64
	}{{"all", 2499}, {"rest", 1000}, {"rest", 8500}, {"bad", 3500}, {"all", 78000}} {
		if got, e := ShiftCues(raw, 3500, tc.to, 78000, tc.scope); e == nil || got != raw {
			t.Fatal(tc, e, got)
		}
	}
}

func TestMarkPreservesDraft(t *testing.T) {
	raw := "\ufeff[00:01.50]Verse\n\n3 | Chorus"
	for at, want := range map[int64]string{
		0:    "\ufeff0.000 | Marker\n[00:01.50]Verse\n\n3 | Chorus",
		1600: "\ufeff[00:01.50]Verse\n\n1.600 | Marker\n3 | Chorus",
		3600: raw + "\n3.600 | Marker",
	} {
		got, e := Mark(raw, at, 4000)
		if e != nil || got != want {
			t.Fatal(got, e)
		}
	}
	for _, draft := range []string{raw, "no timestamp"} {
		if got, e := Mark(draft, 1500, 4000); e == nil || got != draft {
			t.Fatal(got, e)
		}
	}
}

func TestRejectUnreliableTimings(t *testing.T) {
	for _, bad := range []string{"3 | ", "4.3211|Hi", "-0.1|A", "1:60|A", "1e3|B", "NaN|X", "Inf|X", "0|A\n0|A", "7|A\n6|B", "[00:01][00:02]X", "16.0 | End", "[offset:100]", "99:999999999999999999|A", strings.Repeat("a", 128*1024+1)} {
		if c, e := Parse(bad, 16000); e == nil || c != nil {
			t.Errorf("accepted %q", bad[:min(50, len(bad))])
		}
	}
	if _, e := Parse("1|Ok\n\n0.95 | Wrong", 16000); e == nil || !strings.Contains(e.Error(), "Line 3") {
		t.Fatal(e)
	}
}
