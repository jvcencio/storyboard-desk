package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"m31labs.dev/gosx"
)

type projectSpace struct {
	id             string
	trial, exports uint64
	files          int
}

func (p projectSpace) payload() uint64 { return p.trial + p.exports }

type spaceEstimate struct {
	total, shared, scouting, free uint64
	count                         int
	freeKnown                     bool
	projects                      []projectSpace
	problem                       string
}

// A size estimate follows the inclusion rules of the actual copy tools.
// It never reads the contents of the files or takes the editor's owner lock.
func estimateWorkspace(ctx context.Context, s *ProjectStore, boards map[string]*projectOverview) *spaceEstimate {
	fail := func(message string) *spaceEstimate { return &spaceEstimate{problem: message} }
	reader, e := openInspection(s.path)
	if e != nil {
		return fail("Could not open this workspace for a size estimate.")
	}
	defer reader.Close()
	if !os.SameFile(reader.identity, s.identity) {
		return fail("The workspace folder changed. Reopen it before estimating sizes.")
	}
	inv, e := inventoryTreeContext(ctx, reader.root, workspaceScope)
	if e != nil {
		return fail("Could not measure a complete checkpoint. " + e.Error())
	}
	report := countSpace(inv, boards)
	current, e := inventoryTreeContext(ctx, reader.root, workspaceScope)
	if e != nil || inv.compare(current) != nil || reader.checkReader() != nil || len(report.projects) != len(boards) {
		return fail("The saved workspace changed during measurement. Wait for any saves to finish and measure again.")
	}
	if parent, e := trialParent(reader, os.TempDir()); e == nil {
		report.free, e = storageFree(parent)
		report.freeKnown = e == nil
	}
	return report
}

func countSpace(inv checkpointInventory, boards map[string]*projectOverview) *spaceEstimate {
	report := &spaceEstimate{total: inv.bytes, count: len(inv.files)}
	byID := map[string]*projectSpace{}
	for _, f := range inv.files {
		id, rest, _ := strings.Cut(f.name, "/")
		if rest == "project.json" && boards[id] != nil {
			byID[id] = &projectSpace{id: id}
		}
	}
	for _, f := range inv.files {
		id, rest, _ := strings.Cut(f.name, "/")
		p := byID[id]
		size := uint64(f.info.Size())
		switch {
		case p != nil && includeProjectPath(rest, false, trialScope):
			p.trial += size
			p.files++
		case p != nil && includeProjectPath(rest, false, projectScope):
			p.exports += size
			p.files++
		case strings.HasPrefix(f.name, "media/scouting/"):
			report.scouting += size
		default:
			report.shared += size
		}
	}
	for _, p := range byID {
		report.projects = append(report.projects, *p)
	}
	sort.Slice(report.projects, func(i, j int) bool {
		a, b := report.projects[i], report.projects[j]
		if a.payload() == b.payload() {
			return a.id < b.id
		}
		return a.payload() > b.payload()
	})
	return report
}

func spaceSize(n uint64) string {
	if n >= 1<<40 {
		return fmt.Sprintf("%.2f TiB", float64(n)/(1<<40))
	}
	if n >= 1<<30 {
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
	return exportSize(int64(n))
}

func (w workspacePage) spacePanel(names map[string]projectLabel) gosx.Node {
	base := "/?view=overview&show=" + url.QueryEscape(w.readinessFilter)
	check := base + "&sizes=1#workspace-space"
	if w.space == nil {
		return cls("div", "space-link", link("Estimate copy sizes", check, "ready-link"), cls("span", "fine", txt("Compare trial and checkpoint sizes for all projects.")))
	}
	report := w.space
	items := []any{attrs("id", "workspace-space"), cls("div", "readiness-head", el("h2", txt("Copy sizes")), cls("div", "move-confirm", link("Measure again", check, "ready-link"), link("Hide sizes", base+"#overview", "ready-link")))}
	if report.problem != "" {
		items = append(items, cls("p", "needs-work", attrs("role", "alert"), txt(report.problem)))
		return cls("section", "paper space-panel", items...)
	}
	free := "Unavailable"
	if report.freeKnown {
		free = spaceSize(report.free)
	}
	amount := func(label, value string) gosx.Node {
		return el("div", cls("span", "fine", txt(label)), el("strong", txt(value)))
	}
	items = append(items,
		cls("div", "space-totals", amount("Full workspace", spaceSize(report.total)), amount("Scouting", spaceSize(report.scouting)), amount("Other workspace files", spaceSize(report.shared)), amount("Free for temporary copies", free)),
		cls("p", "fine", txt(countLabel(report.count, "file")+" across the workspace. Estimates count file contents only. Leave room for ZIP and filesystem overhead. The download and its temporary copy can both occupy space.")))
	if len(report.projects) > 0 {
		items = append(items, cls("p", "fine", txt("All readable boards, largest project first. Trials include the board and its media. Project checkpoints also include exports.")))
	}
	for _, row := range report.projects {
		note := ""
		if report.freeKnown {
			switch {
			case row.trial >= report.free:
				note = "Too little temporary space for a trial"
			case row.payload() >= report.free:
				note = "Too little temporary space for this ZIP"
			case row.payload() >= report.free-row.payload():
				note = "Allow space on a second drive for the download"
			}
		}
		items = append(items, cls("article", "space-row", attrs("id", "space-"+row.id),
			el("div", names[row.id].link(pageURL(row.id, "readiness", "", "")+"#readiness", "ready-link"), cls("span", "fine", txt(countLabel(row.files, "file"))), cls("span", "needs-work", txt(note))),
			amount("Trial copy", spaceSize(row.trial)), amount("Exports", spaceSize(row.exports)), amount("Project checkpoint", spaceSize(row.payload()))))
	}
	items = append(items, cls("p", "fine", txt("Other workspace files include jobs and files outside readable project copies. Runtime files and owner locks are excluded. Measuring sizes does not verify contents.")))
	return cls("section", "paper space-panel", items...)
}
