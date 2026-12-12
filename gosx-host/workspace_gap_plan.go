package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

type plannedBoundary struct {
	At    float64
	Label string
}

type gapPlan struct {
	track             ProjectDocument
	interval          songInterval
	options, selected []plannedBoundary
	fingerprint       string
}

func gapKey(p ProjectDocument, i int) string { return fmt.Sprintf("%d-%d", documentRevision(p), i+1) }

func (b plannedBoundary) key() string { return strconv.FormatInt(audition.Millis(b.At), 10) }

// Rebuild all boundaries from the saved recording, sections and cues. The URL
// carries only a revision, a gap number and the selected cue times.
func planSongGap(p ProjectDocument, key string, marks []string) (gapPlan, error) {
	track, err := soundtrack(p, nil)
	hash := shotText(track, "sha256")
	if err != nil || hash == "" || !sourceKey(track).valid() {
		return gapPlan{}, fmt.Errorf("Choose a saved recording first")
	}
	schedule := measureSongSchedule(p)
	var span songInterval
	for i, gap := range schedule.gaps {
		if gapKey(p, i) == key {
			span = gap
			break
		}
	}
	if span.end == 0 {
		return gapPlan{}, fmt.Errorf("The board or recording changed. Choose a gap in Readiness again")
	}
	if schedule.invalid > 0 {
		return gapPlan{}, fmt.Errorf("Check invalid section boundaries before adding sections")
	}
	// A legacy section may end between milliseconds. Preserve that exact
	// boundary so a newly added section cannot overlap even part of a frame.
	left, right := span.start, span.end
	span.start, span.end = 0, number(track, "duration_seconds")
	used := map[string]bool{}
	for _, s := range list(p, "music_sections") {
		if shotText(s, "track_sha256") != hash {
			continue
		}
		used[strings.ToLower(strings.TrimSpace(shotText(s, "label")))] = true
		start, end := number(s, "start_seconds"), number(s, "end_seconds")
		if roundSeconds(end) == left {
			span.start = max(span.start, end)
		}
		if roundSeconds(start) == right {
			span.end = min(span.end, start)
		}
	}
	if span.end <= span.start {
		return gapPlan{}, fmt.Errorf("This range is already assigned")
	}
	choices := map[string]bool{}
	for _, m := range marks {
		if m == "" || choices[m] {
			return gapPlan{}, fmt.Errorf("Choose distinct cues inside this gap")
		}
		choices[m] = true
	}
	if len(choices) > 99 {
		return gapPlan{}, fmt.Errorf("Choose up to 99 boundaries at a time")
	}
	byTime := map[int64]string{}
	for _, cue := range list(p, "music_cues") {
		if shotText(cue, "track_sha256") != hash {
			continue
		}
		ms := audition.Millis(number(cue, "seconds"))
		if ms < audition.Millis(left) || ms >= audition.Millis(right) {
			continue
		}
		if byTime[ms] == "" {
			byTime[ms] = strings.TrimSpace(shotText(cue, "label"))
		}
	}
	first := audition.Millis(left)
	times := []int64{first}
	for ms := range byTime {
		if ms != first {
			times = append(times, ms)
		}
	}
	slices.Sort(times)
	plan := gapPlan{track: track, interval: span}
	for _, ms := range times {
		b := plannedBoundary{float64(ms) / 1000, byTime[ms]}
		if ms != first {
			plan.options = append(plan.options, b)
			if !choices[b.key()] {
				continue
			}
			delete(choices, b.key())
		} else {
			b.At = span.start
		}
		name := strings.TrimSpace(b.Label)
		if name == "" {
			name = "Section"
		}
		if len([]rune(name)) > 100 {
			name = string([]rune(name)[:100])
		}
		b.Label = name
		for n := 2; used[strings.ToLower(b.Label)]; n++ {
			suffix := fmt.Sprintf(" %d", n)
			b.Label = string([]rune(name)[:min(len([]rune(name)), 100-len(suffix))]) + suffix
		}
		used[strings.ToLower(b.Label)] = true
		plan.selected = append(plan.selected, b)
	}
	if len(choices) != 0 {
		return gapPlan{}, fmt.Errorf("Choose saved cues inside this gap on the current recording")
	}
	plan.fingerprint = fmt.Sprintf("%x", sha256.Sum256(rawValue([]any{shotText(p, "id"), hash, key, span.end, plan.selected})))
	return plan, nil
}

func (plan gapPlan) end(i int) float64 {
	if i+1 < len(plan.selected) {
		return plan.selected[i+1].At
	}
	return plan.interval.end
}

func gapMarks(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}

func (s *ProjectStore) saveGapPlan(ctx context.Context, id string, rev int, v url.Values) (ProjectDocument, error) {
	if !s.lab || s.inspect {
		return nil, fmt.Errorf("Section planning requires an editable lab")
	}
	p, e := s.Load(id)
	if e != nil {
		return nil, e
	}
	if documentRevision(p) != rev {
		return nil, ErrRevision
	}
	plan, e := planSongGap(p, v.Get("gap"), gapMarks(v.Get("marks")))
	if e != nil {
		return nil, e
	}
	if plan.fingerprint != v.Get("review") {
		return nil, fmt.Errorf("Preview these sections again before saving")
	}
	if reason := s.checkSource(ctx, id, plan.track, make([]byte, 256<<10)); reason != "" {
		return nil, fmt.Errorf("Could not verify the current WAV · %s", reason)
	}
	return s.mutate(id, rev, func(doc ProjectDocument) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		current, err := planSongGap(doc, v.Get("gap"), gapMarks(v.Get("marks")))
		if err != nil || current.fingerprint != plan.fingerprint {
			return ErrRevision
		}
		hash := shotText(plan.track, "sha256")
		sections := list(doc, "music_sections")
		names := map[string]bool{}
		for _, s := range sections {
			if shotText(s, "track_sha256") != hash {
				continue
			}
			if number(s, "start_seconds") < plan.interval.end && number(s, "end_seconds") > plan.interval.start {
				return ErrRevision
			}
			names[strings.ToLower(strings.TrimSpace(shotText(s, "label")))] = true
		}
		for i, b := range plan.selected {
			title := strings.TrimSpace(v.Get("label" + strconv.Itoa(i)))
			kind := v.Get("kind" + strconv.Itoa(i))
			if title == "" || len([]rune(title)) > 100 || names[strings.ToLower(title)] || !containsField(musicKinds, kind) {
				return fmt.Errorf("Section %d needs a distinct name of up to 100 characters and a valid tag", i+1)
			}
			names[strings.ToLower(title)] = true
			sid, e := newStorageID()
			if e != nil {
				return e
			}
			sections = append(sections, ProjectDocument{"id": rawValue(sid), "label": rawValue(title), "kind": rawValue(kind), "start_seconds": rawValue(b.At), "end_seconds": rawValue(plan.end(i)), "track_sha256": plan.track["sha256"], "clips": rawValue([]any{}), "coverage": rawValue([]any{}), "note": rawValue(""), "created_at": rawValue(stamp()), "reel_scope": rawValue("preferred")})
		}
		sectionHistory(doc)
		slices.SortStableFunc(sections, func(a, b ProjectDocument) int {
			return cmp.Compare(number(a, "start_seconds"), number(b, "start_seconds"))
		})
		doc["music_sections"] = rawValue(sections)
		return validateCoverageReservations(doc)
	})
}
