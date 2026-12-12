package main

import (
	"encoding/csv"
	"fmt"
	"sort"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/sheet"
	"m31labs.dev/gosx"
)

type matchingSource struct {
	Name, Path, Href string
	shot, asset      string
}
type matchingGroup struct {
	Label string
	Paths []matchingSource
	bytes int64
}
type copyReport struct {
	Summary, Note, CSV string
	Groups             []matchingGroup
}

// Only include files that just passed a full verification. The same media
// path can have many placements and several versions of its metadata.
type verifiedCopies struct {
	paths  map[string]bool
	groups map[string]*matchingGroup
}

func (v *verifiedCopies) add(key sourceID, size int64, r sourceRecord) {
	if key.checksum == "" || size <= 0 || v.paths[key.path] {
		return
	}
	if v.paths == nil {
		v.paths = map[string]bool{}
		v.groups = map[string]*matchingGroup{}
	}
	v.paths[key.path] = true
	g := v.groups[key.checksum]
	if g == nil {
		g = &matchingGroup{bytes: size}
		v.groups[key.checksum] = g
	}
	ref := matchingSource{Name: r.label, Path: key.path}
	if r.shot != "" {
		ref.shot, ref.asset = r.shot, shotText(r.asset, "id")
	}
	g.Paths = append(g.Paths, ref)
}

func (g matchingGroup) additional() uint64 { return uint64(len(g.Paths)-1) * uint64(g.bytes) }

func (v verifiedCopies) report(w workspacePage, download bool) *copyReport {
	var groups []matchingGroup
	var extra uint64
	var files int
	for _, g := range v.groups {
		if len(g.Paths) < 2 {
			continue
		}
		groups = append(groups, *g)
		files += len(g.Paths)
		extra += g.additional()
	}
	if len(groups) == 0 {
		return nil
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].additional() == groups[j].additional() {
			return groups[i].Paths[0].Path < groups[j].Paths[0].Path
		}
		return groups[i].additional() > groups[j].additional()
	})
	out := &copyReport{
		Summary: fmt.Sprintf("Identical contents · %d files in %s", files, countLabel(len(groups), "group")),
		Note:    fmt.Sprintf("%s beyond one copy per group, by file size. Shared storage can reduce disk use. Different takes may have their own trims and approvals. Reusing one path counts once. No files were changed.", spaceSize(extra)),
	}
	var data strings.Builder
	c := csv.NewWriter(&data)
	c.UseCRLF = true
	if download {
		c.Write([]string{"Group", "Source", "Relative path", "Bytes per file"})
	}
	truncated := false
	for i, g := range groups {
		for j, r := range g.Paths {
			if download {
				c.Write([]string{fmt.Sprint(i + 1), sheet.Text(r.Name), sheet.Text(r.Path), fmt.Sprint(g.bytes)})
			}
			if i >= 12 || j >= 6 {
				truncated = true
				continue
			}
			if r.shot != "" {
				g.Paths[j].Href = w.takeLink(r.shot, r.asset)
			}
		}
		if i >= 12 {
			continue
		}
		g.Label = fmt.Sprintf("Group %d · %d files · %s each", i+1, len(g.Paths), spaceSize(uint64(g.bytes)))
		g.Paths = g.Paths[:min(6, len(g.Paths))]
		out.Groups = append(out.Groups, g)
	}
	if truncated {
		out.Note += " Showing up to 12 groups and 6 files per group, largest excess first."
	}
	if download {
		c.Flush()
		out.CSV = data.String()
	}
	return out
}

func (r *copyReport) panel() gosx.Node {
	fields := []any{attrs("data-file-result", ""), el("summary", txt(r.Summary)), cls("p", "fine", txt(r.Note))}
	for _, g := range r.Groups {
		group := []any{el("strong", txt(g.Label))}
		for _, item := range g.Paths {
			label := el("span", txt(item.Name))
			if item.Href != "" {
				label = link(item.Name, item.Href, "ready-link")
			}
			group = append(group, el("div", label, cls("span", "fine", txt(item.Path))))
		}
		fields = append(fields, el("article", group...))
	}
	return cls("details", "matching-sources", fields...)
}
