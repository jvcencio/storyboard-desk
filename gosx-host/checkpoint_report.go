package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Open both archives once, verify all bytes, then read only changed project
// documents for the editorial summary. No extraction or file edits are needed.
func reportCheckpoints(out io.Writer, first, second string) error {
	var archives [2]checkpoint
	var entries [2]map[string]*zip.File
	projects := map[string][2]checkpointFile{}
	for i, filename := range []string{first, second} {
		z, err := zip.OpenReader(filename)
		if err != nil {
			return err
		}
		defer z.Close()
		archives[i], entries[i], err = verifiedCheckpoint(z)
		if err != nil {
			return err
		}
		for _, item := range archives[i].Files {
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
	fmt.Fprintf(out, "Verified both checkpoints · %s\n", countLabel(len(ids), "changed project document"))
	for i, c := range archives {
		if c.health.issues > 0 {
			fmt.Fprintf(out, "Checkpoint %d · ", i+1)
			c.health.print(out)
		}
	}
	for _, id := range ids {
		var snapshots [2]projectSnapshot
		for i, item := range projects[id] {
			if item.Name == "" {
				continue
			}
			if item.Size > maxProjectBytes {
				break
			}
			f, e := entries[i][item.Name].Open()
			if e != nil {
				return e
			}
			var buf bytes.Buffer
			e = verifyStream(f, &buf, item)
			f.Close()
			if e != nil {
				return e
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
	delta := compareCheckpoints(archives[0], archives[1])
	fmt.Fprintf(out, "\n%s\n", countLabel(len(delta), "file change"))
	for _, change := range delta {
		fmt.Fprintln(out, strings.TrimSuffix(strings.TrimPrefix(strconv.Quote(change), "\""), "\""))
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
	if changes := changedFields(a, b, "shots", "title"); len(changes) > 0 {
		fmt.Fprintln(out, "  Project · "+strings.Join(changes, ", "))
	}
	indices := map[string]int{}
	delta := 0.0
	for i, row := range old.shots {
		indices[shotText(row, "id")] = i
		delta -= number(row, "duration")
	}
	for i, row := range new.shots {
		id := shotText(row, "id")
		delta += number(row, "duration")
		label := fmt.Sprintf("%03d · %q", (i+1)*10, shotText(row, "title"))
		j, ok := indices[id]
		if !ok {
			fmt.Fprintf(out, "  Added shot %s · %.2f s\n", label, number(row, "duration"))
			continue
		}
		delete(indices, id)
		prev := old.shots[j]
		var changes []string
		if i != j {
			changes = append(changes, fmt.Sprintf("was %03d", (j+1)*10))
		}
		if number(prev, "duration") != number(row, "duration") {
			changes = append(changes, fmt.Sprintf("%.2f → %.2f s", number(prev, "duration"), number(row, "duration")))
		}
		for _, kind := range []string{"sketch", "keyframe", "clip"} {
			k := "selected_" + kind
			if shotText(prev, k) != shotText(row, k) {
				changes = append(changes, kind+" "+selectionLabel(prev, kind)+" → "+selectionLabel(row, kind))
			}
		}
		if imageApproved(a, prev) != imageApproved(b, row) {
			if imageApproved(b, row) {
				changes = append(changes, "starter approved")
			} else {
				changes = append(changes, "starter approval lost")
			}
		}
		changes = append(changes, changedFields(prev, row, "selected_sketch", "selected_keyframe", "selected_clip", "duration")...)
		if len(changes) > 0 {
			fmt.Fprintf(out, "  %s · %s\n", label, strings.Join(changes, ", "))
		}
	}
	for _, row := range old.shots {
		if i, ok := indices[shotText(row, "id")]; ok {
			fmt.Fprintf(out, "  Removed shot %03d · %q · %.2f s\n", (i+1)*10, shotText(row, "title"), number(row, "duration"))
		}
	}
	if delta = roundSeconds(delta); delta != 0 {
		fmt.Fprintf(out, "  Runtime change · %+.2f s\n", delta)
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
