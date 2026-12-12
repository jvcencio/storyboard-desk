package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type comparisonSource struct {
	manifest checkpoint
	label    string
	open     func(string) (io.ReadCloser, error)
}

func archiveSource(ctx context.Context, z *zip.ReadCloser, label string) (comparisonSource, error) {
	c, entries, err := verifyCheckpointContext(ctx, z)
	return comparisonSource{c, label, func(name string) (io.ReadCloser, error) { return entries[name].Open() }}, err
}

// Open both archives once, verify all bytes, then read only changed project
// documents for the editorial summary. No extraction or file edits are needed.
func reportCheckpoints(ctx context.Context, out io.Writer, first, second string) error {
	var sources [2]comparisonSource
	for i, filename := range []string{first, second} {
		z, err := zip.OpenReader(filename)
		if err != nil {
			return err
		}
		defer z.Close()
		sources[i], err = archiveSource(ctx, z, fmt.Sprintf("Checkpoint %d", i+1))
		if err != nil {
			return err
		}
	}
	return reportComparison(ctx, out, "Verified both checkpoints", sources)
}

func reportComparison(ctx context.Context, out io.Writer, heading string, sources [2]comparisonSource) error {
	if sources[0].manifest.Project != sources[1].manifest.Project {
		return fmt.Errorf("choose two checkpoints of the same project or two full workspace checkpoints")
	}
	if id := sources[0].manifest.Project; id != "" {
		heading += " · project " + id + " only"
	}
	projects := map[string][2]checkpointFile{}
	for i, src := range sources {
		for _, item := range src.manifest.Files {
			id, ok := strings.CutSuffix(item.Name, "/project.json")
			if !ok || !projectIDPattern.MatchString(id) {
				continue
			}
			pair := projects[id]
			pair[i] = item
			projects[id] = pair
		}
	}
	ids := []string{}
	for id, pair := range projects {
		if pair[0].Hash != pair[1].Hash {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	fmt.Fprintf(out, "%s · %s\n", heading, countLabel(len(ids), "changed project document"))
	for _, src := range sources {
		if src.manifest.health.issues > 0 {
			fmt.Fprintf(out, "%s · ", src.label)
			src.manifest.health.print(out)
		}
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		var snapshots [2]projectSnapshot
		for i, item := range projects[id] {
			if item.Name == "" {
				continue
			}
			if item.Size > maxProjectBytes {
				break
			}
			f, e := sources[i].open(item.Name)
			if e != nil {
				return e
			}
			var buf bytes.Buffer
			e = verifyStream(f, &buf, item)
			f.Close()
			if e != nil {
				return fmt.Errorf("%s · could not verify %q during comparison", sources[i].label, item.Name)
			}
			snapshots[i], e = decodeProjectSnapshot(buf.Bytes(), id)
			if e != nil {
				break
			}
		}
		a, b := snapshots[0], snapshots[1]
		switch {
		case a.document == nil && projects[id][0].Name != "" || b.document == nil && projects[id][1].Name != "":
			fmt.Fprintf(out, "\n%s · Cannot read the project document. See file changes below.\n", id)
		case a.document == nil:
			fmt.Fprintf(out, "\nAdded project %q · %s · %s\n", shotText(b.document, "title"), id, countLabel(len(b.shots), "shot"))
		case b.document == nil:
			fmt.Fprintf(out, "\nRemoved project %q · %s · %s\n", shotText(a.document, "title"), id, countLabel(len(a.shots), "shot"))
		default:
			reportBoardChanges(out, a, b)
		}
	}
	delta := compareCheckpoints(sources[0].manifest, sources[1].manifest)
	fmt.Fprintf(out, "\n%s\n", countLabel(len(delta), "file change"))
	for _, change := range delta {
		fmt.Fprintln(out, strings.TrimSuffix(strings.TrimPrefix(strconv.Quote(change), "\""), "\""))
	}
	folders := map[string]bool{}
	for _, folder := range sources[0].manifest.Folders {
		folders[folder] = true
	}
	var changes []string
	for _, folder := range sources[1].manifest.Folders {
		if !folders[folder] {
			changes = append(changes, "Added folder "+strconv.Quote(folder))
		}
		delete(folders, folder)
	}
	for folder := range folders {
		changes = append(changes, "Removed folder "+strconv.Quote(folder))
	}
	if len(changes) > 0 {
		sort.Strings(changes)
		fmt.Fprintf(out, "\n%s\n%s\n", countLabel(len(changes), "folder change"), strings.Join(changes, "\n"))
	}
	return nil
}

func reportBoardChanges(out io.Writer, old, new projectSnapshot) {
	a, b := old.document, new.document
	title := fmt.Sprintf("%q", shotText(b, "title"))
	if shotText(a, "title") != shotText(b, "title") {
		title = fmt.Sprintf("%q → %s", shotText(a, "title"), title)
	}
	fmt.Fprintf(out, "\n%s · %s · revision %d → %d\n", title, shotText(b, "id"), documentRevision(a), documentRevision(b))
	c := compareStoredBoards(old, new)
	fmt.Fprintf(out, "  Shots %d → %d · Running time %s → %s · Approved starters %d → %d · Shots with enough footage %d → %d\n", len(c.before.rows), len(c.after.rows), sectionSeconds(c.before.runtime), sectionSeconds(c.after.runtime), c.before.approved, c.after.approved, c.before.ready, c.after.ready)
	for _, group := range [][]boardChange{c.project, c.shots, c.cues, c.sections} {
		for _, line := range group {
			fmt.Fprintf(out, "  %s · %s\n", line.label, strings.Join(line.details, ", "))
		}
	}
	if delta := roundSeconds(c.after.runtime - c.before.runtime); delta != 0 {
		fmt.Fprintf(out, "  Runtime change · %s\n", timingDelta(delta))
	}
}

func selectionLabel(s ProjectDocument, kind string) string {
	if a := selectedAsset(s, kind); a != nil {
		return fmt.Sprintf("take %g (%q)", number(a, "take"), shotText(a, "original_name"))
	}
	if id := shotText(s, "selected_"+kind); id != "" {
		return strconv.Quote(id)
	}
	return "none"
}

func changedFields(a, b ProjectDocument, skip ...string) []string {
	var changes []string
	names := map[string]bool{}
	for k := range a {
		names[k] = true
	}
	for k := range b {
		names[k] = true
	}
	for _, k := range append(skip, "revision", "updated_at", "id") {
		delete(names, k)
	}
	for k := range names {
		if bytes.Equal(a[k], b[k]) {
			continue
		}
		if a[k] != nil && b[k] != nil {
			// Ignore object key order and formatting when comparing JSON from
			// different editor versions. Preserve exact numeric representations.
			value := func(raw []byte) any {
				var v any
				d := json.NewDecoder(bytes.NewReader(raw))
				d.UseNumber()
				_ = d.Decode(&v)
				return v
			}
			if reflect.DeepEqual(value(a[k]), value(b[k])) {
				continue
			}
		}
		label := strings.ReplaceAll(k, "_", " ")
		if strconv.Quote(label) != "\""+label+"\"" {
			label = strconv.Quote(label)
		}
		changes = append(changes, label)
	}
	sort.Strings(changes)
	return changes
}
