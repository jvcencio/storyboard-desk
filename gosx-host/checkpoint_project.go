package main

import (
	"fmt"
	"io"
	"strings"
)

// A single-project checkpoint includes exported deliveries as well as the
// board and all takes. Never traverse other projects or workspace queues.
func includeProjectPath(name string, folder bool, scope inventoryScope) bool {
	switch name {
	case "project.json":
		return !folder
	case "media":
		return folder
	case "exports":
		return folder && scope == projectScope
	}
	return strings.HasPrefix(name, "media/") || scope == projectScope && strings.HasPrefix(name, "exports/")
}

func projectCheckpointPath(id, name string, folder bool) bool {
	if name == id {
		return folder
	}
	rel, ok := strings.CutPrefix(name, id+"/")
	return ok && includeProjectPath(rel, folder, projectScope)
}

func comparisonInventory(reader *ProjectStore, id string) (checkpointInventory, error) {
	if id != "" {
		return inventoryProject(reader, id)
	}
	return inventoryTree(reader.root, workspaceScope)
}

func inventoryProject(reader *ProjectStore, id string) (checkpointInventory, error) {
	var result checkpointInventory
	if !reader.inspect {
		return result, fmt.Errorf("use a read-only source for a project checkpoint")
	}
	if e := reader.checkReader(); e != nil {
		return result, e
	}
	dir, e := projectDirectory(reader.root, id)
	if e != nil {
		return result, fmt.Errorf("cannot open saved project %q: %w", id, e)
	}
	defer dir.Close()
	inv, e := inventoryTree(dir, projectScope)
	if e != nil {
		return result, e
	}
	inv.project = id
	inv.identity, e = dir.Stat(".")
	if e != nil {
		return result, e
	}
	for i := range inv.folders {
		inv.folders[i] = id + "/" + inv.folders[i]
	}
	inv.folders = append([]string{id}, inv.folders...)
	for i := range inv.files {
		inv.files[i].name = id + "/" + inv.files[i].name
	}
	return inv, reader.checkReader()
}

func saveProjectCheckpoint(dir, id, dest string, in io.Reader, out io.Writer) error {
	reader, e := openInspection(dir)
	if e != nil {
		return e
	}
	defer reader.Close()
	if id == ":pick" {
		id, e = pickSavedProject(reader, in, out)
		if e != nil || id == "" {
			return e
		}
	}
	inv, e := inventoryProject(reader, id)
	if e != nil {
		return e
	}
	// Read the saved title and revision only after recording the identity of
	// project.json. An intervening editor save invalidates the whole attempt.
	p, e := reader.Load(id)
	if e != nil {
		return e
	}
	fmt.Fprintf(out, "Saving %q · revision %d · %d files · %.1f MiB\n", shotText(p, "title"), documentRevision(p), len(inv.files), float64(inv.bytes)/(1<<20))
	ctx, stop := terminalTransfer(out)
	defer stop()
	c, e := saveCheckpointContext(ctx, reader, inv, dest)
	if e != nil {
		return fmt.Errorf("could not finish project checkpoint. If a save interrupted the copy, try again after saving. %w", e)
	}
	fmt.Fprintf(out, "Verified project checkpoint · %s · %s\n", c.Project, countLabel(len(c.Files), "file"))
	c.health.print(out)
	return nil
}
