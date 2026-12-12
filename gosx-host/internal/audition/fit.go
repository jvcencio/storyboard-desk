package audition

import (
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A sheet carries timing metadata only. Column zero is the reference, with
// times measured from each file's own origin. All calculations use milliseconds.
type FitTrack struct {
	Name, Key, ID   string
	Duration, Start int64
	BPM             float64
	Sections        []int64
	Times           []int64
}
type FitSheet struct {
	Tracks []FitTrack
	Labels []string
	Anchor string
	Hash   string
}

func cleanFitText(s string, limit int) bool {
	return s != "" && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

func fitTime(s string) (int64, bool) {
	ms, ok := clock(s)
	return ms, ok && ms >= 0 && ms <= 86400000
}

// ReadFit accepts a small, rectangular CSV or a saved A/B session. Missing
// cues cannot count as matches or silently change the comparison denominator.
func ReadFit(raw []byte) (FitSheet, error) {
	var sheet FitSheet
	if len(raw) > MaxSheetBytes || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return sheet, fmt.Errorf("Choose UTF-8 timing data up to 2 MB")
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(raw) > 0 && raw[0] == '{' {
		return fitSession(raw)
	}
	reader := csv.NewReader(bytes.NewReader(raw))
	seen := map[string]bool{}
	for line := 1; ; line++ {
		cells, e := reader.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return sheet, fmt.Errorf("Check row %d. Use one value per recording and quote labels containing commas", line)
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if line == 1 {
			if len(cells) < 3 || len(cells) > 10 || !strings.EqualFold(cells[0], "cue") {
				return sheet, fmt.Errorf("Start with cue, the master name and 1–8 different take names")
			}
			names := map[string]bool{}
			for _, name := range cells[1:] {
				key := strings.ToLower(name)
				if !cleanFitText(name, 100) || names[key] {
					return sheet, fmt.Errorf("Give every recording a distinct short name")
				}
				names[key] = true
				sheet.Tracks = append(sheet.Tracks, FitTrack{Name: name})
			}
			continue
		}
		label := cells[0]
		marked := strings.HasPrefix(label, "*")
		label = strings.TrimSpace(strings.TrimPrefix(label, "*"))
		key := strings.ToLower(strings.Join(strings.Fields(label), " "))
		if !cleanFitText(label, 120) || seen[key] {
			return sheet, fmt.Errorf("Give row %d a unique cue label", line)
		}
		seen[key] = true
		if line == 2 && key != "duration_s" {
			return sheet, fmt.Errorf("Put duration_s with the lengths in seconds on row 2")
		}
		meta := key == "duration_s" || key == "bpm" || key == "key" || key == "sections_s" || key == "master_sha256" || key == "suno_id"
		if marked && (meta || sheet.Anchor != "") {
			return sheet, fmt.Errorf("Mark at most one lyric cue with *")
		}
		if !meta {
			if len(sheet.Labels) >= 100 {
				return sheet, fmt.Errorf("Choose up to 100 key moments")
			}
			sheet.Labels = append(sheet.Labels, label)
			if marked {
				sheet.Anchor = label
			}
		}
		for i, v := range cells[1:] {
			t := &sheet.Tracks[i]
			invalid := func() error {
				return fmt.Errorf("Check row %d in %s. Use increasing cue times inside each song, in seconds with up to three decimals", line, t.Name)
			}
			switch key {
			case "duration_s":
				n, ok := fitTime(v)
				if !ok || n <= 0 {
					return sheet, invalid()
				}
				t.Duration = n
			case "bpm":
				if v == "" {
					continue
				}
				bpm, e := strconv.ParseFloat(v, 64)
				if e != nil || !(bpm > 0 && bpm <= 600) {
					return sheet, fmt.Errorf("Check the tempo for %s", t.Name)
				}
				t.BPM = bpm
			case "key":
				if v != "" && !cleanFitText(v, 40) {
					return sheet, invalid()
				}
				t.Key = v
			case "suno_id":
				if len(v) != 36 || v[8] != '-' || v[13] != '-' || v[18] != '-' || v[23] != '-' {
					return sheet, fmt.Errorf("Use a Suno song ID in each column")
				}
				flat := strings.ReplaceAll(v, "-", "")
				if _, err := hex.DecodeString(flat); err != nil || len(flat) != 32 {
					return sheet, invalid()
				}
				for _, prior := range sheet.Tracks[:i] {
					if strings.EqualFold(prior.ID, v) {
						return sheet, fmt.Errorf("The same Suno recording occurs twice")
					}
				}
				t.ID = v
			case "master_sha256":
				if i == 0 {
					if _, err := hex.DecodeString(v); err != nil || len(v) != 64 {
						return sheet, fmt.Errorf("Check the master fingerprint")
					}
					sheet.Hash = v
				} else if v != "" {
					return sheet, fmt.Errorf("Only the reference column takes a master fingerprint")
				}
			case "sections_s":
				for _, field := range strings.Fields(v) {
					n, ok := fitTime(field)
					if !ok || n >= t.Duration || len(t.Sections) >= 300 || len(t.Sections) > 0 && n <= t.Sections[len(t.Sections)-1] {
						return sheet, fmt.Errorf("Check the section starts for %s", t.Name)
					}
					t.Sections = append(t.Sections, n)
				}
			default:
				ms, ok := fitTime(v)
				if !ok || ms >= t.Duration || len(t.Times) > 0 && ms <= t.Times[len(t.Times)-1] {
					return sheet, invalid()
				}
				t.Times = append(t.Times, ms)
			}
		}
	}
	if len(sheet.Labels) < 3 {
		return sheet, fmt.Errorf("Include at least three matching moments across the edit")
	}
	if sheet.Anchor != "" {
		at := slices.Index(sheet.Labels, sheet.Anchor)
		for i, t := range sheet.Tracks {
			sheet.Tracks[i].Start = t.Times[at] - sheet.Tracks[0].Times[at]
		}
	}
	return sheet, nil
}

func fitSession(raw []byte) (FitSheet, error) {
	s, e := DecodeSession(raw)
	if e != nil {
		return FitSheet{}, e
	}
	if strings.EqualFold(s.A.SHA256, s.B.SHA256) {
		return FitSheet{}, fmt.Errorf("Both slots use identical audio. Choose a different version")
	}
	if s.A.Duration > 86400000 || s.B.Duration > 86400000 {
		return FitSheet{}, fmt.Errorf("Use recordings no longer than 24 hours")
	}
	result := FitSheet{Hash: s.A.SHA256, Tracks: []FitTrack{{Name: s.A.Name, Duration: s.A.Duration, Start: s.A.Start}, {Name: s.B.Name, Duration: s.B.Duration, Start: s.B.Start}}}
	a, _ := Parse(s.A.Timings, s.A.Duration)
	b, _ := Parse(s.B.Timings, s.B.Duration)
	pairs := Compare(a, b, s.Manual).Pairs
	if len(pairs) < 3 || len(pairs) > 100 {
		return FitSheet{}, fmt.Errorf("Match 3–100 cues in Song auditions before saving the comparison")
	}
	for _, p := range pairs {
		result.Labels = append(result.Labels, p.A.Label)
		result.Tracks[0].Times = append(result.Tracks[0].Times, p.A.At)
		result.Tracks[1].Times = append(result.Tracks[1].Times, p.B.At)
	}
	return result, nil
}

type FitResult struct {
	Track                                                   FitTrack
	Offset, Short, Extra, Worst, Total                      int64
	Hits, Crossed, Boundaries, RefBoundaries, NewBoundaries int
	Deltas                                                  []int64
}

func fitAbs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func (s FitSheet) Rank(shots []Shot, tolerance int64, optimize bool) ([]FitResult, error) {
	if len(shots) == 0 || len(s.Tracks) < 2 || tolerance < 1 {
		return nil, fmt.Errorf("Choose a timed board and a master")
	}
	end := shots[len(shots)-1].End
	master := s.Tracks[0]
	ref := make([]int64, len(s.Labels))
	for i, t := range master.Times {
		ref[i] = t - master.Start
		if ref[i] < 0 || ref[i] >= end {
			return nil, fmt.Errorf("The reference cue “%s” falls outside this board. Use moments inside the picture", s.Labels[i])
		}
	}
	var results []FitResult
	for _, track := range s.Tracks[1:] {
		r := FitResult{Track: track, Offset: track.Start, Hits: -1}
		offsets := []int64{track.Start}
		if optimize {
			// In every interval between these breakpoints the hit count is
			// constant and absolute timing error is linear. Never shorten an
			// already short recording or introduce a new gap at the end.
			last := max(int64(0), track.Duration-end)
			offsets = []int64{0, last}
			for i, ms := range track.Times {
				d := ms - ref[i]
				for _, shift := range []int64{d, d - tolerance, d + tolerance, ms, ms - end + 1} {
					if shift >= 0 && shift <= last {
						offsets = append(offsets, shift)
					}
				}
			}
		}
		for _, offset := range offsets {
			hits, total := 0, int64(0)
			for j, at := range track.Times {
				picture := at - offset
				err := fitAbs(picture - ref[j])
				total += err
				if err <= tolerance && picture >= 0 && picture < end {
					hits++
				}
			}
			if hits > r.Hits || hits == r.Hits && (total < r.Total || total == r.Total && offset < r.Offset) {
				r.Hits, r.Total, r.Offset = hits, total, offset
			}
		}
		tail := track.Duration - r.Offset - end
		r.Short = max(int64(0), -tail) + max(int64(0), -r.Offset)
		r.Extra = max(int64(0), tail)
		for j, ms := range track.Times {
			pt := ms - r.Offset
			delta := pt - ref[j]
			r.Deltas = append(r.Deltas, delta)
			r.Worst = max(r.Worst, fitAbs(delta))
			if Locate(shots, pt) != Locate(shots, ref[j]) {
				r.Crossed++
			}
		}
		if len(master.Sections) > 0 && len(track.Sections) > 0 {
			// Count internal transition points once each. Suno's letter labels
			// are local to a recording and should not be matched between takes.
			bounds := func(t FitTrack, off int64) []int64 {
				var out []int64
				for _, ms := range t.Sections {
					if ms > 0 && ms > off && ms-off < end {
						out = append(out, ms-off)
					}
				}
				return out
			}
			a, b := bounds(master, master.Start), bounds(track, r.Offset)
			r.RefBoundaries, r.NewBoundaries = len(a), len(b)
			for len(a) > 0 && len(b) > 0 {
				if fitAbs(a[0]-b[0]) <= 1000 {
					r.Boundaries++
					a, b = a[1:], b[1:]
				} else if a[0] < b[0] {
					a = a[1:]
				} else {
					b = b[1:]
				}
			}
		}
		results = append(results, r)
	}
	slices.SortStableFunc(results, func(a, b FitResult) int {
		if a.Hits != b.Hits {
			return b.Hits - a.Hits
		}
		if a.Short != b.Short {
			if a.Short < b.Short {
				return -1
			}
			return 1
		}
		if a.Total != b.Total {
			if a.Total < b.Total {
				return -1
			}
			return 1
		}
		return 0
	})
	return results, nil
}
