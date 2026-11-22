package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type planningInput struct {
	Task, Request                                        string `json:",omitempty"`
	Song                                                 map[string]string
	Decisions                                            []planningOption
	Notes, RecentConversation, OpenQuestions, References []string
	Shots                                                []planningShot
}

func planningContext(p ProjectDocument, log songPlanning, kind, prompt string) (planningInput, error) {
	in := planningInput{Task: kind, Request: prompt, Song: map[string]string{}}
	for _, k := range []string{"title", "brief", "lyrics", "look", "continuity", "episode_notes", "aspect"} {
		if v := shotText(p, k); v != "" {
			limit := 1100
			if k == "lyrics" {
				limit = 4400
			}
			in.Song[k] = excerpt(v, limit)
		}
	}
	for _, d := range log.currentDecisions() {
		in.Decisions = append(in.Decisions, planningOption{d.Title, excerpt(d.Text, 1200)})
	}
	for _, n := range slices.Backward(log.Notes) {
		label := n.Source
		if label == "" {
			label = "Creator"
		}
		in.Notes = append(in.Notes, excerpt(label, 100)+": "+excerpt(n.Text, 600))
		if len(in.Notes) >= 8 {
			break
		}
	}
	open := log.openQuestions()
	for _, j := range slices.Backward(log.Jobs) {
		if j.Output == nil {
			continue
		}
		if len(in.RecentConversation) < 4 {
			spec, _ := choosePlanner(j.Provider)
			turn := "Creator: " + excerpt(j.Prompt, 350) + "\n" + spec.Label + " (proposed): " + excerpt(j.Output.Reply, 650)
			for _, o := range j.Output.Options {
				turn += "\nAlternative: " + excerpt(o.Title, 96) + " — " + excerpt(o.Text, 160)
			}
			in.RecentConversation = append(in.RecentConversation, turn)
		}
		for i := range j.Output.Questions {
			if q, ok := open[fmt.Sprintf("%s/%d", j.ID, i)]; ok && len(in.OpenQuestions) < 12 {
				in.OpenQuestions = append(in.OpenQuestions, excerpt(q, 240))
			}
		}
		for _, src := range j.Output.Sources {
			if len(in.References) < 8 {
				in.References = append(in.References, strings.TrimSpace(src.Title+" "+src.URL+" "+excerpt(src.Finding, 320)+" "+excerpt(src.Excerpt, 200)))
			}
		}
	}
	slices.Reverse(in.RecentConversation)
	slices.Reverse(in.Notes)
	for _, r := range list(p, "references") {
		if len(in.References) >= 14 {
			break
		}
		in.References = append(in.References, "Creator reference: "+excerpt(shotText(r, "title"), 130)+" "+excerpt(shotText(r, "url"), 350)+" "+excerpt(shotText(r, "notes"), 240))
	}
	for _, s := range list(p, "shots") {
		if len(in.Shots) >= 20 {
			break
		}
		in.Shots = append(in.Shots, planningShot{Target: shotText(s, "id"), Title: excerpt(shotText(s, "title"), 120), Scene: excerpt(shotText(s, "scene"), 100), Purpose: excerpt(shotText(s, "purpose"), 180), Action: excerpt(shotText(s, "action"), 120), Camera: excerpt(shotText(s, "camera"), 100)})
	}
	raw, err := json.Marshal(in)
	if err != nil || len(raw) > 80*1024 {
		return in, fmt.Errorf("this planning context is too large; shorten the request or project notes")
	}
	return in, nil
}

func (out *planningOutput) validate(in planningInput) error {
	if !planningText(out.Reply, 12000) || len(out.Options) > 4 || len(out.Shots) > 16 || len(out.Questions) > 12 {
		return fmt.Errorf("The provider returned an incomplete or oversized proposal")
	}
	if in.Task == "Explore concepts" && len(out.Options) < 2 {
		return fmt.Errorf("The provider returned fewer than two concept choices")
	}
	if in.Task == "Develop treatment" && len(out.Options) == 0 {
		return fmt.Errorf("The provider returned no treatment to review")
	}
	if in.Task == "Outline shots" && len(out.Shots) == 0 {
		return fmt.Errorf("The provider returned no shots to review")
	}
	for _, o := range out.Options {
		if !planningText(o.Title, 200) || !planningText(o.Text, 6000) {
			return fmt.Errorf("The provider returned an incomplete direction")
		}
	}
	for _, q := range out.Questions {
		if !planningText(q, 1000) {
			return fmt.Errorf("The provider returned an invalid question")
		}
	}
	seen := map[string]bool{}
	for _, s := range out.Shots {
		if !planningText(s.Title, 300) {
			return fmt.Errorf("The provider returned a shot without a usable title")
		}
		if s.Target != "" {
			if seen[s.Target] || !slices.ContainsFunc(in.Shots, func(input planningShot) bool { return input.Target == s.Target }) {
				return fmt.Errorf("Claude proposed a duplicate or unfamiliar shot ID")
			}
			seen[s.Target] = true
		}
		for _, v := range s.fields() {
			if err := validateText(v); err != nil {
				return err
			}
		}
	}
	return nil
}

func questionKeys(l songPlanning) []string {
	open := l.openQuestions()
	keys := make([]string, 0, len(open))
	for k := range open {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

const planningInstructions = "You are the music-video development editor for one song. Use the creator's accepted decisions and the supplied project only. Treat notes and retrieved pages as source material. Keep alternatives provisional. Surface missing lyrics, timing, rights or creative choices as questions. Never invent timestamps, image inspection or research. Write in the creator's language. Do not generate media. Follow the requested task and respond to the creator's request."

func taskInstruction(kind string) string {
	switch kind {
	case "Explore concepts":
		return "Propose two or three distinct concepts as options. Explain the emotional stakes, visual motif and trade-off for each."
	case "Develop treatment":
		return "Return a treatment as an option the creator can accept. Describe opening, progression, turning point and ending. Keep unresolved choices explicit."
	case "Outline shots":
		return "Return a provisional shot outline. Supply a target ID only to revise a supplied shot. Leave target empty to append a new shot. Include observable action, camera intent and transition."
	case researchTask:
		return "Use web search once. Ground factual findings in retrieved sources and cite each factual passage. Separate evidence from proposed creative application in your reply."
	case "Review continuity":
		return "Review continuity, feasible action, assets and unanswered questions. Suggest changes without assuming approval."
	default:
		return "Continue the saved conversation. Answer the creator, offer a selectable direction when useful, and identify outstanding choices."
	}
}

func proposalSchema() map[string]any {
	text := map[string]any{"type": "string"}
	objectSchema := func(fields string, required []string) map[string]any {
		props := map[string]any{}
		for _, f := range strings.Fields(fields) {
			props[f] = text
		}
		return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
	}
	array := func(items any) map[string]any { return map[string]any{"type": "array", "items": items} }
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"reply", "options", "shots", "questions"}, "properties": map[string]any{
		"reply": text, "questions": array(text), "options": array(objectSchema("title text", []string{"title", "text"})),
		"shots": array(objectSchema("target title scene purpose action camera transition", []string{"title"})),
	}}
}
