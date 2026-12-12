package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

//go:embed song_fit.html
var fitMarkup string

//go:embed song_fit.css
var fitStyle string

func fitPolicy() string {
	sum := sha256.Sum256([]byte(fitStyle))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

type fitMoment struct {
	Label, Reference, Take, Delta, Class string
	Changed                              bool
}
type fitRow struct {
	audition.FitResult
	Rank        int
	Start, Mean string
	Moments     []fitMoment
}
type fitMode struct {
	ID, Explanation string
	Rows            []fitRow
}

func fitClock(ms int64) string {
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, (ms/1000)%60, ms%1000)
}

var fitTemplate = template.Must(template.New("fit").Funcs(template.FuncMap{
	"sec": audition.Seconds, "clock": fitClock,
}).Parse(fitMarkup))

func fitShots(snap projectSnapshot) []audition.Shot {
	var shots []audition.Shot
	elapsed := 0.0
	for _, s := range snap.shots {
		start := audition.Millis(elapsed)
		elapsed += number(s, "duration")
		shots = append(shots, audition.Shot{Start: start, End: audition.Millis(elapsed), Title: shotText(s, "title")})
	}
	return shots
}

func fitHTML(snap projectSnapshot, s audition.FitSheet, tolerance int64) ([]byte, error) {
	shots := fitShots(snap)
	if len(shots) == 0 || len(s.Tracks) < 2 {
		return nil, fmt.Errorf("Choose a timed board and a master")
	}
	hash := shotText(object(snap.document, "soundtrack"), "sha256")
	verified := s.Hash != "" && hash != ""
	if verified && !strings.EqualFold(s.Hash, hash) {
		return nil, fmt.Errorf("The reference fingerprint differs from this board’s soundtrack. Choose the matching board or timing file")
	}
	end := shots[len(shots)-1].End
	master := s.Tracks[0]
	fixed := "Each recording starts at zero."
	if s.Anchor != "" {
		fixed = "Aligned to “" + s.Anchor + "”. A lead-in means the song must start after the picture."
	} else if len(s.Tracks) == 2 && s.Hash != "" {
		fixed = "Using the picture starts in the comparison."
	}
	modes := []fitMode{{ID: "fixed", Explanation: fixed}, {ID: "best", Explanation: "One trim from the beginning, with no added gaps. The reference stays fixed. No speed changes or cuts."}}
	position := func(ms int64) string {
		i := audition.Locate(shots, ms)
		if i < 0 || i >= len(shots) {
			return audition.Position(shots, ms)
		}
		return fmt.Sprintf("%s · %03d %s", fitClock(ms), (i+1)*10, shots[i].Title)
	}
	for k := range modes {
		rr, e := s.Rank(shots, tolerance, k == 1)
		if e != nil {
			return nil, e
		}
		for n, r := range rr {
			row := fitRow{FitResult: r, Rank: n + 1, Mean: fmt.Sprintf("%.3f", float64(r.Total)/float64(len(s.Labels))/1000), Start: audition.Seconds(r.Offset) + " s in"}
			if r.Offset < 0 {
				row.Start = audition.Seconds(-r.Offset) + " s lead-in"
			}
			for j, d := range r.Deltas {
				ref := master.Times[j] - master.Start
				pt := ref + d
				m := fitMoment{Label: s.Labels[j], Reference: position(ref), Take: position(pt), Delta: "On cue", Class: "hit", Changed: audition.Locate(shots, ref) != audition.Locate(shots, pt)}
				if d < 0 {
					m.Delta = audition.Seconds(-d) + " s early"
				} else if d > 0 {
					m.Delta = audition.Seconds(d) + " s late"
				}
				if d < -tolerance || pt < 0 {
					m.Class = "early"
				} else if d > tolerance || pt >= end {
					m.Class = "late"
				}
				row.Moments = append(row.Moments, m)
			}
			modes[k].Rows = append(modes[k].Rows, row)
		}
	}
	data := struct {
		CSS                    template.CSS
		Title                  string
		Revision, Shots, Count int
		End, Tolerance         int64
		Verified               bool
		Master                 audition.FitTrack
		Modes                  []fitMode
	}{template.CSS(fitStyle), shotText(snap.document, "title"), documentRevision(snap.document), len(shots), len(s.Labels), end, tolerance, verified, master, modes}
	var buf bytes.Buffer
	if err := fitTemplate.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("Unable to render comparison")
	}
	return buf.Bytes(), nil
}
