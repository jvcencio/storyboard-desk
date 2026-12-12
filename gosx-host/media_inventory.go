package main

import (
	"fmt"
	"io/fs"
	"iter"
	"strings"
)

type sourceRecord struct {
	asset ProjectDocument
	label string
	shot  string
}

type sourceID struct {
	path, checksum string
	size           int64
}

func sourceKey(a ProjectDocument) sourceID {
	return sourceID{shotText(a, "path"), strings.ToLower(shotText(a, "sha256")), int64(number(a, "bytes"))}
}

func (id sourceID) valid() bool {
	return strings.HasPrefix(id.path, "media/") && fs.ValidPath(id.path) && !strings.ContainsAny(id.path, "\\:\x00")
}

func (id sourceID) checkSize(n int64) string {
	if n == 0 {
		return "Empty file"
	}
	if id.size > 0 && id.size != n {
		return "Size changed"
	}
	return ""
}

func (id sourceID) checkHash(actual string) string {
	if id.checksum == "" {
		return "No saved checksum"
	}
	if id.checksum != actual {
		return "Contents changed"
	}
	return ""
}

// Placements reuse the original media file. Check identical references once
// while keeping conflicting saved checksums visible as separate problems.
func sourceRecords(p ProjectDocument, shots []ProjectDocument) iter.Seq[sourceRecord] {
	return func(yield func(sourceRecord) bool) {
		seen := map[sourceID]bool{}
		visit := func(r sourceRecord) bool {
			key := sourceKey(r.asset)
			if key.path != "" && seen[key] {
				return true
			}
			seen[key] = true
			return yield(r)
		}
		if track := object(p, "soundtrack"); track != nil && !visit(sourceRecord{track, "Soundtrack", ""}) {
			return
		}
		for i, track := range list(p, "soundtrack_history") {
			if !visit(sourceRecord{track, fmt.Sprintf("Earlier soundtrack %d · %s", i+1, shotText(track, "original_name")), ""}) {
				return
			}
		}
		// Check dependencies saved with a release even if they have since
		// disappeared from the list of available masters. Shared files are
		// verified once unless the recorded size or hash disagrees.
		releaseFile := func(a ProjectDocument, group string) bool {
			return visit(sourceRecord{a, group + " · " + shotText(a, "role") + " · " + shotText(a, "original_name"), ""})
		}
		for _, v := range list(p, "release_masters") {
			for _, a := range list(v, "files") {
				if !releaseFile(a, "Release "+shotText(v, "version")) {
					return
				}
			}
		}
		for _, a := range list(p, "release_files") {
			if !releaseFile(a, "Release file") {
				return
			}
		}
		for _, ref := range list(p, "visual_references") {
			if !visit(sourceRecord{ref, "Visual reference · " + shotText(ref, "title"), ""}) {
				return
			}
		}
		for _, take := range list(p, "scene_audio_takes") {
			if !visit(sourceRecord{take, "Scene audio · " + shotText(take, "scene"), ""}) {
				return
			}
		}
		for i, shot := range shots {
			sid := shotText(shot, "id")
			for _, a := range list(shot, "assets") {
				kind := shotText(a, "kind")
				name := fmt.Sprintf("%03d · %s · %s %g", (i+1)*10, shotText(shot, "title"), kind, number(a, "take"))
				if shotText(a, "binned_at") != "" {
					name += " · binned"
				} else if shotText(shot, "selected_"+kind) == shotText(a, "id") {
					name += " · selected"
				}
				if !visit(sourceRecord{a, name, sid}) {
					return
				}
			}
		}
	}
}
