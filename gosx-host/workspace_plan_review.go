package main

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The lab keeps the original JSON in the form. A checkbox never carries
// replacement text. Resolve each selected group again against this revision.
type planReview struct {
	Recovered               bool
	Source, Selection       string
	Groups                  []planGroup
	Ignored                 []string
	Projects, Shots, Fields int
	ShiftedStarts           int
}

type planGroup struct {
	Key, Name string
	Included  bool
	Changes   []fieldDifference
}

type fieldDifference struct {
	Label, Before, After string
	key                  string
}

var projectFieldNames = map[string]string{
	"title": "Project title", "brief": "Story brief", "look": "Visual direction",
	"continuity": "Project continuity", "episode_notes": "Episode notes", "lyrics": "Lyrics",
	"aspect": "Aspect ratio", "runtime_limit_seconds": "Runtime limit (seconds)",
	"references": "Reference notes", "music_video": "Music video",
}

func describeField(p ProjectDocument, k string) string {
	switch k {
	case "duration", "runtime_limit_seconds":
		return strconv.FormatFloat(number(p, k), 'f', -1, 64)
	case "references":
		return jsonText(list(p, k))
	case "music_video":
		if boolean(p, k) {
			return "On"
		}
		return "Off"
	}
	return shotText(p, k)
}

// Long briefs can differ only at the last word. Keep the first actual
// difference in both excerpts, even when a shared prefix is very long.
func changedText(label, a, b string) fieldDifference {
	old, next := []rune(a), []rune(b)
	i := 0
	for i < len(old) && i < len(next) && old[i] == next[i] {
		i++
	}
	start := max(0, i-90)
	excerpt := func(v []rune) string {
		if len(v) == 0 {
			return "(empty)"
		}
		if len(v) <= 360 {
			return string(v)
		}
		from := min(start, len(v)-360)
		end := min(len(v), from+360)
		s := string(v[from:end])
		if from > 0 {
			s = "…" + s
		}
		if end < len(v) {
			s += "…"
		}
		return s
	}
	if a != b && sameFormText(a, b) {
		return fieldDifference{Label: label, Before: "Saved line breaks", After: "Different line breaks"}
	}
	return fieldDifference{Label: label, Before: excerpt(old), After: excerpt(next)}
}

func compareFields(a, b ProjectDocument, project bool) []fieldDifference {
	keys := append([]string{"duration"}, shotFields...)
	labels := fieldLabels
	if project {
		keys = append([]string{"aspect", "runtime_limit_seconds", "music_video", "references"}, projectTextFields...)
		labels = projectFieldNames
	}
	var out []fieldDifference
	for _, k := range keys {
		if string(a[k]) == string(b[k]) {
			continue
		}
		before, after := describeField(a, k), describeField(b, k)
		if before == after {
			continue
		}
		label := labels[k]
		if k == "duration" {
			label = "Target duration (seconds)"
		}
		d := changedText(label, before, after)
		d.key = k
		out = append(out, d)
	}
	return out
}

