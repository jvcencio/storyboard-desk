package main

import (
	"fmt"
	"io"
)

// Archive integrity and the health of the original project are different
// questions. Keep the snapshot even if its source already needed attention.
type checkpointHealth struct {
	projects, matched, unknown, issues int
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

func (h checkpointHealth) print(out io.Writer) {
	fmt.Fprintf(out, "%s · %s verified against project records · %d without saved checksums\n", countLabel(h.projects, "readable project"), countLabel(h.matched, "source file"), h.unknown)
	if h.issues == 0 {
		return
	}
	fmt.Fprintf(out, "The original workspace has %s. Keep earlier backups and review the affected files.\n", countLabel(h.issues, "issue"))
	for _, warning := range h.warnings {
		fmt.Fprintln(out, "  "+warning)
	}
	if n := h.issues - len(h.warnings); n > 0 {
		fmt.Fprintf(out, "  …and %d more. Check source files in Readiness for details.\n", n)
	}
}
