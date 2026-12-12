package audition

import (
	"reflect"
	"strings"
	"testing"
)

func TestImportPhraseStarts(t *testing.T) {
	want := []Cue{{1250, "First words"}, {3000, "返事"}, {6700, "First words"}}
	for name, text := range map[string]string{
		"song.SRT": "\ufeff1\r\n00:00:01,250 --> 00:00:03,000\r\nFirst\r\nwords\r\n\r\n2\r\n00:00:03,000 --> 00:00:05,100\r\n返事\r\n\r\n3\r\n00:00:06,700 --> 00:00:09,000\r\nFirst words\r\n",
		"song.vtt": "WEBVTT\n\n00:01.250 --> 00:02.900\nFirst words\n\n00:03.000 --> 00:00:05.000\n返事\n\n00:00:06.700 --> 00:09.000\nFirst words",
		"song.LRC": "[ti:Example]\n[ar:Name]\n[offset:0]\n[00:01.25][00:06.70]First words\n[00:03.0]返事",
	} {
		result, e := ReadSheet(text, name, "example.wav", 9000, 750, "")
		if e != nil || result.Offset != 750 || result.MatchedAudio || result.Count != len(want) || result.Note == "" {
			t.Fatal(name, result, e)
		}
		got, e := Parse(result.Text, 9000)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(name, got, e)
		}
		after, e := Retime(result.Text, 3000, 3125, 9000)
		if e != nil || !strings.Contains(after, "3.125 | 返事") {
			t.Fatal(name, e, after)
		}
	}
}
func TestRejectIncompleteTimedText(t *testing.T) {
	for _, tc := range []struct{ file, data string }{
		{"a.srt", "1\n00:00:01,000 --> 00:00:00,010\nWords"},
		{"a.srt", "1\n00:00:01,000 --> 00:00:02,000\nWords\n2\n00:00:03,000 --> 00:00:04,000\nMore"},
		{"a.srt", "00:00:01,000 --> 00:00:02,000\n<i>Markup</i>"},
		{"a.srt", "00:00:03,000 --> 00:00:04,000\nA\n\n00:00:03,000 --> 00:00:04,500\nB"},
		{"a.srt", "00:00:60,000 --> 00:01:01,000\nA"},
		{"a.srt", "00:00:01,000 --> 00:00:02,000\n\n2"},
		{"a.vtt", "00:01.000 --> 00:02.000\nA"},
		{"a.vtt", "WEBVTT\n\n00:01.000 --> 00:02.000 position:50%\nA"},
		{"a.vtt", "WEBVTT\n\n00:01.000 --> 00:02.000\nA\n\n2"},
		{"a.vtt", "WEBVTT\n\n00:01.000 --> 00:06.001\nA"},
		{"a.lrc", "[offset:+200]\n[00:01]Verse"},
		{"a.lrc", "[hi:asdf]\n[00:02]Next"},
		{"a.lrc", "[00:01][00:01]Duplicate"},
		{"a.lrc", "[00:01][00:02]" + strings.Repeat("x", 66000)},
		{"a.lrc", strings.Repeat("[00:01]", 501) + "Chorus"},
	} {
		if got, e := ReadSheet(tc.data, tc.file, "example", 6000, 0, ""); e == nil || got != (TimingSheet{}) {
			t.Fatalf("accepted %s: %.100q", tc.file, tc.data)
		}
	}
}
func TestSubtitleHour(t *testing.T) {
	got, e := ReadSheet("1\n01:30:05,045 --> 01:30:06,125\nOver an hour", "long.srt", "long", 5406125, 5000, "")
	if e != nil || got.Text != "5405.045 | Over an hour" {
		t.Fatal(got, e)
	}
}
