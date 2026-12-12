package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Archive integrity and the health of the original project are different
// questions. Keep the snapshot even if its source already needed attention.
type checkpointHealth struct {
	projects, matched, unknown, issues int
	scoutMatched, scoutUnknown         int
	warnings                           []string
}

func (h *checkpointHealth) warn(message string) {
	h.issues++
	if len(h.warnings) < 20 {
		h.warnings = append(h.warnings, message)
	}
}

func (h *checkpointHealth) inspectProject(id string, data []byte, files map[string]checkpointFile) {
	p, e := decodeProjectSnapshot(data, id)
	if e != nil {
		h.warn(fmt.Sprintf("Project %s · unreadable project document", id))
		return
	}
	h.inspectSnapshot(id, p, files)
}

func (h *checkpointHealth) inspectSnapshot(id string, p projectSnapshot, files map[string]checkpointFile) {
	h.projects++
	for record := range sourceRecords(p.document, p.shots) {
		key := sourceKey(record.asset)
		item, ok := files[id+"/"+key.path]
		reason := ""
		switch {
		case !key.valid():
			reason = "Invalid source path"
		case !ok:
			reason = "Missing file"
		default:
			reason = key.checkSize(item.Size)
			if reason == "" {
				reason = key.checkHash(item.Hash)
			}
		}
		switch reason {
		case "":
			h.matched++
		case "No saved checksum":
			h.unknown++
		default:
			h.warn(fmt.Sprintf("%q · %q · %s · %q", shotText(p.document, "title"), record.label, reason, key.path))
		}
	}
}

func (h *checkpointHealth) inspectScouts(data []byte, files map[string]checkpointFile) {
	// Read one record at a time without retaining source URLs or notes.
	d := json.NewDecoder(bytes.NewReader(data))
	first, e := d.Token()
	if e != nil || first != json.Delim('[') {
		h.warn("Scouting library · unreadable index")
		return
	}
	seen := map[string]bool{}
	for d.More() {
		var row ProjectDocument
		if e = d.Decode(&row); e != nil {
			h.warn("Scouting library · unreadable index")
			return
		}
		id := shotText(row, "id")
		name, valid := scoutPath(row)
		if !valid || seen[id] {
			h.warn("Scouting library · invalid or repeated source ID or path")
			continue
		}
		seen[id] = true
		key := sourceKey(row)
		item, ok := files[name]
		reason := "Missing file"
		if ok {
			reason = key.checkSize(item.Size)
			if reason == "" {
				reason = key.checkHash(item.Hash)
			}
		}
		switch reason {
		case "":
			h.scoutMatched++
		case "No saved checksum":
			h.scoutUnknown++
		default:
			h.warn(fmt.Sprintf("Scouting library · %s · %q", reason, name))
		}
	}
	if last, e := d.Token(); e != nil || last != json.Delim(']') || len(bytes.TrimSpace(data[d.InputOffset():])) > 0 {
		h.warn("Scouting library · unreadable index")
	}
}

func (h *checkpointHealth) checkScoutIndex(files map[string]checkpointFile) {
	if _, ok := files[scoutIndex]; ok {
		return
	}
	for name := range files {
		if strings.HasPrefix(name, "media/scouting/") {
			h.warn("Scouting library · source files present without a saved index")
			return
		}
	}
}

func (h checkpointHealth) print(out io.Writer) {
	fmt.Fprintf(out, "%s · %s verified against project records · %d without saved checksums\n", countLabel(h.projects, "readable project"), countLabel(h.matched, "source file"), h.unknown)
	if h.scoutMatched+h.scoutUnknown > 0 {
		fmt.Fprintf(out, "Scouting library · %s verified · %d without saved checksums\n", countLabel(h.scoutMatched, "source file"), h.scoutUnknown)
	}
	if h.issues == 0 {
		return
	}
	fmt.Fprintf(out, "The original workspace has %s. Keep earlier backups and review the affected files.\n", countLabel(h.issues, "issue"))
	for _, warning := range h.warnings {
		fmt.Fprintln(out, "  "+warning)
	}
	if n := h.issues - len(h.warnings); n > 0 {
		fmt.Fprintf(out, "  …and %d more. Check files in Readiness and the Scouting library for details.\n", n)
	}
}
