package audition

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// A portable audition contains no file paths, audio or project snapshots.
// Names are hints. The actual audio bytes must match in the chosen slots.
type TakeState struct {
	Name, SHA256    string
	Duration, Start int64
	Timings         string
}

type Session struct {
	A, B   TakeState
	Manual []CuePair
}

type sessionFile struct {
	Kind  string
	A, B  TakeState
	Pairs [][2]int64
}

const sessionKind = "storyboard-audition-v1"

func (t TakeState) cues(take string) ([]Cue, error) {
	if !audioHash(t.SHA256) {
		return nil, fmt.Errorf("Use a verified audio file up to 64 MiB for take %s.", take)
	}
	if t.Name == "" || len(t.Name) > 1024 || strings.ContainsAny(t.Name, "/\\\r\n\x00") || t.Start < 0 || t.Start >= t.Duration || strings.ContainsRune(t.Timings, 0) {
		return nil, fmt.Errorf("Check the recording name and picture start in take %s.", take)
	}
	cues, e := Parse(t.Timings, t.Duration)
	if e != nil {
		return nil, fmt.Errorf("Take %s · %w", take, e)
	}
	return cues, nil
}

func (s Session) Encode() ([]byte, error) {
	a, e := s.A.cues("A")
	if e != nil {
		return nil, e
	}
	b, e := s.B.cues("B")
	if e != nil {
		return nil, e
	}
	if len(Compare(a, b, s.Manual).Manual) != len(s.Manual) {
		return nil, fmt.Errorf("Review the manual pairs before saving.")
	}
	out := sessionFile{Kind: sessionKind, A: s.A, B: s.B}
	for _, pair := range s.Manual {
		out.Pairs = append(out.Pairs, [2]int64{pair.A.At, pair.B.At})
	}
	return out.encode()
}

func DecodeSession(raw []byte) (Session, error) {
	var empty Session
	if len(raw) > MaxSheetBytes || !utf8.Valid(raw) {
		return empty, fmt.Errorf("Choose an audition JSON file up to 2 MB.")
	}
	f, ok := readSession(raw)
	if !ok || f.Kind != sessionKind {
		return empty, fmt.Errorf("Choose a comparison file saved by Song auditions.")
	}
	a, e := f.A.cues("A")
	if e != nil {
		return empty, e
	}
	b, e := f.B.cues("B")
	if e != nil {
		return empty, e
	}
	s := Session{A: f.A, B: f.B}
	index := func(cues []Cue) map[int64]Cue {
		m := make(map[int64]Cue, len(cues))
		for _, c := range cues {
			m[c.At] = c
		}
		return m
	}
	left, right := index(a), index(b)
	for _, pair := range f.Pairs {
		s.Manual = append(s.Manual, CuePair{left[pair[0]], right[pair[1]]})
	}
	if len(Compare(a, b, s.Manual).Manual) != len(s.Manual) {
		return empty, fmt.Errorf("A manual pair is missing a cue or reuses one already matched.")
	}
	return s, nil
}

func (s Session) Match(a, b TakeState) error {
	for i, p := range [][2]TakeState{{s.A, a}, {s.B, b}} {
		want, have := p[0], p[1]
		side := []string{"A", "B"}[i]
		if have.Duration <= 0 {
			return fmt.Errorf("Load %s in take %s.", want.Name, side)
		}
		if !audioHash(have.SHA256) {
			return fmt.Errorf("Take %s needs a verified recording up to 64 MiB.", side)
		}
		if !strings.EqualFold(want.SHA256, have.SHA256) || want.Duration != have.Duration {
			return fmt.Errorf("The audio in %s differs. Choose the original %s.", side, want.Name)
		}
	}
	return nil
}
