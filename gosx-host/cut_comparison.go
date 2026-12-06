package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"m31labs.dev/gosx"
)

const comparisonFolder = "media/comparisons/"

type cutVersion struct {
	Label  string `json:"label"`
	SHA256 string `json:"sha256"`
}

type comparisonMarker struct {
	Label string `json:"label"`
	Frame int    `json:"frame"`
}

type priorReviewNote struct {
	Reviewer string `json:"reviewer"`
	Evidence string `json:"evidence"`
	Note     string `json:"note"`
}

// Both pictures in the prepared screening clip share one sample clock.
// All frame numbers refer to the original master, with an exclusive end.
type cutComparison struct {
	ShotID        string             `json:"shot_id,omitempty"`
	MasterSHA256  string             `json:"master_sha256,omitempty"`
	BeforeFrame   int                `json:"before_frame,omitempty"`
	AfterFrame    int                `json:"after_frame,omitempty"`
	Title         string             `json:"title"`
	Question      string             `json:"question"`
	Before        cutVersion         `json:"before"`
	After         cutVersion         `json:"after"`
	AudioSHA256   string             `json:"audio_sha256"`
	PreviewSHA256 string             `json:"preview_sha256"`
	FPS           int                `json:"fps"`
	StartFrame    int                `json:"start_frame"`
	EndFrame      int                `json:"end_frame"`
	Markers       []comparisonMarker `json:"markers"`
	Protect       string             `json:"protect"`
	PreviousNotes []priorReviewNote  `json:"previous_notes"`
	Reviews       []priorReviewNote  `json:"reviews,omitempty"`
}

func (c cutComparison) basis() string {
	identity := fmt.Sprintf("%s/%s/%s/%s/%d/%d/%d", c.Before.SHA256, c.After.SHA256, c.AudioSHA256, c.PreviewSHA256, c.FPS, c.StartFrame, c.EndFrame)
	if c.ShotID != "" {
		identity += pythonDigest([]any{c.ShotID, c.MasterSHA256, c.BeforeFrame, c.AfterFrame, c.Question, c.Protect, c.Markers, c.PreviousNotes})
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))
}

func (c cutComparison) previewPath() string { return comparisonFolder + c.PreviewSHA256 + ".mp4" }

func (c cutComparison) validate() error {
	if c.Title == "" || c.Before.Label == "" || c.After.Label == "" || c.FPS < 1 || c.FPS > 240 || c.StartFrame < 0 || c.EndFrame <= c.StartFrame || c.EndFrame > c.FPS*86400 {
		return fmt.Errorf("invalid comparison labels or passage timing")
	}
	for _, hash := range []string{c.Before.SHA256, c.After.SHA256, c.AudioSHA256, c.PreviewSHA256} {
		if decoded, err := hex.DecodeString(hash); err != nil || len(decoded) != sha256.Size || hash != strings.ToLower(hash) {
			return fmt.Errorf("invalid comparison fingerprint")
		}
	}
	for _, marker := range c.Markers {
		if marker.Label == "" || marker.Frame < c.StartFrame || marker.Frame >= c.EndFrame {
			return fmt.Errorf("comparison cue is outside the passage")
		}
	}
	return nil
}

