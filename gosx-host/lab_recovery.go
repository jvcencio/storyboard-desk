package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type recoveredFile struct {
	item checkpointFile
	from string
}

type mediaMatch struct {
	name     string // destination relative to the workspace
	source   checkpointFile
	archived *zip.File
}

// Trust only the checksums in this saved revision. Do not cross project
// boundaries even when another project contains a matching file. Refuse
// conflicting references instead of guessing which one the user intended.
func mediaRecoveryPlan(id string, p projectSnapshot, files map[string]checkpointFile, c checkpoint, entries map[string]*zip.File) []mediaMatch {
	wanted := map[string]sourceID{}
	var order []string
	for r := range sourceRecords(p.document, p.shots) {
		k := sourceKey(r.asset)
		if !k.valid() || !checkpointPath(k.path) {
			continue
		}
		name := id + "/" + k.path
		if other, ok := wanted[name]; ok {
			if other != k {
				wanted[name] = sourceID{}
			}
			continue
		}
		order = append(order, name)
		wanted[name] = k
	}
	sources := map[string]mediaMatch{}
	candidate := func(f checkpointFile, entry *zip.File) {
		if !strings.HasPrefix(f.Name, id+"/media/") || f.Size <= 0 {
			return
		}
		// Current files are indexed first. Prefer those to the archive,
		// then break ties within a source by relative path.
		if prev, ok := sources[f.Hash]; ok && (prev.archived == nil && entry != nil || prev.source.Name <= f.Name) {
			return
		}
		sources[f.Hash] = mediaMatch{source: f, archived: entry}
	}
	for name, item := range files {
		item.Name = name
		candidate(item, nil)
	}
	for _, item := range c.Files {
		if entry := entries[item.Name]; entry != nil {
			candidate(item, entry)
		}
	}
	var plan []mediaMatch
	for _, name := range order {
		k := wanted[name]
		if len(k.checksum) != 64 || files[name].Hash == k.checksum {
			continue
		}
		m, ok := sources[k.checksum]
		if !ok || k.checkSize(m.source.Size) != "" {
			continue
		}
		m.name = name
		plan = append(plan, m)
	}
	return plan
}

// The caller has already isolated and checked the entire source snapshot.
// All reads of current media and all writes below use that fresh copy. There
// is no handle to the original workspace and no write access to a checkpoint.
func recoverTrialMedia(ctx context.Context, parent, id string, p projectSnapshot, files map[string]checkpointFile, archive string, out io.Writer) ([]recoveredFile, error) {
	var c checkpoint
	var entries map[string]*zip.File
	if archive != ":local" {
		fmt.Fprintln(out, "Verifying the checkpoint before looking for matching media…")
		z, e := zip.OpenReader(archive)
		if e != nil {
			return nil, e
		}
		defer z.Close()
		c, entries, e = verifyCheckpointContext(ctx, z)
		if e != nil {
			return nil, e
		}
		if entries[id+"/project.json"] == nil {
			return nil, fmt.Errorf("this project is absent from the checkpoint. Choose an earlier copy of the same project or use local media only")
		}
	}
	plan := mediaRecoveryPlan(id, p, files, c, entries)
	if len(plan) == 0 {
		return nil, nil
	}
	var size uint64
	for _, m := range plan {
		if ^uint64(0)-size < uint64(m.source.Size) {
			return nil, fmt.Errorf("media recovery size overflow")
		}
		size += uint64(m.source.Size)
	}
	if e := checkpointSpace(parent, size); e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(parent)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	// Keep damaged copies outside the trial workspace. Move all of them
	// first, since swapped files can be each other's recovery source.
	held := map[string]string{}
	progress := beginTransfer(ctx, "Recover and check media", float64(size))
	if e = root.Mkdir("held", 0700); e != nil {
		return nil, e
	}
	for i, m := range plan {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if _, exists := files[m.name]; !exists {
			continue
		}
		was := filepath.FromSlash("workspace/" + m.name)
		name := filepath.Join("held", fmt.Sprintf("%06d", i+1))
		if e = root.Rename(was, name); e != nil {
			return nil, e
		}
		held[m.name] = name
		fmt.Fprintf(out, "Held trial copy of %q at %q\n", m.name, filepath.Join(parent, name))
	}
	var recovered []recoveredFile
	for _, m := range plan {
		var in io.ReadCloser
		origin := "project copy"
		if m.archived != nil {
			origin = "checkpoint"
			in, e = m.archived.Open()
		} else {
			from := held[m.source.Name]
			if from == "" {
				from = filepath.FromSlash("workspace/" + m.source.Name)
			}
			in, e = root.Open(from)
		}
		if e != nil {
			return nil, e
		}
		item := m.source
		item.Name = "workspace/" + m.name
		e = restoreVerifiedFile(progress, root, item, in)
		in.Close()
		if e != nil {
			return nil, e
		}
		item.Name = strings.TrimPrefix(m.name, id+"/")
		files[m.name] = item
		recovered = append(recovered, recoveredFile{item, origin})
		fmt.Fprintf(out, "Recovered %q from %s · %q · SHA-256 matched\n", m.name, origin, m.source.Name)
	}
	return recovered, nil
}
