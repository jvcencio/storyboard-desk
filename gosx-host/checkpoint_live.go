package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// A comparison reads exactly the files an offline checkpoint would include.
// Do not take the writer lock or create a temporary archive. Only publish
// results after checking that the saved workspace stayed stable throughout.
func reportWorkspace(ctx context.Context, out io.Writer, archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	previous, err := archiveSource(ctx, z, "Checkpoint")
	if err != nil {
		return err
	}
	reader, err := openInspection(dir)
	if err != nil {
		return err
	}
	defer reader.Close()
	inv, err := comparisonInventory(reader, previous.manifest.Project)
	if err != nil {
		return err
	}
	return compareInventory(ctx, out, previous, reader, inv)
}

func compareInventory(ctx context.Context, out io.Writer, previous comparisonSource, s *ProjectStore, inv checkpointInventory) error {
	if !s.inspect {
		return fmt.Errorf("use a read-only workspace for comparison")
	}
	if e := s.checkReader(); e != nil {
		return e
	}
	c, e := inv.manifest()
	if e != nil {
		return e
	}
	var docs []int
	for i, src := range inv.files {
		if id, ok := strings.CutSuffix(src.name, "/project.json"); ok && projectIDPattern.MatchString(id) {
			docs = append(docs, i)
		}
	}
	if len(docs) == 0 {
		if f, e := s.root.Lstat(storageLockName); e != nil || !f.Mode().IsRegular() {
			return fmt.Errorf("choose the data folder containing the saved Storyboard Desk projects")
		}
	}
	files := make(map[string]checkpointFile, len(c.Files))
	progress := beginTransfer(ctx, "Check saved workspace", float64(inv.bytes))
	for i, src := range inv.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := digestWorkspaceFile(s, src, &c.Files[i], progress); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("could not read stable contents for %q. Try again after saving. %w", src.name, err)
		}
		files[src.name] = c.Files[i]
	}
	current := comparisonSource{label: "Saved workspace", open: func(name string) (io.ReadCloser, error) {
		return s.root.Open(filepath.FromSlash(name))
	}}
	c.health.checkScoutIndex(files)
	if item, ok := files[scoutIndex]; ok {
		if item.Size > maxProjectBytes {
			c.health.warn("Scouting library · index too large to check")
		} else {
			f, err := current.open(item.Name)
			if err != nil {
				return err
			}
			var data bytes.Buffer
			err = verifyStream(io.LimitReader(f, item.Size+1), &data, item)
			f.Close()
			if err != nil {
				return fmt.Errorf("scouting library changed during comparison. Try again after saving")
			}
			c.health.inspectScouts(data.Bytes(), files)
		}
	}
	for _, i := range docs {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := c.Files[i]
		id := strings.TrimSuffix(item.Name, "/project.json")
		if item.Size > maxProjectBytes {
			c.health.warn(fmt.Sprintf("Project %s · project document exceeds the editor size limit", id))
			continue
		}
		f, e := current.open(item.Name)
		if e != nil {
			return e
		}
		var data bytes.Buffer
		e = verifyStream(io.LimitReader(f, item.Size+1), &data, item)
		f.Close()
		if e != nil {
			return fmt.Errorf("project %s changed during comparison. Try again after saving", id)
		}
		c.health.inspectProject(id, data.Bytes(), files)
	}
	current.manifest = c
	var report bytes.Buffer
	heading := fmt.Sprintf("Verified checkpoint %q compared with the saved workspace", previous.manifest.Created)
	// A save while re-reading a changed document can also look like a
	// checksum error. Check the inventory first to distinguish the two.
	reportErr := reportComparison(ctx, &report, heading, [2]comparisonSource{previous, current})
	if err := ctx.Err(); err != nil {
		return err
	}
	now, e := comparisonInventory(s, inv.project)
	if e != nil {
		return e
	}
	if e = inv.compare(now); e != nil {
		return fmt.Errorf("workspace changed during comparison. Try again after saving")
	}
	if e = s.checkReader(); e != nil {
		return e
	}
	if reportErr != nil {
		return reportErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, e = report.WriteTo(out)
	return e
}
