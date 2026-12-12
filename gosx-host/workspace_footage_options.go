package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/mediafile"
	"m31labs.dev/gosx"
)

// Only a requested scan opens files. A shot can have many takes, so only
// check enough ranked choices to show three usable links per gap.
type footageOption struct {
	asset               ProjectDocument
	start, end          float64
	selected, candidate bool
}

type footageReport struct {
	shots       map[string][]footageOption
	gaps        int
	interrupted bool
}

func footageOptions(r shotProgress, available func(ProjectDocument) bool) []footageOption {
	target := number(r.shot, "duration")
	if (r.selected && !r.short && !r.unmeasured) || target <= 0 {
		return nil
	}
	var options []footageOption
	for _, a := range list(r.shot, "assets") {
		id := shotText(a, "id")
		if id == "" || shotText(a, "kind") != "clip" || shotText(a, "binned_at") != "" || object(a, "source_ref") != nil || shotText(a, "probe_error") != "" || !sourceKey(a).valid() {
			continue
		}
		status := shotText(object(a, "editorial_review"), "status")
		if status != "" && status != "candidate" && status != "pending" {
			continue
		}
		option := footageOption{asset: a, selected: id == shotText(r.shot, "selected_clip"), candidate: status == "candidate"}
		start, end, duration := 0.0, rangeEnd(a), number(a, "duration_seconds")
		if raw, exists := a["in_seconds"]; exists && json.Unmarshal(raw, &start) != nil {
			continue
		}
		if start < 0 || end <= start || end > duration || duration <= 0 {
			continue
		}
		if option.selected {
			if !r.short {
				continue
			}
			var ok bool
			start, end, ok = mediafile.Fit(start, duration, target)
			if !ok {
				continue
			}
		} else if mediafile.VisibleGap(target - (end - start)) {
			continue
		}
		option.start, option.end = start, end
		options = append(options, option)
	}
	rank := func(o footageOption) int {
		if o.selected {
			return 0
		}
		if o.candidate {
			return 1
		}
		return 2
	}
	slices.SortStableFunc(options, func(a, b footageOption) int { return rank(a) - rank(b) })
	var top []footageOption
	for _, option := range options {
		if available(option.asset) {
			top = append(top, option)
			if len(top) == 3 {
				break
			}
		}
	}
	return top
}

func (w workspacePage) findFootage(ctx context.Context) *footageReport {
	id := shotText(w.project, "id")
	report := &footageReport{shots: map[string][]footageOption{}}
	checked := map[sourceID]bool{}
	available := func(a ProjectDocument) bool {
		key := sourceKey(a)
		if ok, seen := checked[key]; seen {
			return ok
		}
		ok := ctx.Err() == nil && w.store.checkSource(ctx, id, a, nil) == ""
		checked[key] = ok
		return ok
	}
	for _, r := range w.progressRows(newDirectionBatch(w.project, w.shots)) {
		if ctx.Err() != nil {
			return &footageReport{interrupted: true}
		}
		if !r.matches(w.readinessFilter) || (r.selected && !r.short && !r.unmeasured) {
			continue
		}
		report.gaps++
		if matches := footageOptions(r, available); len(matches) > 0 {
			report.shots[shotText(r.shot, "id")] = matches
		}
	}
	if current, err := w.store.Load(id); err != nil || documentRevision(current) != documentRevision(w.project) {
		return &footageReport{interrupted: true}
	}
	return report
}

func (w workspacePage) footageHeading(base string) gosx.Node {
	if w.options == nil {
		return link("Find footage for gaps", base+"&check=options#footage-options", "button secondary")
	}
	heading := fmt.Sprintf("Found options for %d of %d shots with footage gaps", len(w.options.shots), w.options.gaps)
	help := "Each shot lists up to three options, starting with a longer trim or a candidate take. Suggestions use saved durations and a quick file check. Preview the picture and verify contents before deciding."
	if w.options.gaps == 1 {
		heading = "Found footage for this gap"
	}
	if w.options.gaps == 0 {
		heading = "No footage gaps in these shots"
		help = "This checks measured coverage. Use Verify contents to check the saved files."
	} else if len(w.options.shots) == 0 {
		heading = "No matching takes for " + countLabel(w.options.gaps, "footage gap")
		help = "Checked original clips on these shots. Binned takes, clips marked Avoid and clips without a usable duration or file are excluded."
	}
	if w.options.interrupted {
		heading = "The board changed or became unavailable"
		help = "Refresh and try again."
	}
	return cls("div", "footage-result", attrs("id", "footage-options"), el("strong", txt(heading)), cls("p", "fine", txt(help)), link("Close suggestions", base+"#readiness", "ready-link"))
}

func (w workspacePage) footageLinks(r shotProgress) gosx.Node {
	if w.options == nil {
		return gosx.Fragment()
	}
	sid := shotText(r.shot, "id")
	choices := w.options.shots[sid]
	if len(choices) == 0 {
		return gosx.Fragment()
	}
	var items []any
	for _, o := range choices {
		f := readLibraryQuery(nil)
		f.kind = "clip"
		aid := shotText(o.asset, "id")
		key := sid + ":" + aid
		f.focus = key
		action := "Review take"
		label := fmt.Sprintf("Take %g", number(o.asset, "take"))
		if o.selected {
			action = "View trim"
			label = "Fit selected clip to shot"
		} else {
			if o.candidate {
				label += " · Candidate"
			}
			if r.selected {
				action = "Compare with selected"
				f.pin, f.pair, f.focus = sid+":"+shotText(r.shot, "selected_clip"), key, ""
			}
		}
		href := f.href(shotText(w.project, "id"), sid, w.scene, w.promptProvider)
		if f.pair != "" {
			href = strings.TrimSuffix(href, "#takes") + "#compare-takes"
		}
		items = append(items, cls("div", "footage-option",
			el("span", el("strong", txt(label)), txt(fmt.Sprintf(" · %.3f–%.3f s", o.start, o.end))),
			el("span", txt(shotText(o.asset, "original_name"))), link(action, href, "ready-link")))
	}
	return cls("div", "footage-matches", items...)
}
