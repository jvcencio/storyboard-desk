package audition

import (
	"reflect"
	"strings"
	"testing"
)

func TestCaptionTimeBases(t *testing.T) {
	cues := []Cue{{0, "Intro"}, {1500, "Verse & response"}, {7500, "Chorus"}, {7650, "Echo"}, {9600, "Return"}, {10500, "Closing"}}
	d, e := DraftCaptions(cues, 12000, 1500, 9000, 4000)
	if e != nil || d.Count != 4 || d.Skipped != 2 || d.Brief != 1 || !strings.HasPrefix(d.VTT, "WEBVTT\n\n00:00:00.000 --> 00:00:04.000\nVerse &amp; response") || !strings.Contains(d.SRT, "00:00:06,000 --> 00:00:06,150") || !strings.Contains(d.SRT, "00:00:08,100 --> 00:00:09,000") || strings.Contains(d.SRT, "Closing") {
		t.Fatal(d, e)
	}
	for f, text := range map[string]string{"clip.srt": d.SRT, "clip.vtt": d.VTT} {
		sheet, e := ReadSheet(text, f, "picture.wav", 9000, 0, "")
		if e != nil {
			t.Fatal(f, e)
		}
		got, e := Parse(sheet.Text, 9000)
		if e != nil || !reflect.DeepEqual(got, []Cue{{0, "Verse & response"}, {6000, "Chorus"}, {6150, "Echo"}, {8100, "Return"}}) {
			t.Fatal(f, got, e)
		}
	}
	for _, f := range []string{"<b>note</b>", "time --> time", "line\rbreak", "{\\pos(12,18)}words", "  "} {
		if result, e := DraftCaptions([]Cue{{500, f}}, 2000, 0, 2000, 4000); e == nil || result.SRT != "" || result.VTT != "" {
			t.Fatal(f, result, e)
		}
	}
	if _, e := DraftCaptions(cues, 12000, 1600, 5000, 2000); e == nil {
		t.Fatal("empty export")
	}
	if _, e := DraftCaptions(cues, 10000, 0, 10000, 2000); e == nil {
		t.Fatal("invalid cue after duration")
	}
}

func TestCaptionBoundaries(t *testing.T) {
	cues := []Cue{{0, "Intro"}, {1499, "First"}, {1500, "Second"}, {4999, "Last"}}
	for start := int64(0); start < 5000; start += 37 {
		for length := int64(100); length < 5500; length += 463 {
			result, e := DraftCaptions(cues, 5000, start, length, 2000)
			var want []Cue
			for _, c := range cues {
				if c.At >= start && c.At < start+length {
					want = append(want, Cue{c.At - start, c.Label})
				}
			}
			if len(want) == 0 {
				if e == nil {
					t.Fatal("expected no captions")
				}
				continue
			}
			if e != nil {
				t.Fatal(start, length, e)
			}
			text, e := readSubtitles(result.SRT, false, min(5000-start, length))
			if e != nil {
				t.Fatal(start, length, e)
			}
			got, e := Parse(text, min(5000-start, length))
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(start, length, got, want, e)
			}
		}
	}
}