func snapshotHash(values ...any) string {
	h := sha256.New()
	for _, v := range values {
		h.Write(rawValue(v))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func previewLabPlan(p ProjectDocument, v map[string]string, applying bool) (changeImpact, ProjectDocument, error) {
	var impact changeImpact
	rev, err := strconv.Atoi(v["revision"])
	if err != nil || rev != documentRevision(p) || v["project"] != shotText(p, "id") {
		return impact, nil, ErrRevision
	}
	plan, err := decodeDocument(v["plan"])
	if err != nil {
		return impact, nil, err
	}
	all := cloneDocument(p)
	if err = editPlan(v["project"], plan)(all); err != nil {
		return impact, nil, err
	}
	review := planReview{Source: snapshotHash(p, plan)}
	review.Recovered = !applying && v["scope"] == "recovered"
	selecting := applying || v["scope"] == "checked"
	if selecting && v["source"] != review.Source {
		return impact, nil, fmt.Errorf("the draft or board changed. Preview the full plan again before choosing changes")
	}
	chosen := ProjectDocument{}
	ignored := map[string]bool{}
	for k := range plan {
		if k == "shots" || projectFieldNames[k] != "" && k != "music_video" {
			continue
		}
		if k == "music_video" && boolean(p, k) == boolean(plan, k) {
			continue
		}
		ignored["Project · "+k] = true
	}
	for _, d := range compareFields(p, all, true) {
		key := "project-" + d.key
		include := !review.Recovered && (!selecting || v[key] == "yes")
		review.Groups = append(review.Groups, planGroup{key, d.Label, include, []fieldDifference{d}})
		if include {
			chosen[d.key] = plan[d.key]
			review.Projects++
			review.Fields++
		}
	}
	patches := map[string]ProjectDocument{}
	for _, patch := range list(plan, "shots") {
		patches[shotText(patch, "id")] = patch
		for k := range patch {
			if k == "duration" || k == "id" || containsField(shotFields, k) {
				continue
			}
			if patch["grok_prompt"] != nil && containsField([]string{"grok_prompt", "basis", "image_inspected", "verdict", "image_fixes", "reference_application"}, k) {
				continue
			}
			ignored["Shot · "+k] = true
		}
	}
	var selected []ProjectDocument
	shots := list(all, "shots")
	for i, s := range list(p, "shots") {
		patch := patches[shotText(s, "id")]
		if patch == nil {
			continue
		}
		diff := compareFields(s, shots[i], false)
		if patch["grok_prompt"] != nil {
			old, next := object(s, "direction_review"), object(shots[i], "direction_review")
			diff = append(diff, changedText("Direction review · replaces the saved review", shotText(old, "verdict"), shotText(next, "verdict")))
			for _, k := range []string{"grok_prompt", "image_fixes", "reference_application"} {
				if shotText(old, k) != shotText(next, k) {
					diff = append(diff, changedText(strings.ReplaceAll(k, "_", " "), shotText(old, k), shotText(next, k)))
				}
			}
		}
		if len(diff) == 0 {
			continue
		}
		key := "shot-" + strconv.Itoa(i)
		include := !review.Recovered && (!selecting || v[key] == "yes")
		name := fmt.Sprintf("%03d · %.90s", (i+1)*10, shotText(s, "title"))
		review.Groups = append(review.Groups, planGroup{key, name, include, diff})
		if include {
			selected = append(selected, patch)
			review.Shots++
			review.Fields += len(diff)
		}
	}
	if len(selected) > 0 {
		chosen["shots"] = rawValue(selected)
	}
	for k := range ignored {
		review.Ignored = append(review.Ignored, k)
	}
	sort.Strings(review.Ignored)
	if len(review.Ignored) > 10 {
		review.Ignored = append(review.Ignored[:10], fmt.Sprintf("and %d more", len(review.Ignored)-10))
	}
	for i, k := range review.Ignored {
		review.Ignored[i] = fmt.Sprintf("%.80s", k)
	}
	review.Selection = snapshotHash(review.Source, chosen)
	if applying {
		if review.Fields == 0 || review.Selection != v["selection"] {
			return impact, nil, fmt.Errorf("the checked changes need a fresh preview before saving")
		}
		return impact, chosen, nil
	}
	after := cloneDocument(p)
	if len(chosen) > 0 {
		if err = editPlan(v["project"], chosen)(after); err != nil {
			return impact, nil, err
		}
	}
	var start, proposed float64
	saved := list(p, "shots")
	for i, s := range list(after, "shots") {
		if roundSeconds(start) != roundSeconds(proposed) {
			review.ShiftedStarts++
		}
		start += number(saved[i], "duration")
		proposed += number(s, "duration")
	}
	impact = compareImpact(p, after)
	impact.Plan = &review
	return impact, chosen, nil
}

func (s *ProjectStore) applyLabPlan(v map[string]string) (ProjectDocument, error) {
	p, err := s.Load(v["project"])
	if err != nil {
		return nil, err
	}
	_, plan, err := previewLabPlan(p, v, true)
	if err != nil {
		return nil, err
	}
	return s.ApplyPlan(v["project"], documentRevision(p), plan)
}
