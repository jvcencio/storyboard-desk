package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const planningModel = "claude-sonnet-4-6"
const planningProviderName = "Anthropic"
const openAIModel = "gpt-5.4-mini-2026-03-17"

type plannerSpec struct {
	Name, Label, Model            string
	WritingReserve, SearchReserve int64
}

var claudeSpec = plannerSpec{planningProviderName, "Claude", planningModel, 320000, 3400000}
var openAISpec = plannerSpec{"OpenAI", "OpenAI", openAIModel, 90000, 450000}

func choosePlanner(name string) (plannerSpec, bool) {
	switch name {
	case "", planningProviderName:
		return claudeSpec, true
	case "OpenAI":
		return openAISpec, true
	default:
		return plannerSpec{}, false
	}
}

var planningTasks = []string{"Explore concepts", "Develop treatment", "Research references", "Outline shots", "Review continuity", "Discuss or revise"}

const researchTask = "Research references"

// All money is stored in millionths of a US dollar. A nil estimate holds the
// original reservation until usage is known, including after an interruption.
type songPlanning struct {
	Version   int                `json:"version"`
	Allowance int64              `json:"allowance_microusd"`
	Notes     []planningNote     `json:"notes,omitempty"`
	Decisions []planningDecision `json:"decisions,omitempty"`
	Jobs      []planningJob      `json:"tasks,omitempty"`
}

type planningNote struct {
	ID, At, Text, Source string
	Question             string `json:",omitempty"`
}
type planningDecision struct {
	Task, Item, Kind, At, Title, Text string
	Note                              string `json:",omitempty"`
}
type planningJob struct {
	ID, Project, Kind, Prompt, Provider, Model, Created, Status string
	Revision                                                    int
	Completed, RequestID, MessageID, Message                    string `json:",omitempty"`
	Reserved                                                    int64
	Usage                                                       *planningUsage    `json:",omitempty"`
	Input                                                       *planningInput    `json:",omitempty"`
	Output                                                      *planningOutput   `json:",omitempty"`
	Applied                                                     map[string]string `json:",omitempty"`
}
type planningUsage struct {
	Input, Output, Searches int64
	CachedInput             int64 `json:",omitempty"`
	Estimate                int64
}
type planningOutput struct {
	Reply     string             `json:"reply"`
	Options   []planningOption   `json:"options,omitempty"`
	Questions []string           `json:"questions,omitempty"`
	Shots     []planningShot     `json:"shots,omitempty"`
	Sources   []planningSource   `json:"sources,omitempty"`
	Citations []planningCitation `json:"citations,omitempty"`
}
type planningCitation struct {
	Start, End int
	Title, URL string
}
type planningOption struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}
type planningShot struct {
	Target     string `json:"target,omitempty"`
	Title      string `json:"title"`
	Scene      string `json:"scene,omitempty"`
	Purpose    string `json:"purpose,omitempty"`
	Action     string `json:"action,omitempty"`
	Camera     string `json:"camera,omitempty"`
	Transition string `json:"transition,omitempty"`
}
type planningSource struct {
	Title, URL, Retrieved, Excerpt, Finding string
}

func readPlanning(p ProjectDocument) (songPlanning, error) {
	data, ok := p["song_planning"]
	if !ok {
		return songPlanning{Version: 1}, nil
	}
	var log songPlanning
	if nullJSON(data) || json.Unmarshal(data, &log) != nil || log.Version != 1 || log.Allowance < 0 {
		return log, fmt.Errorf("this song's planning record cannot be read by this version")
	}
	for _, j := range log.Jobs {
		if j.Project != shotText(p, "id") || j.Reserved < 0 || (j.Usage != nil && j.Usage.Estimate < 0) {
			return log, fmt.Errorf("invalid planning receipt for this project")
		}
	}
	return log, nil
}

func (s *ProjectStore) editPlanning(id string, creative bool, edit func(ProjectDocument, *songPlanning) error) error {
	_, err := s.changeDocument(id, creative, nil, func(p ProjectDocument) error {
		log, err := readPlanning(p)
		if err != nil {
			return err
		}
		if err = edit(p, &log); err != nil {
			return err
		}
		p["song_planning"] = rawValue(log)
		return nil
	})
	return err
}

func (l *songPlanning) job(id string) (*planningJob, error) {
	for i := range l.Jobs {
		if l.Jobs[i].ID == id {
			return &l.Jobs[i], nil
		}
	}
	return nil, fmt.Errorf("choose a task from this song")
}
func (l songPlanning) committed() int64 {
	var total int64
	for _, j := range l.Jobs {
		switch {
		case j.Usage != nil:
			total += j.Usage.Estimate
		case j.Status != "cancelled" && j.Status != "rejected":
			total += j.Reserved
		}
	}
	return total
}
func (s plannerSpec) reserve(kind string) int64 {
	if kind == researchTask {
		return s.SearchReserve
	}
	return s.WritingReserve
}
func money(micros int64) string { return fmt.Sprintf("$%.4f", float64(micros)/1e6) }

