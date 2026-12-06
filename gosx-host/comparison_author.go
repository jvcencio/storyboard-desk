package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

func verifiedFile(f *os.File, want string) error {
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != want {
		return fmt.Errorf("media fingerprint changed for %s", filepath.Base(f.Name()))
	}
	_, err := f.Seek(0, io.SeekStart)
	return err
}

func comparisonAudio(p, shot ProjectDocument) ProjectDocument {
	if audioFirst(p) {
		return lockedPerformance(p, shot, timingForScene(p, shot))
	}
	return object(p, "soundtrack")
}
func takeForComparison(p ProjectDocument, id string) (ProjectDocument, error) {
	for _, s := range list(p, "shots") {
		a, err := findAsset(s, id)
		if err == nil && shotText(a, "kind") == "clip" && shotText(a, "binned_at") == "" {
			return a, nil
		}
	}
	return nil, fmt.Errorf("choose an imported video take")
}
func intField(v url.Values, key string, minVal, maxVal int) (int, error) {
	n, err := strconv.Atoi(v.Get(key))
	if err != nil || n < minVal || n > maxVal {
		return 0, fmt.Errorf("choose a %s between %d and %d", strings.ReplaceAll(key, "_", " "), minVal, maxVal)
	}
	return n, nil
}
func savedPassages(p ProjectDocument) []cutComparison {
	var cs []cutComparison
	_ = json.Unmarshal(p["cut_passages"], &cs)
	return cs
}
func (s *ProjectStore) preparePassage(id, sid string, rev int, v url.Values) (ProjectDocument, error) {
	p, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if documentRevision(p) != rev {
		return nil, ErrRevision
	}
	shot, err := findShot(p, sid)
	if err != nil {
		return nil, err
	}
	track := comparisonAudio(p, shot)
	if track == nil {
		return nil, fmt.Errorf("attach a soundtrack or lock the scene performance first")
	}
	fps, err := intField(v, "fps", 1, 240)
	if err != nil {
		return nil, err
	}
	start, err := intField(v, "start_frame", 0, fps*86400)
	if err != nil {
		return nil, err
	}
	frames, err := intField(v, "frames", 1, fps*86400-start)
	if err != nil {
		return nil, err
	}
	title, question, protect := strings.TrimSpace(v.Get("title")), strings.TrimSpace(v.Get("question")), strings.TrimSpace(v.Get("protect"))
	if title == "" || question == "" {
		return nil, fmt.Errorf("enter a passage title and a review question")
	}
	for _, field := range []string{title, question, protect} {
		if err := validateText(rawValue(field)); err != nil {
			return nil, err
		}
	}
	c := cutComparison{Title: title, Question: question, Protect: protect, FPS: fps, StartFrame: start, EndFrame: start + frames, ShotID: sid, MasterSHA256: shotText(track, "sha256")}
	c.Markers, err = parsePassageMarkers(v.Get("markers"), start, start+frames)
	if err != nil {
		return nil, err
	}
	previous, err := s.loadCutComparison(id)
	if err != nil {
		return nil, err
	}
	if v.Get("carry") == "true" {
		if previous == nil || previous.basis() != v.Get("carry_basis") {
			return nil, fmt.Errorf("the previous comparison changed; reopen it")
		}
		c.PreviousNotes = carryNotes(p, previous)
		if previous.Protect != "" && previous.Protect != protect {
			c.PreviousNotes = append(c.PreviousNotes, priorReviewNote{"Director", "Protected choice", previous.Protect})
		}
	}
	sec := float64(frames) / float64(fps)
	args := []string{"-nostdin", "-loglevel", "error", "-n"}
	for i, k := range []string{"before", "after"} {
		a, err := takeForComparison(p, v.Get(k))
		if err != nil {
			return nil, err
		}
		first, err := intField(v, k+"_frame", 0, fps*86400)
		if err != nil {
			return nil, err
		}
		offset := float64(first) / float64(fps)
		if offset+sec > number(a, "duration_seconds")+.001 {
			return nil, fmt.Errorf("%s clip is shorter than the requested range", k)
		}
		f, err := s.OpenMedia(id, shotText(a, "path"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if err = verifiedFile(f, shotText(a, "sha256")); err != nil {
			return nil, err
		}
		args = append(args, "-ss", fmt.Sprintf("%.9f", offset), "-i", f.Name())
		version := cutVersion{shotText(a, "original_name"), shotText(a, "sha256")}
		if i == 0 {
			c.Before = version
			c.BeforeFrame = first
		} else {
			c.After = version
			c.AfterFrame = first
		}
	}
	if c.Before.SHA256 == c.After.SHA256 && c.BeforeFrame == c.AfterFrame {
		return nil, fmt.Errorf("choose different pictures or source offsets")
	}
	audio, err := s.OpenMedia(id, shotText(track, "path"))
	if err != nil {
		return nil, err
	}
	defer audio.Close()
	if err = verifiedFile(audio, c.MasterSHA256); err != nil {
		return nil, err
	}
	offset := float64(start) / float64(fps)
	if offset >= number(track, "duration_seconds") {
		return nil, fmt.Errorf("the cue begins after the audio ends")
	}
	tmp, err := os.MkdirTemp("", "sbd-compare-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	preview := filepath.Join(tmp, "comparison.mp4")
	// One shared audio stream; audio-first slots may run on into silence.
	audioEnd := math.Min(offset+sec, number(track, "duration_seconds"))
	dur := fmt.Sprintf("%.9f", sec)
	filter := fmt.Sprintf("[0:v]fps=%d,scale=640:640:force_original_aspect_ratio=decrease,pad=640:640:(ow-iw)/2:(oh-ih)/2,setsar=1[a];[1:v]fps=%d,scale=640:640:force_original_aspect_ratio=decrease,pad=640:640:(ow-iw)/2:(oh-ih)/2,setsar=1[b];[a][b]hstack[v];[2:a]atrim=start=%.9f:end=%.9f,asetpts=PTS-STARTPTS,apad,atrim=duration=%s[audio]", fps, fps, offset, audioEnd, dur)
	args = append(args, "-i", audio.Name(), "-filter_complex_threads", "2", "-filter_complex", filter, "-map", "[v]", "-map", "[audio]", "-t", dur, "-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", preview)
	if _, err = runMedia(5*time.Minute, "ffmpeg", args...); err != nil {
		return nil, err
	}
	info, err := probeVideo(preview)
	if err != nil {
		return nil, err
	}
	if number(info, "audio_tracks") != 1 || math.Abs(number(info, "duration_seconds")-sec) > .51/float64(fps) {
		return nil, fmt.Errorf("the comparison does not cover the requested passage")
	}
	f, err := os.Open(preview)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, err
	}
	c.PreviewSHA256 = fmt.Sprintf("%x", h.Sum(nil))
	c.AudioSHA256 = c.MasterSHA256
	if err = c.validate(); err != nil {
		return nil, err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, err
	}
	return s.mutate(id, rev, func(p ProjectDocument) error {
		dir, err := projectDirectory(s.root, id)
		if err != nil {
			return err
		}
		defer dir.Close()
		if _, err = copyImportedFile(dir, c.previewPath(), f, n); err != nil {
			return err
		}
		cs := savedPassages(p)
		keep := func(item cutComparison) {
			for i, old := range cs {
				if old.basis() == item.basis() {
					cs[i] = item
					return
				}
			}
			cs = append(cs, item)
		}
		if previous != nil {
			keep(*previous)
		}
		keep(c)
		p["cut_passages"], p["active_passage"] = rawValue(cs), rawValue(c.basis())
		return nil
	})
}
func (s *ProjectStore) switchPassage(id string, rev int, basis string) (ProjectDocument, error) {
	return s.mutate(id, rev, func(p ProjectDocument) error {
		for _, c := range savedPassages(p) {
			if c.basis() == basis {
				p["active_passage"] = rawValue(basis)
				return nil
			}
		}
		return fmt.Errorf("choose a saved comparison")
	})
}
func (w workspacePage) passageSetup() gosx.Node {
	cs := savedPassages(w.project)
	history := []any{el("summary", txt("Saved comparisons"))}
	for _, c := range cs {
		f := w.controls("/comparison-open")
		history = append(history, el("form", append(f, hidden("basis", c.basis()), button(c.Title))...))
	}
	f := w.form("/comparison-create")
	fields := f.controls()
	opts := []any{el("option", attrs("value", ""), txt("Choose a clip"))}
	for _, s := range w.shots {
		for _, a := range list(s, "assets") {
			if shotText(a, "kind") == "clip" && shotText(a, "binned_at") == "" {
				opts = append(opts, el("option", attrs("value", shotText(a, "id")), txt(shotText(s, "title")+" · "+shotText(a, "original_name")+fmt.Sprintf(" · take %.0f", number(a, "take")))))
			}
		}
	}
	for _, k := range []string{"before", "after"} {
		label := "A · Previous"
		if k == "after" {
			label = "B · Candidate"
		}
		fields = append(fields, el("label", txt(label), el("select", append([]any{attrs("name", k)}, opts...)...)), f.field(label+" source start frame", k+"_frame", "0", "number"))
	}
	cue := 0.0
	if audioFirst(w.project) {
		cue = timingForScene(w.project, w.shot).start
	}
	fields = append(fields, f.field("Cue markers (one master frame | label per line)", "markers", "", "textarea"))
	if w.comparison != nil {
		fields = append(fields, hidden("carry_basis", w.comparison.basis()), f.field("Carry open findings and protected choices from "+w.comparison.Title, "carry", "true", "checkbox"))
	}
	fields = append(fields, f.field("Title", "title", shotText(w.shot, "title"), "text"), f.field("Creative question", "question", "", "text"), f.field("What should survive the edit?", "protect", "", "text"), f.field("Comparison frames per second", "fps", "24", "number"), f.field("Start frame in the shared audio", "start_frame", fmt.Sprint(int(math.Round(cue*24))), "number"), f.field("Length in frames", "frames", fmt.Sprint(max(1, int(math.Round(number(w.shot, "duration")*24)))), "number"), button("Build A/B preview"))
	if audioFirst(w.project) && len(w.shots) > 1 {
		var choices []any
		for _, sh := range w.shots {
			choices = append(choices, link(shotText(sh, "title"), w.href("compare", shotText(sh, "id")), "button secondary"))
		}
		fields = append([]any{fields[0], el("details", el("summary", txt("Audio cue from "+shotText(w.shot, "title"))), cls("div", "button-row", choices...))}, fields[1:]...)
	}
	heading := el("summary", txt("Create a comparison"))
	setup := el("details", heading, el("p", txt("Choose two imported clips. Both play against the same soundtrack or locked scene recording.")), el("form", fields...))
	if w.comparison == nil {
		setup = el("section", el("h2", txt("Compare cuts")), el("p", txt("Choose two imported clips and one shared audio cue.")), el("form", fields...))
	}
	return cls("section", "paper", setup, el("details", history...))
}
