package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
)

type songUndo struct {
	revision, slot int
	key, previous  string
}

func songSwitchKey(p ProjectDocument, slot int) string {
	return snapshotHash(shotText(p, "id"), documentRevision(p), slot, p["soundtrack"], p["soundtrack_history"])
}

func (h *workspaceHandler) previousSong(p ProjectDocument) *songUndo {
	h.takeUndoMu.Lock()
	last := h.songEdits[shotText(p, "id")]
	h.takeUndoMu.Unlock()
	if last != nil && last.revision == documentRevision(p) && last.key == songSwitchKey(p, last.slot) {
		return last
	}
	return nil
}

func (s *ProjectStore) verifySong(ctx context.Context, id string, track ProjectDocument) error {
	key := sourceKey(track)
	if !key.valid() || len(key.checksum) != 64 || number(track, "duration_seconds") <= 0 {
		return fmt.Errorf("choose a recording with a saved checksum and duration")
	}
	var probed bool
	var formatError error
	reason := verifyLocalSource(ctx, key, func() (*os.File, error) {
		f, e := s.OpenMedia(id, key.path)
		if e != nil {
			return nil, e
		}
		if !probed {
			probed = true
			info, e := readPCM(f)
			if e == nil && math.Abs(number(info, "duration_seconds")-number(track, "duration_seconds")) > .001 {
				e = fmt.Errorf("the WAV duration differs from its saved length")
			}
			if e != nil {
				formatError = e
				f.Close()
				return nil, e
			}
		}
		return f, nil
	}, make([]byte, 256<<10), nil)
	if formatError != nil {
		return formatError
	}
	if reason != "" {
		return fmt.Errorf("could not verify the WAV · %s", reason)
	}
	return ctx.Err()
}

// Move an existing WAV to the current slot. Keep the displaced recording
// at the end of history. Undo uses the original position so all other
// versions, cues, sections and unknown document fields stay intact.
func (h *workspaceHandler) changeSong(ctx context.Context, id string, rev int, v url.Values, undo bool) (ProjectDocument, error) {
	if !h.store.lab || h.store.inspect {
		return nil, fmt.Errorf("switch recordings in a trial")
	}
	p, e := h.store.Load(id)
	if e != nil {
		return nil, e
	}
	if documentRevision(p) != rev {
		return nil, ErrRevision
	}
	current, e := soundtrack(p, nil)
	if e != nil {
		return nil, e
	}
	slot, err := strconv.Atoi(v.Get("slot"))
	var history []ProjectDocument
	if json.Unmarshal(p["soundtrack_history"], &history) != nil {
		return nil, fmt.Errorf("the saved recording list could not be read")
	}
	for _, track := range history {
		if track == nil {
			return nil, fmt.Errorf("the saved recording list contains an unreadable entry")
		}
	}
	if err != nil || slot < 1 || slot > len(history) || v.Get("switch_key") != songSwitchKey(p, slot) {
		return nil, fmt.Errorf("preview this recording again before switching")
	}
	index := slot - 1
	if undo {
		last := h.previousSong(p)
		if last == nil || last.slot != slot {
			return nil, fmt.Errorf("this switch is no longer the latest edit")
		}
		index = len(history) - 1
	}
	next := history[index]
	if shotText(next, "path") == shotText(current, "path") {
		return nil, fmt.Errorf("that file is already current")
	}
	for _, t := range []ProjectDocument{next, current} {
		if e = h.store.verifySong(ctx, id, t); e != nil {
			return nil, fmt.Errorf("%s · %w", shotText(t, "original_name"), e)
		}
	}
	history = slices.Delete(history, index, index+1)
	if undo {
		history = slices.Insert(history, slot-1, current)
	} else {
		history = append(history, current)
	}
	updated, e := h.store.mutate(id, rev, func(doc ProjectDocument) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !boolean(doc, "music_video") || songSwitchKey(doc, slot) != v.Get("switch_key") {
			return ErrRevision
		}
		doc["soundtrack_history"], doc["soundtrack"] = rawValue(history), rawValue(next)
		return nil
	})
	if e != nil {
		return nil, e
	}
	h.takeUndoMu.Lock()
	defer h.takeUndoMu.Unlock()
	if h.songEdits == nil {
		h.songEdits = map[string]*songUndo{}
	}
	if last := h.songEdits[id]; last == nil || last.revision <= rev {
		if undo {
			delete(h.songEdits, id)
		} else {
			h.songEdits[id] = &songUndo{documentRevision(updated), slot, songSwitchKey(updated, slot), shotText(current, "original_name")}
		}
	}
	return updated, nil
}