func (s *ProjectStore) setPlanningAllowance(id, amount string) error {
	whole, fraction, _ := strings.Cut(strings.TrimSpace(amount), ".")
	if len(fraction) > 2 || whole == "" || len(whole) > 4 || strings.Trim(whole+fraction, "0123456789") != "" {
		return fmt.Errorf("enter a dollar amount with up to two decimal places")
	}
	cents, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", 2-len(fraction)), 10, 64)
	if err != nil || cents > 100000 {
		return fmt.Errorf("choose an allowance from $0 to $1,000")
	}
	return s.editPlanning(id, false, func(_ ProjectDocument, l *songPlanning) error {
		if cents*10000 < l.committed() {
			return fmt.Errorf("the allowance must cover existing usage and reservations")
		}
		l.Allowance = cents * 10000
		return nil
	})
}
func planningText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit
}
func (s *ProjectStore) addPlanningNote(id, text, source, question string, rev int) error {
	text, source = strings.TrimSpace(text), strings.TrimSpace(source)
	if !planningText(text, 6000) || utf8.RuneCountInString(source) > 500 {
		return fmt.Errorf("use a note of 1–6,000 characters and a source under 500 characters")
	}
	return s.editPlanning(id, true, func(p ProjectDocument, l *songPlanning) error {
		if documentRevision(p) != rev {
			return ErrRevision
		}
		if question != "" {
			if _, ok := l.openQuestions()[question]; !ok {
				return fmt.Errorf("this question is no longer open")
			}
		}
		nid, err := newStorageID()
		if err != nil {
			return err
		}
		l.Notes = append(l.Notes, planningNote{ID: nid, At: stamp(), Text: text, Source: source, Question: question})
		return nil
	})
}
func (l songPlanning) openQuestions() map[string]string {
	open := map[string]string{}
	for _, j := range l.Jobs {
		if j.Output != nil {
			for i, q := range j.Output.Questions {
				open[j.ID+"/"+strconv.Itoa(i)] = q
			}
		}
	}
	for _, n := range l.Notes {
		delete(open, n.Question)
	}
	return open
}
func (l songPlanning) currentDecisions() []planningDecision {
	var current []planningDecision
	seen := map[string]bool{}
	for _, d := range slices.Backward(l.Decisions) {
		if !seen[d.Kind] {
			current = append(current, d)
			seen[d.Kind] = true
		}
	}
	return current
}

func (l songPlanning) currentDirection(kind string) planningDecision {
	for _, d := range slices.Backward(l.Decisions) {
		if d.Kind == kind {
			return d
		}
	}
	return planningDecision{}
}

func (s *ProjectStore) adoptPlanningNote(project, note string, rev int) error {
	return s.editPlanning(project, true, func(p ProjectDocument, l *songPlanning) error {
		if documentRevision(p) != rev {
			return ErrRevision
		}
		for _, n := range l.Notes {
			if n.ID != note {
				continue
			}
			kind := planningTasks[0]
			if l.currentDirection(kind).Note == note {
				return errNoProjectChange
			}
			title, body, _ := strings.Cut(n.Text, "\n")
			if strings.TrimSpace(body) == "" || len([]rune(title)) > 100 {
				title, body = "Creator direction", n.Text
			}
			l.Decisions = append(l.Decisions, planningDecision{Note: note, Kind: kind, At: stamp(), Title: strings.TrimSpace(title), Text: strings.TrimSpace(body)})
			return nil
		}
		return fmt.Errorf("choose a creator note from this song")
	})
}

func (s planningShot) fields() ProjectDocument {
	values := map[string]string{"title": s.Title, "scene": s.Scene, "purpose": s.Purpose, "action": s.Action, "camera": s.Camera, "transition": s.Transition}
	p := ProjectDocument{}
	for k, v := range values {
		if strings.TrimSpace(v) != "" {
			p[k] = rawValue(v)
		}
	}
	return p
}

// The acceptance markers, creative decisions and selected board edits land in
// one replace of project.json. Replaying a form cannot insert another shot.
func (s *ProjectStore) acceptPlanning(id, task string, rev int, selected []string, reconciled bool) error {
	if len(selected) == 0 {
		return fmt.Errorf("select a direction or at least one shot")
	}
	return s.editPlanning(id, true, func(p ProjectDocument, l *songPlanning) error {
		j, err := l.job(task)
		if err != nil {
			return err
		}
		if j.Status != "review" || j.Output == nil {
			return fmt.Errorf("this task has no proposal to apply")
		}
		if j.Applied == nil {
			j.Applied = map[string]string{}
		}
		if documentRevision(p) != rev {
			return ErrRevision
		}
		if rev != j.Revision && !reconciled {
			return fmt.Errorf("the song changed since this task started; review the current values and confirm before applying")
		}
		chosen := map[string]bool{}
		for _, v := range selected {
			chosen[v] = true
		}
		applied, options := 0, 0
		for i, o := range j.Output.Options {
			key := "option-" + strconv.Itoa(i)
			if !chosen[key] {
				continue
			}
			delete(chosen, key)
			options++
			if options > 1 {
				return fmt.Errorf("choose one direction per review")
			}
			if d := l.currentDirection(j.Kind); d.Task == task && d.Item == key {
				continue
			}
			l.Decisions = append(l.Decisions, planningDecision{Task: j.ID, Item: key, Kind: j.Kind, At: stamp(), Title: o.Title, Text: o.Text})
			j.Applied[key] = "accepted"
			applied++
		}
		for i, shot := range j.Output.Shots {
			key := "shot-" + strconv.Itoa(i)
			if !chosen[key] {
				continue
			}
			delete(chosen, key)
			if j.Applied[key] != "" {
				continue
			}
			sid := shot.Target
			if sid == "" {
				board, e := documentShots(p)
				if e != nil {
					return e
				}
				sid, err = insertDraftShot(p, shotText(board[len(board)-1], "id"), "after")
				if err != nil {
					return err
				}
			}
			if err = editShot(sid, shot.fields())(p); err != nil {
				return err
			}
			j.Applied[key] = sid
			applied++
		}
		if len(chosen) != 0 {
			return fmt.Errorf("unknown proposal item")
		}
		if applied == 0 {
			return errNoProjectChange
		}
		return nil
	})
}

func excerpt(v string, limit int) string {
	runes := []rune(v)
	if len(runes) <= limit {
		return v
	}
	return string(runes[:limit]) + "…"
}
func sourceURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && len(v) <= 2000
}