func (s *ProjectStore) loadCutComparison(id string) (*cutComparison, error) {
	p, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if active := shotText(p, "active_passage"); active != "" {
		for _, c := range savedPassages(p) {
			if c.basis() == active {
				return &c, c.validate()
			}
		}
		return nil, fmt.Errorf("saved comparison unavailable")
	}
	f, err := s.OpenMedia(id, comparisonFolder+"passage.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxManifest = 128 << 10
	data, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil {
		return nil, err
	}
	var c cutComparison
	if len(data) > maxManifest || json.Unmarshal(data, &c) != nil {
		return nil, fmt.Errorf("cannot read the cut comparison manifest")
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

var comparisonDecisions = []string{"Approve revised cut", "Request another pass", "Keep previous cut", "Defer decision"}

func (s *ProjectStore) saveComparisonDecision(id string, revision int, basis, decision, note string) (ProjectDocument, error) {
	if !containsField(comparisonDecisions, decision) {
		return nil, fmt.Errorf("choose a review decision")
	}
	if err := validateText(rawValue(note)); err != nil {
		return nil, err
	}
	c, err := s.loadCutComparison(id)
	if err != nil {
		return nil, err
	}
	if c == nil || c.basis() != basis {
		return nil, fmt.Errorf("comparison changed; reopen it before saving")
	}
	f, err := s.OpenMedia(id, c.previewPath())
	if err != nil {
		return nil, fmt.Errorf("comparison clip unavailable: %w", err)
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != c.PreviewSHA256 {
		return nil, fmt.Errorf("comparison clip fingerprint changed; review the correct clip before saving")
	}
	return s.mutate(id, revision, func(p ProjectDocument) error {
		if c.MasterSHA256 != "" && decision == "Approve revised cut" {
			shot, e := findShot(p, c.ShotID)
			if e != nil || shotText(comparisonAudio(p, shot), "sha256") != c.MasterSHA256 {
				return fmt.Errorf("locked audio changed; prepare the comparison again")
			}
		}
		history := list(p, "cut_review_history")
		history = append(history, ProjectDocument{
			"basis": rawValue(basis), "before": rawValue(c.Before), "after": rawValue(c.After),
			"fps": rawValue(c.FPS), "start_frame": rawValue(c.StartFrame), "end_frame": rawValue(c.EndFrame),
			"audio_sha256": rawValue(c.AudioSHA256), "preview_sha256": rawValue(c.PreviewSHA256),
			"decision": rawValue(decision), "note": rawValue(strings.TrimSpace(note)), "at": rawValue(stamp()),
		})
		p["cut_review_history"] = rawValue(history)
		return nil
	})
}

func comparisonTime(frame, fps int) string {
	ms := (frame*1000 + fps/2) / fps
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

func (w workspacePage) compareCuts() gosx.Node {
	c := w.comparison
	if c == nil {
		return w.passageSetup()
	}
	id, basis := shotText(w.project, "id"), c.basis()
	controls := []any{}
	for _, marker := range c.Markers {
		controls = append(controls, el("button", attrs("type", "button", "data-compare-frame", fmt.Sprint(marker.Frame), "disabled", "disabled"), txt(marker.Label+" · "+comparisonTime(marker.Frame, c.FPS))))
	}
	reviewNotes := func(label string, rows []priorReviewNote) gosx.Node {
		if len(rows) == 0 {
			return gosx.Node{}
		}
		children := []any{el("summary", txt(label))}
		for _, n := range rows {
			children = append(children, el("p", el("strong", txt(n.Reviewer+" · "+n.Evidence)), el("br"), txt(n.Note)))
		}
		return el("details", children...)
	}
	form := w.form("/comparison-decision")
	rows := list(w.project, "cut_review_history")
	status, note := "", ""
	for i := len(rows) - 1; i >= 0; i-- {
		if shotText(rows[i], "basis") == basis {
			status, note = shotText(rows[i], "decision"), shotText(rows[i], "note")
			break
		}
	}
	saved := "Awaiting your decision"
	if status != "" {
		saved = "Saved decision · " + status
	}
	fields := form.controls()
	fields = append(fields, hidden("basis", basis), form.selectField("Decision", "decision", status, append([]string{""}, comparisonDecisions...)), form.field("Director’s note", "note", note, "textarea"), button("Save passage decision"))
	return fragment(cls("section", "paper cut-review", attrs("id", "cut-comparison", "data-cut-compare", "true", "data-fps", fmt.Sprint(c.FPS), "data-start", fmt.Sprint(c.StartFrame), "data-end", fmt.Sprint(c.EndFrame)),
		cls("p", "eyebrow", txt(c.Before.Label+" / "+c.After.Label+" · "+comparisonTime(c.StartFrame, c.FPS)+" – "+comparisonTime(c.EndFrame, c.FPS))),
		el("h2", txt(c.Title)), el("p", txt(c.Question)),
		el("video", attrs("src", mediaURL(id, c.previewPath()), "controls", "controls", "playsinline", "playsinline", "preload", "auto", "aria-label", c.Before.Label+" on the left and "+c.After.Label+" on the right with shared audio")),
		cls("div", "cut-scrub", el("output", attrs("data-compare-time", "true", "aria-label", "Master time and frame"), txt(comparisonTime(c.StartFrame, c.FPS))), el("button", attrs("type", "button", "data-step", "-1", "disabled", "disabled"), txt("−1 frame")), el("button", attrs("type", "button", "data-step", "1", "disabled", "disabled"), txt("+1 frame"))),
		cls("div", "button-row cut-cues", controls...), el("p", el("strong", txt("Protect · ")), txt(c.Protect)),
		reviewNotes("Previous review notes · "+c.Before.Label, c.PreviousNotes), reviewNotes("Reviews of this comparison", c.Reviews), el("h3", txt("Passage decision")), cls("p", "fine", txt(saved)), el("form", fields...)), w.passageReviews(), w.cutNotes(), w.passageSetup())
}
