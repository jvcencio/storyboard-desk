package audition

import (
	"encoding/csv"
	"strings"
)

type CuePair struct {
	A, B Cue
}

// A repeated chorus can be missing or occur out of order in a different
// take. Match only labels that occur once on each side. Preserve A's order.
func MatchCues(a, b []Cue) []CuePair {
	key := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	left, right := map[string]int{}, map[string]int{}
	lookup := map[string]Cue{}
	for _, c := range a {
		left[key(c.Label)]++
	}
	for _, c := range b {
		k := key(c.Label)
		right[k]++
		lookup[k] = c
	}
	var out []CuePair
	for _, c := range a {
		k := key(c.Label)
		if k != "" && left[k] == 1 && right[k] == 1 {
			out = append(out, CuePair{c, lookup[k]})
		}
	}
	return out
}

type Comparison struct {
	Pairs        []CuePair
	FreeA, FreeB []Cue
	Manual       map[CuePair]bool
}

// Match the unique labels first. A manual pair can use only two remaining
// cues. Preserve picture order in A, even when B rearranges the song.
func Compare(a, b []Cue, manual []CuePair) Comparison {
	pairs := MatchCues(a, b)
	if len(pairs) == len(a) && len(pairs) == len(b) {
		return Comparison{Pairs: pairs}
	}
	var result Comparison
	openB := make(map[Cue]bool, len(b))
	for _, c := range b {
		openB[c] = true
	}
	openA := make(map[Cue]bool, len(a))
	for _, c := range a {
		openA[c] = true
	}
	paired := make(map[Cue]Cue, len(pairs)+len(manual))
	add := func(pair CuePair) {
		delete(openA, pair.A)
		delete(openB, pair.B)
		paired[pair.A] = pair.B
	}
	for _, p := range pairs {
		add(p)
	}
	result.Manual = make(map[CuePair]bool, len(manual))
	for _, p := range manual {
		if openA[p.A] && openB[p.B] {
			add(p)
			result.Manual[p] = true
		}
	}
	for _, c := range a {
		if partner, ok := paired[c]; ok {
			result.Pairs = append(result.Pairs, CuePair{c, partner})
		} else {
			result.FreeA = append(result.FreeA, c)
		}
	}
	for _, c := range b {
		if openB[c] {
			result.FreeB = append(result.FreeB, c)
		}
	}
	return result
}

// Positive deltas mean B arrives later on the picture timeline.
func (c CuePair) Delta(aStart, bStart int64) int64 {
	return (c.B.At - bStart) - (c.A.At - aStart)
}

// Proposed picture starts move a single take. A negative answer would
// require adding silence and must never be silently clamped to zero.
func (c CuePair) Align(aStart, bStart int64, moveB bool) (int64, int64) {
	drift := c.Delta(aStart, bStart)
	if moveB {
		return aStart, bStart + drift
	}
	return aStart - drift, bStart
}

// Compare exactly what is audible now. An unapplied suggestion is not
// part of a downloaded timing report.
func ComparisonCSV(a, b string, aStart, bStart int64, pairs []CuePair, shots []Shot) string {
	var out strings.Builder
	w := csv.NewWriter(&out)
	w.UseCRLF = true
	w.Write([]string{"Cue A", "Cue B", "File A", "File B", "Start A (s)", "Start B (s)", "Song A (s)", "Song B (s)", "Picture A (s)", "Picture B (s)", "B minus A (s)", "Position A", "Position B"})
	for _, m := range pairs {
		x, y := m.A.At-aStart, m.B.At-bStart
		w.Write([]string{quoted(m.A.Label), quoted(m.B.Label), quoted(a), quoted(b), Seconds(aStart), Seconds(bStart), Seconds(m.A.At), Seconds(m.B.At), Seconds(x), Seconds(y), Seconds(m.Delta(aStart, bStart)), quoted(Position(shots, x)), quoted(Position(shots, y))})
	}
	w.Flush()
	return out.String()
}
