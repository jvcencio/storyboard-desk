package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type planningProvider interface {
	Check(context.Context) error
	Develop(context.Context, planningInput) (planningResponse, error)
}
type planningResponse struct {
	Output               *planningOutput
	Usage                *planningUsage
	RequestID, MessageID string
	// Rejected means the request was never sent or Anthropic explicitly refused it.
	Rejected, Received bool
}
type planningAPI struct {
	spec        plannerSpec
	base        string
	client      *http.Client
	key         func(context.Context) (string, error)
	workspaceID string
}

type claudePlanner struct{ *planningAPI }

func newClaudePlanner(workspaceID string) *claudePlanner {
	api := newPlanningAPI(claudeSpec, "https://api.anthropic.com/v1/", claudeKey)
	api.workspaceID = workspaceID
	return &claudePlanner{api}
}
func newPlanningAPI(spec plannerSpec, base string, key func(context.Context) (string, error)) *planningAPI {
	return &planningAPI{spec: spec, base: base, key: key, client: &http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *planningAPI) call(ctx context.Context, method, path string, body []byte, out any, receipt *planningResponse) error {
	key, err := c.key(ctx)
	if err != nil {
		receipt.Rejected = true
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		receipt.Rejected = true
		return err
	}
	if c.spec.Name == openAISpec.Name {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
		if c.workspaceID != "" {
			req.Header.Set("anthropic-workspace-id", c.workspaceID)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("the connection to %s ended before a response was received", c.spec.Name)
	}
	defer resp.Body.Close()
	receipt.RequestID = excerpt(resp.Header.Get("request-id"), 180)
	if c.spec.Name == openAISpec.Name {
		receipt.RequestID = excerpt(resp.Header.Get("x-request-id"), 180)
	}
	if resp.StatusCode != 200 {
		switch resp.StatusCode {
		case 400, 401, 402, 403, 404, 413, 422, 429:
			receipt.Rejected = true
		}
		if c.spec.Name == claudeSpec.Name && resp.StatusCode == http.StatusBadRequest {
			var detail struct{ Error struct{ Message string } }
			if json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&detail) == nil && strings.Contains(strings.ToLower(detail.Error.Message), "anthropic-workspace-id") {
				if c.workspaceID == "" {
					return fmt.Errorf("this Claude key needs a workspace ID. Set anthropic_workspace_id in settings.local.json and reopen Storyboard Desk")
				}
				return fmt.Errorf("Anthropic could not use the configured workspace ID. Check it against the ID in Claude Console")
			}
		}
		return fmt.Errorf("%s returned HTTP %d. Check your API key, billing and model access", c.spec.Name, resp.StatusCode)
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return fmt.Errorf("%s returned an incomplete or unreadable response", c.spec.Name)
	}
	return nil
}
func (c *planningAPI) Check(ctx context.Context) error {
	var model struct{ ID string }
	var r planningResponse
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if err := c.call(ctx, http.MethodGet, "models/"+c.spec.Model, nil, &model, &r); err != nil {
		return err
	}
	if model.ID != c.spec.Model {
		return fmt.Errorf("%s did not confirm access to %s", c.spec.Name, c.spec.Model)
	}
	return nil
}

type claudeBlock struct {
	Type, Name, Text string
	Input            json.RawMessage
	Content          json.RawMessage
	Citations        []struct {
		Type, Title, URL string
		Excerpt          string `json:"cited_text"`
	}
}
type claudeMessage struct {
	ID, Model string
	Stop      string `json:"stop_reason"`
	Content   []claudeBlock
	Usage     *struct {
		Input      *int64 `json:"input_tokens"`
		Output     *int64 `json:"output_tokens"`
		CacheRead  int64  `json:"cache_read_input_tokens"`
		CacheWrite int64  `json:"cache_creation_input_tokens"`
		Server     *struct {
			Search *int64 `json:"web_search_requests"`
		} `json:"server_tool_use"`
	}
}

func (m claudeMessage) estimate(research bool) *planningUsage {
	u := m.Usage
	if u == nil || u.Input == nil || u.Output == nil || *u.Input < 0 || *u.Output < 0 || *u.Input > 4000000 || *u.Output > 128000 || u.CacheRead != 0 || u.CacheWrite != 0 {
		return nil
	}
	searches := int64(0)
	if u.Server != nil && u.Server.Search != nil {
		searches = *u.Server.Search
	} else if research {
		return nil
	}
	if searches < 0 || searches > 10 {
		return nil
	}
	input, output := *u.Input, *u.Output
	return &planningUsage{Input: input, Output: output, Searches: searches, Estimate: 3*input + 15*output + 10000*searches}
}
func (c *claudePlanner) Develop(ctx context.Context, in planningInput) (planningResponse, error) {
	var receipt planningResponse
	input, err := json.Marshal(in)
	if err != nil {
		receipt.Rejected = true
		return receipt, err
	}
	research := in.Task == researchTask
	body := map[string]any{"model": planningModel, "max_tokens": 3000, "system": planningInstructions + " " + taskInstruction(in.Task), "messages": []any{map[string]string{"role": "user", "content": string(input)}}}
	if research {
		body["tools"] = []any{map[string]any{"type": "web_search_20250305", "name": "web_search", "max_uses": 1}}
	} else {
		body["tools"] = []any{map[string]any{"name": "propose", "description": "Return a draft for the creator to review. This does not edit the storyboard.", "input_schema": proposalSchema()}}
		body["tool_choice"] = map[string]any{"type": "tool", "name": "propose", "disable_parallel_tool_use": true}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		receipt.Rejected = true
		return receipt, err
	}
	var msg claudeMessage
	if err = c.call(ctx, http.MethodPost, "messages", payload, &msg, &receipt); err != nil {
		return receipt, err
	}
	receipt.Received = true
	receipt.MessageID = excerpt(msg.ID, 180)
	if msg.Model != planningModel {
		return receipt, fmt.Errorf("Anthropic returned an unexpected model; check its usage receipt")
	}
	receipt.Usage = msg.estimate(research)
	var out planningOutput
	if research {
		if msg.Stop != "end_turn" {
			return receipt, fmt.Errorf("the research turn stopped before completion; its usage has been recorded where available")
		}
		out, err = researchOutput(msg.Content)
	} else {
		if msg.Stop != "tool_use" {
			return receipt, fmt.Errorf("Claude did not finish the proposal (%s)", excerpt(msg.Stop, 45))
		}
		for _, b := range msg.Content {
			if b.Type == "tool_use" && b.Name == "propose" {
				err = json.Unmarshal(b.Input, &out)
				break
			}
		}
		// Only the retrieval adapter may attach evidence to a result.
		out.Sources = nil
		out.Citations = nil
	}
	if err != nil {
		return receipt, fmt.Errorf("could not save a complete proposal: %w", err)
	}
	if err = out.validate(in); err != nil {
		return receipt, err
	}
	receipt.Output = &out
	return receipt, nil
}

func researchOutput(blocks []claudeBlock) (planningOutput, error) {
	var out planningOutput
	retrieved := map[string]string{}
	for _, b := range blocks {
		if b.Type == "web_search_tool_result" {
			var rows []struct{ Type, URL, Title string }
			if json.Unmarshal(b.Content, &rows) != nil {
				continue
			}
			for _, r := range rows {
				if r.Type == "web_search_result" && sourceURL(r.URL) {
					retrieved[r.URL] = r.Title
				}
			}
		}
	}
	var parts []string
	for _, b := range blocks {
		if b.Type != "text" || strings.TrimSpace(b.Text) == "" {
			continue
		}
		parts = append(parts, b.Text)
		for _, cit := range b.Citations {
			title, ok := retrieved[cit.URL]
			if !ok || cit.Type != "web_search_result_location" {
				continue
			}
			out.Sources = append(out.Sources, planningSource{Title: excerpt(title, 300), URL: cit.URL, Retrieved: stamp(), Excerpt: excerpt(cit.Excerpt, 900), Finding: excerpt(b.Text, 1400)})
		}
	}
	if len(out.Sources) == 0 {
		return out, fmt.Errorf("the web search returned no verified citations. Check web search access in your Anthropic workspace")
	}
	out.Reply = strings.Join(parts, "\n\n")
	return out, nil
}
