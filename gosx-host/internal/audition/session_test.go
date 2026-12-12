package audition

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func sampleSession() Session {
	return Session{
		A:      TakeState{"One.wav", strings.Repeat("1", 64), 19000, 0, "[00:02.000]Chorus\n6 | Chorus\n12 | Last chord"},
		B:      TakeState{"Two.mp3", strings.Repeat("2", 64), 20800, 1500, "3.5 | Hook\n7.5 | Hook\n13.5 | Last chord"},
		Manual: []CuePair{{Cue{6000, "Chorus"}, Cue{7500, "Hook"}}, {Cue{2000, "Chorus"}, Cue{3500, "Hook"}}},
	}
}

func TestSessionRoundTrip(t *testing.T) {
	s := sampleSession()
	raw, err := s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := DecodeSession(raw)
	if err != nil || !reflect.DeepEqual(reopened, s) {
		t.Fatal(reopened, err)
	}
	renamed := s.B
	renamed.Name = "New name.mp3"
	if reopened.Match(s.A, renamed) != nil || reopened.Match(s.B, s.A) == nil {
		t.Fatal("match did not use audio identity")
	}
	for _, change := range []func(*TakeState){
		func(t *TakeState) { t.Duration++ }, func(t *TakeState) { t.SHA256 = "" }, func(t *TakeState) { t.SHA256 = strings.Repeat("3", 64) },
	} {
		b := s.B
		change(&b)
		if reopened.Match(s.A, b) == nil {
			t.Fatal("accepted a different source")
		}
	}
	blank := Session{A: s.A, B: s.B}
	blank.B.Timings = ""
	if data, e := blank.Encode(); e != nil {
		t.Fatal(e)
	} else if _, e = DecodeSession(data); e != nil {
		t.Fatal(e)
	}
}

func TestInvalidSessions(t *testing.T) {
	s := sampleSession()
	raw, _ := s.Encode()
	for _, change := range [][2]string{{sessionKind, "bad"}, {"6000", "9999"}, {"6000", "2000"}, {"6000", "12000"}, {"1500", "30000"}, {"One.wav", "/tmp/file.wav"}, {"7.5 | Hook", "-1 | Hook"}, {"duration_ms", "unsupported"}, {"timings", "name"}, {"1500", "null"}, {"picture_start_ms", "duration_ms"}, {"7500", "7500, 3"}} {
		bad := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if _, e := DecodeSession(bad); e == nil {
			t.Errorf("accepted %v", change)
		}
	}
	for _, bad := range [][]byte{nil, bytes.Repeat([]byte{'a'}, MaxSheetBytes+1), append(raw, '{', '}'), {0xff, 0}} {
		if _, e := DecodeSession(bad); e == nil {
			t.Fatal("bad size or encoding accepted")
		}
	}
	s.Manual = append(s.Manual, s.Manual[0])
	if _, e := s.Encode(); e == nil {
		t.Fatal("duplicate manual links")
	}
}
