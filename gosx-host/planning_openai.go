package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

type openAIPlanner struct{ *planningAPI }

func newOpenAIPlanner() *openAIPlanner {
	return &openAIPlanner{newPlanningAPI(openAISpec, "https://api.openai.com/v1/", openAIKey)}
}

type openAIItem struct {
	Type, Name, Status, Arguments string
	Action                        struct {
		Type    string
		Sources []struct{ URL string }
	}
	Content []struct {
		Type, Text  string
		Annotations []struct {
			Type, Title, URL string
			Start            int `json:"start_index"`
			End              int `json:"end_index"`
		}
	}
}

type openAIResponse struct {
	ID, Model, Status string
	Output            []openAIItem
	Usage             *struct {
		Input        *int64 `json:"input_tokens"`
		Output       *int64 `json:"output_tokens"`
		InputDetails struct {
			Cached int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}
}

func (r openAIResponse) estimate() *planningUsage {
	u := r.Usage
	if u == nil || u.Input == nil || u.Output == nil {
		return nil
	}
	input, output, cached := *u.Input, *u.Output, u.InputDetails.Cached
	if input < 0 || input > 4000000 || output < 0 || output > 128000 || cached < 0 || cached > input {
		return nil
	}
	var searches int64
	for _, item := range r.Output {
		if item.Type == "web_search_call" {
			if item.Status != "completed" || item.Action.Type != "search" {
				return nil
			}
			searches++
		}
	}
	// Rates per million tokens are $0.75 input, $0.075 cached and $4.50
	// output. Round the complete token subtotal up to the nearest microdollar.
	charge := ((input-cached)*750+cached*75+output*4500+999)/1000 + searches*10000
	return &planningUsage{Input: input, CachedInput: cached, Output: output, Searches: searches, Estimate: charge}
}

func (c *openAIPlanner) Develop(ctx context.Context, in planningInput) (planningResponse, error) {
	var receipt planningResponse
	input, err := json.Marshal(in)
	if err != nil {
		receipt.Rejected = true
		return receipt, err
	}
	research := in.Task == researchTask
	body := map[string]any{"model": openAIModel, "store": false, "service_tier": "default", "max_output_tokens": 3000,
		"instructions": planningInstructions + " " + taskInstruction(in.Task), "input": string(input), "reasoning": map[string]string{"effort": "low"}}
	if research {
		body["tools"] = []any{map[string]any{"type": "web_search", "search_context_size": "low"}}
		body["tool_choice"] = "required"
		body["max_tool_calls"] = 1
		body["include"] = []string{"web_search_call.action.sources"}
	} else {
		body["tools"] = []any{map[string]any{"type": "function", "name": "propose", "strict": false, "parameters": proposalSchema(),
			"description": "Return a proposed direction or shot outline for the creator to review."}}
		body["tool_choice"] = map[string]string{"type": "function", "name": "propose"}
		body["parallel_tool_calls"] = false
	}
	payload, err := json.Marshal(body)
	if err != nil {
		receipt.Rejected = true
		return receipt, err
	}
	var response openAIResponse
	if err = c.call(ctx, http.MethodPost, "responses", payload, &response, &receipt); err != nil {
		return receipt, err
	}
	receipt.Received = true
	receipt.MessageID = excerpt(response.ID, 180)
	if response.Model != openAIModel {
		return receipt, fmt.Errorf("OpenAI returned an unexpected model. Check provider usage")
	}
	receipt.Usage = response.estimate()
	if response.Status != "completed" {
		return receipt, fmt.Errorf("the OpenAI response ended before completion")
	}
	var out planningOutput
	if research {
		out, err = openAIResearch(response.Output)
	} else {
		for _, item := range response.Output {
			if item.Type == "function_call" && item.Name == "propose" {
				err = json.Unmarshal([]byte(item.Arguments), &out)
				break
			}
		}
		out.Sources, out.Citations = nil, nil
	}
	if err != nil {
		return receipt, fmt.Errorf("could not read the OpenAI proposal: %w", err)
	}
	if err = out.validate(in); err != nil {
		return receipt, err
	}
	receipt.Output = &out
	return receipt, nil
}

func openAIResearch(items []openAIItem) (planningOutput, error) {
	var out planningOutput
	found := map[string]bool{}
	for _, item := range items {
		if item.Type == "web_search_call" && item.Status == "completed" {
			for _, source := range item.Action.Sources {
				if sourceURL(source.URL) {
					found[source.URL] = true
				}
			}
		}
	}
	var reply strings.Builder
	offset := 0
	for _, item := range items {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			if part.Type != "output_text" || part.Text == "" {
				continue
			}
			if reply.Len() > 0 {
				reply.WriteString("\n\n")
				offset += 2
			}
			reply.WriteString(part.Text)
			length := len([]rune(part.Text))
			for _, a := range part.Annotations {
				if a.Type != "url_citation" || !found[a.URL] {
					continue
				}
				title := excerpt(strings.TrimSpace(a.Title), 300)
				if title == "" {
					title = a.URL
				}
				start, end := a.Start, a.End
				if start < 0 || end < start || end > length {
					start, end = length, length
				}
				out.Citations = append(out.Citations, planningCitation{Start: offset + start, End: offset + end, Title: title, URL: a.URL})
				out.Sources = append(out.Sources, planningSource{Title: title, URL: a.URL, Retrieved: stamp(), Finding: excerpt(part.Text, 1400)})
			}
			offset += length
		}
	}
	if len(out.Sources) == 0 {
		return out, fmt.Errorf("the search returned no citations that match retrieved sources")
	}
	out.Reply = reply.String()
	return out, nil
}
