package audition

import (
	"reflect"
	"strings"
	"testing"
)

func TestReadSheet(t *testing.T) {
	const name = "+My Song.wav"
	cues := []Cue{{0, "Intro"}, {500, "=1+1"}, {2500, "'+11"}, {3000, "'Verse"}, {4100, "Closing, \"雪\""}}
	file := CSV(name, 5200, 500, cues, []Shot{{0, 5000, "Title,\ncontinued"}}, "")
	got, e := ReadSheet("\ufeff"+file, "CUES.CSV", name, 5200, 0, strings.Repeat("a", 64))
	if e != nil || got.Offset != 500 || got.Count != len(cues) {
		t.Fatal(got, e)
	}
	parsed, e := Parse(got.Text, 5200)
	if e != nil || !reflect.DeepEqual(parsed, cues) {
		t.Fatalf("round trip %v %v", parsed, e)
	}
	raw := "[00:01.25]Verse\n[00:03.200]Chorus"
	got, e = ReadSheet(raw, "timing.lrc", name, 4000, 250, "")
	if e != nil || got.Text != raw || got.Count != 2 || got.Offset != 250 {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"", file[:14], file + "broken,row", strings.Replace(file, "5.200", "5.210", 1), strings.Replace(file, "0.500", "0.345", 1), strings.Replace(file, "Intro", "\"Intro\n2 | extra\"", 1), strings.Replace(file, "My Song", "Another", 1), strings.Repeat("x", MaxSheetBytes+1), "\xff"} {
		if got, e := ReadSheet(bad, "bad.csv", name, 5200, 0, ""); e == nil || got != (TimingSheet{}) {
			t.Fatal("accepted a mismatched or partial CSV", got)
		}
	}
	for _, bad := range []string{" ", "0|First\n0|Other", "6|Too late", "[offset:1]", "1|Title\x00notes"} {
		if _, e := ReadSheet(bad, "test.lrc", name, 5200, 0, ""); e == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAudioFingerprint(t *testing.T) {
	first, second := strings.Repeat("a7", 32), strings.Repeat("4c", 32)
	file := CSV("take.wav", 3500, 0, []Cue{{0, "A"}, {2000, "B"}}, nil, first)
	for _, test := range []struct {
		file, digest string
		ok           bool
	}{
		{file, first, true}, {file, second, false}, {file, "", false},
		{strings.Replace(file, first, second, 1), first, false},
		{strings.Replace(file, first, "", 1), first, false},
		{strings.ReplaceAll(file, first, strings.Repeat("x", 64)), strings.Repeat("x", 64), false},
	} {
		got, e := ReadSheet(test.file, "song.csv", "take.wav", 3500, 0, test.digest)
		if test.ok != (e == nil) || got.MatchedAudio != test.ok {
			t.Fatal(e, got)
		}
	}
}
