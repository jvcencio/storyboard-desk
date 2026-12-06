package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func TestOpenAIPlanningAndSearch(t *testing.T) {
	c := newOpenAIPlanner()
	c.key = func(context.Context) (string, error) { return "fixture-openai", nil }
	const source = "https://archive.example/television"
	checks, writes, searches := 0, 0, 0
	c.client.Transport = planningTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer fixture-openai" || r.Header.Get("x-api-key") != "" {
			t.Fatal("OpenAI key routed incorrectly")
		}
		var response any
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/models/"+openAIModel:
			checks++
			response = map[string]string{"id": openAIModel}
		case r.Method == "POST" && r.URL.Path == "/v1/responses":
			var body map[string]any
			planningMust(t, json.NewDecoder(r.Body).Decode(&body))
			if body["model"] != openAIModel || body["max_output_tokens"] != float64(3000) || body["store"] != false || body["service_tier"] != "default" || strings.Contains(jsonText(body), "fixture-openai") {
				t.Fatal("incorrect or unsafe OpenAI request")
			}
			var output []any
			if body["tool_choice"] == "required" {
				searches++
				if body["max_tool_calls"] != float64(1) || !strings.Contains(jsonText(body["include"]), "web_search_call.action.sources") {
					t.Fatal("unbounded or untraceable search")
				}
				text := "A winter broadcast."
				output = []any{
					map[string]any{"type": "web_search_call", "status": "completed", "action": map[string]any{"type": "search", "sources": []any{map[string]string{"type": "url", "url": source}}}},
					map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{
						map[string]any{"type": "url_citation", "title": "Broadcast archive", "url": source, "start_index": len(text), "end_index": len(text)},
						map[string]any{"type": "url_citation", "title": "Unretrieved", "url": "https://unretrieved.example"},
					}}}},
				}
			} else {
				writes++
				if !strings.Contains(jsonText(body["tool_choice"]), "propose") {
					t.Fatal("missing review tool")
				}
				output = []any{map[string]string{"type": "function_call", "name": "propose", "arguments": `{"reply":"Hold the shot.","shots":[{"title":"The window"}],"sources":[{"URL":"https://invented.example"}]}`}}
			}
			response = map[string]any{"model": openAIModel, "id": "resp_fixture", "status": "completed", "output": output, "usage": map[string]any{"input_tokens": 300, "output_tokens": 100, "input_tokens_details": map[string]int{"cached_tokens": 100}}}
		default:
			t.Fatalf("unexpected endpoint %v", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"X-Request-Id": {"req_openai"}}, Body: io.NopCloser(strings.NewReader(jsonText(response)))}, nil
	})
	planningMust(t, c.Check(context.Background()))
	design, err := c.Develop(context.Background(), planningInput{Task: "Outline shots"})
	planningMust(t, err)
	research, err := c.Develop(context.Background(), planningInput{Task: researchTask})
	planningMust(t, err)
	if checks != 1 || writes != 1 || searches != 1 || design.RequestID != "req_openai" || len(design.Output.Sources) != 0 || design.Usage.Estimate != 608 || research.Usage.Estimate != 10608 || len(research.Output.Sources) != 1 {
		t.Fatal("invalid usage, citations or receipts")
	}
	rendered := gosx.RenderHTML(planningReply(*research.Output))
	if !strings.Contains(rendered, source) || !strings.Contains(rendered, "Broadcast archive") || strings.Contains(rendered, "unretrieved") {
		t.Fatalf("wrong inline citations: %s", rendered)
	}
	if _, err := openAIResearch(nil); err == nil {
		t.Fatal("research without a source was accepted")
	}
}

func TestPlanningProviderSelection(t *testing.T) {
	s := testStore(t)
	id := shotText(createTestProject(t, s), "id")
	claude, openAI := &fixturePlanner{}, &fixturePlanner{}
	service, err := newPlanningService(s, claude, openAI)
	planningMust(t, err)
	s.planner = service
	planningMust(t, service.check(context.Background(), openAISpec))
	planningMust(t, s.setPlanningAllowance(id, "0.50"))
	if service.submit(claudeSpec, id, "abcabcabcabc", planningTasks[0], "", 1, true) == nil {
		t.Fatal("checking OpenAI also enabled Claude")
	}
	planningMust(t, service.submit(openAISpec, id, "abcabcabcabc", planningTasks[0], "Sketch two ideas", 1, true))
	service.workers.Wait()
	_, l := planningRecord(t, s, id)
	if len(l.Jobs) != 1 || l.Jobs[0].Provider != openAISpec.Name || l.Jobs[0].Model != openAIModel || l.Jobs[0].Reserved != openAISpec.WritingReserve || openAI.calls.Load() != 1 || claude.calls.Load() != 0 {
		t.Fatal("request or receipt went to the wrong provider")
	}
}
