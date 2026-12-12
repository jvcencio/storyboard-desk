package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

// No source project or path is accepted. The chosen recording is part of
// revision one, including cues which share a shot with an earlier marker.
type draftAudio struct {
	ctx            context.Context
	src            io.Reader
	size, duration int64
	name, hash     string
	cues           []audition.Cue
}

func (a *draftAudio) attach(dir *os.Root, p ProjectDocument) error {
	id, err := newStorageID()
	if err != nil {
		return err
	}
	rel := "media/soundtrack/" + id + ".wav"
	sum, err := copyImportedFile(dir, rel, mediaReader{ctx: a.ctx, file: a.src}, a.size)
	if err != nil {
		return err
	}
	if sum != a.hash {
		return fmt.Errorf("The WAV differs from the audition. Choose the file again and preview your shots.")
	}
	track, err := probePCM(filepath.Join(dir.Name(), rel))
	if err != nil {
		return err
	}
	if audition.Millis(number(track, "duration_seconds")) != a.duration {
		return fmt.Errorf("The WAV duration differs from the shot preview. Check the file and try again.")
	}
	track["id"], track["path"], track["bytes"] = rawValue(id), rawValue(rel), rawValue(a.size)
	track["sha256"], track["original_name"], track["at"] = rawValue(sum), rawValue(a.name), rawValue(stamp())
	cues := make([]ProjectDocument, 0, len(a.cues))
	for _, marker := range a.cues {
		c, err := newSongCue(track, marker.Label, float64(marker.At)/1000, nil)
		if err != nil {
			return err
		}
		cues = append(cues, c)
	}
	p["soundtrack"], p["music_cues"] = rawValue(track), rawValue(cues)
	return nil
}

func (h *workspaceHandler) createSongBoard(w http.ResponseWriter, r *http.Request) {
	if h.store == nil || !h.store.lab || h.store.inspect {
		http.NotFound(w, r)
		return
	}
	fail := func(msg string) {
		http.Error(w, msg+"\nReturn to your audition tab to continue.", http.StatusBadRequest)
	}
	r.Body = http.MaxBytesReader(w, r.Body, audition.MaxWaveBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		fail("Choose one PCM WAV up to 64 MiB.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	v := r.PostForm
	if subtle.ConstantTimeCompare([]byte(v.Get("csrf")), []byte(h.csrf)) != 1 {
		http.Error(w, "Invalid token", http.StatusForbidden)
		return
	}
	a := &draftAudio{ctx: r.Context(), hash: v.Get("sha256")}
	a.duration, _ = strconv.ParseInt(v.Get("duration_ms"), 10, 64)
	minMS, _ := strconv.ParseInt(v.Get("minimum_ms"), 10, 64)
	labels := v.Get("labels") == "true"
	raw := v.Get("markers")
	if len(a.hash) != 64 || len(raw) > 512<<10 || !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &a.cues) != nil || len(a.cues) > 500 {
		fail("Check the WAV and preview up to 500 cues.")
		return
	}
	for i, c := range a.cues {
		if !labels {
			a.cues[i].Label = fmt.Sprintf("Cue %03d", i+1)
		} else if strings.TrimSpace(c.Label) == "" || strings.ContainsAny(c.Label, "\x00\n\r") || utf8.RuneCountInString(c.Label) > 100 {
			fail(fmt.Sprintf("Use a label of 1–100 characters for cue %d or turn off labels.", i+1))
			return
		}
	}
	draft, err := audition.DraftBoard(a.duration, minMS, a.cues, v.Get("aspect"), labels)
	if err != nil {
		fail(err.Error())
		return
	}
	if key := v.Get("example"); key != "" {
		score := labScores[key]
		if score == nil || h.store.labSample == "" || len(r.MultipartForm.File) != 0 {
			fail("Choose a lab example again.")
			return
		}
		data := score()
		a.src, a.size = bytes.NewReader(data), int64(len(data))
		a.name = map[string]string{"/lab-audio/first-light.wav": "First light.wav", "/lab-audio/river-pulse.wav": "River pulse.wav"}[key]
	} else {
		files := r.MultipartForm.File["recording"]
		if len(r.MultipartForm.File) != 1 || len(files) != 1 || files[0].Size <= 0 || files[0].Size > audition.MaxWaveBytes {
			fail("Choose one PCM WAV up to 64 MiB.")
			return
		}
		a.name = filepath.Base(strings.ReplaceAll(files[0].Filename, "\\", "/"))
		if !strings.EqualFold(filepath.Ext(a.name), ".wav") || strings.ContainsAny(a.name, "\x00\n\r") || len(a.name) > 512 {
			fail("Choose a WAV with a short filename.")
			return
		}
		f, e := files[0].Open()
		if e != nil {
			fail("Could not read the WAV.")
			return
		}
		defer f.Close()
		a.src, a.size = f, files[0].Size
	}
	template := ProjectDocument{}
	for k, value := range draft.Template() {
		template[k] = rawValue(value)
	}
	template["title"] = rawValue(strings.TrimSuffix(a.name, filepath.Ext(a.name)) + " · Song board")
	created, err := h.store.createTemplate(template, a)
	if err != nil {
		fail(err.Error())
		return
	}
	http.Redirect(w, r, pageURL(shotText(created, "id"), "music", "", "")+"#song-cues", http.StatusSeeOther)
}
