package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The fake exercises the same paid-job lifecycle without reading any credential.
type fixturePlanner struct {
	started chan planningInput
	release chan struct{}
	calls   atomic.Int32
}

func (f *fixturePlanner) Check(context.Context) error { return nil }
func (f *fixturePlanner) Develop(ctx context.Context, in planningInput) (planningResponse, error) {
	f.calls.Add(1)
	if f.started != nil {
		f.started <- in
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return planningResponse{}, ctx.Err()
		}
	}
	return planningResponse{Received: true, RequestID: "fixture-request", Usage: &planningUsage{Input: 100, Output: 200, Estimate: 3300}, Output: &planningOutput{
		Reply: "Let a single lamp carry the song from dusk to morning.", Options: []planningOption{{"The night train", "Follow a conductor on her last round."}, {"Paper streets", "Build a town from old greeting cards."}},
		Questions: []string{"Who leaves the light on?"}, Shots: []planningShot{{Target: in.Shots[0].Target, Title: "The last departure", Action: "The conductor lifts a lantern."}, {Title: "Empty platform", Camera: "Hold the wide frame."}, {Title: "Spare angle"}},
	}}, nil
}
func testPlanner(t *testing.T, s *ProjectStore, f planningProvider) *planningService {
	t.Helper()
	service, err := newPlanningService(s, f, &fixturePlanner{})
	if err != nil {
		t.Fatal(err)
	}
	s.planner = service
	return service
}
func planningRecord(t *testing.T, s *ProjectStore, id string) (ProjectDocument, songPlanning) {
	t.Helper()
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	l, err := readPlanning(p)
	if err != nil {
		t.Fatal(err)
	}
	return p, l
}
func planningMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestPlanningPilotReviewAndRestore(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	other, err := s.Create("PRIVATE OTHER SONG", "Another project's unreleased treatment", "16:9")
	planningMust(t, err)
	image := []byte("\x89PNG\r\n\x1a\nfixture-original")
	p, err = s.ImportMedia(id, sid, "keyframe", "fixture.png", int64(len(image)), strings.NewReader(string(image)), 1, "", "")
	planningMust(t, err)
	source := list(list(p, "shots")[0], "assets")[0]
	f := &fixturePlanner{started: make(chan planningInput, 1), release: make(chan struct{})}
	service := testPlanner(t, s, f)
	planningMust(t, service.check(context.Background(), claudeSpec))
	token := "abc123abc123"
	rev := documentRevision(p)
	if service.submit(claudeSpec, id, token, planningTasks[0], "Give me two directions", rev, true) == nil {
		t.Fatal("zero allowance accepted a task")
	}
	planningMust(t, s.setPlanningAllowance(id, "5.00"))
	if service.submit(claudeSpec, id, token, planningTasks[0], "", rev, false) == nil {
		t.Fatal("missing consent")
	}
	planningMust(t, service.submit(claudeSpec, id, token, planningTasks[0], "Give me two directions", rev, true))
	select {
	case in := <-f.started:
		if strings.Contains(jsonText(in), "PRIVATE OTHER SONG") {
			t.Fatal("cross-project context")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	planningMust(t, service.submit(claudeSpec, id, token, planningTasks[0], "Give me two directions", rev, true))
	if service.submit(claudeSpec, id, "111222333444", planningTasks[0], "Again", rev, true) == nil {
		t.Fatal("second active task")
	}
	planningMust(t, s.addPlanningNote(shotText(other, "id"), "Still editing this song", "", "", 1))
	planningMust(t, s.addPlanningNote(id, "Keep the blue coat", "Wardrobe meeting", "", rev))
	close(f.release)
	service.workers.Wait()
	current, l := planningRecord(t, s, id)
	j := l.Jobs[0]
	if f.calls.Load() != 1 || j.Status != "review" || l.committed() != 3300 || j.Revision != rev || len(list(current, "shots")) != 1 {
		t.Fatalf("unexpected result %+v", j)
	}
	rev = documentRevision(current)
	if s.acceptPlanning(id, token, rev, []string{"shot-1"}, false) == nil {
		t.Fatal("stale proposal accepted")
	}
	if s.acceptPlanning(id, token, rev, []string{"shot-1", "invalid"}, true) == nil {
		t.Fatal("part of an invalid selection applied")
	}
	planningMust(t, s.acceptPlanning(id, token, rev, []string{"option-0", "shot-0", "shot-1"}, true))
	current, l = planningRecord(t, s, id)
	board := list(current, "shots")
	if len(board) != 2 || shotText(board[0], "id") != sid || shotText(board[0], "title") != "The last departure" || shotText(board[1], "title") != "Empty platform" || shotText(list(board[0], "assets")[0], "id") != shotText(source, "id") {
		t.Fatal("selected board changes or existing media lost")
	}
	planningMust(t, s.acceptPlanning(id, token, documentRevision(current), []string{"shot-1"}, true))
	planningMust(t, s.addPlanningNote(id, "The conductor does.", "", token+"/0", documentRevision(current)))
	current, l = planningRecord(t, s, id)
	ctx, err := planningContext(current, l, "Develop treatment", "Continue")
	planningMust(t, err)
	if len(ctx.Decisions) != 1 || ctx.Decisions[0].Title != "The night train" || len(ctx.OpenQuestions) != 0 || len(ctx.Notes) != 2 {
		t.Fatalf("wrong continuation: %+v", ctx)
	}
	noteID := l.Notes[0].ID
	if s.adoptPlanningNote(shotText(other, "id"), noteID, 2) == nil {
		t.Fatal("used another song's note as its direction")
	}
	planningMust(t, s.adoptPlanningNote(id, noteID, documentRevision(current)))
	current, l = planningRecord(t, s, id)
	manual, err := planningContext(current, l, "Develop treatment", "")
	planningMust(t, err)
	if len(manual.Decisions) != 1 || manual.Decisions[0].Text != "Keep the blue coat" || f.calls.Load() != 1 {
		t.Fatal("creator direction did not replace the earlier selection offline")
	}
	planningMust(t, s.acceptPlanning(id, token, documentRevision(current), []string{"option-0"}, true))
	current, l = planningRecord(t, s, id)
	if l.currentDirection(planningTasks[0]).Task != token || len(l.Decisions) != 3 {
		t.Fatal("could not return to an earlier concept")
	}
	rel, err := s.ExportReview(id)
	planningMust(t, err)
	z, err := zip.OpenReader(filepath.Join(s.path, id, rel))
	planningMust(t, err)
	file, err := z.Open("project.json")
	planningMust(t, err)
	exported, err := io.ReadAll(file)
	planningMust(t, err)
	file.Close()
	z.Close()
	if !strings.Contains(string(exported), "The night train") || !strings.Contains(string(exported), "fixture-request") {
		t.Fatal("review export lost planning record")
	}
	planningMust(t, s.Close())
	restore := t.TempDir()
	planningMust(t, os.CopyFS(restore, os.DirFS(s.path)))
	again, err := OpenProjectStore(restore, false)
	planningMust(t, err)
	defer again.Close()
	restored, record := planningRecord(t, again, id)
	data, err := os.ReadFile(filepath.Join(restore, id, shotText(source, "path")))
	planningMust(t, err)
	if string(data) != string(image) || jsonText(restored) != jsonText(current) || record.currentDecisions()[0].Task != token {
		t.Fatal("full-folder restore changed the project")
	}
}
func TestPlanningRecoveryKeepsUncertainCharge(t *testing.T) {
	s := testStore(t)
	id := shotText(createTestProject(t, s), "id")
	pending := "abcabc123123"
	interrupted := "defdef123123"
	planningMust(t, s.editPlanning(id, false, func(_ ProjectDocument, l *songPlanning) error {
		l.Allowance = 5000000
		l.Jobs = []planningJob{{ID: pending, Project: id, Status: "queued", Reserved: 320000}, {ID: interrupted, Project: id, Status: "running", Reserved: 320000}}
		return nil
	}))
	f := &fixturePlanner{}
	service := testPlanner(t, s, f)
	_, projected, err := service.preview(id)
	planningMust(t, err)
	_, unchanged := planningRecord(t, s, id)
	if projected.Jobs[1].Status != "unknown" || unchanged.Jobs[1].Status != "running" {
		t.Fatal("browsing must project recovery without persisting it")
	}
	planningMust(t, service.recoverProject(id))
	_, l := planningRecord(t, s, id)
	if f.calls.Load() != 0 || l.Jobs[0].Status != "cancelled" || l.Jobs[1].Status != "unknown" || l.committed() != 320000 {
		t.Fatal("recovery released or replayed an uncertain request")
	}
	planningMust(t, service.check(context.Background(), claudeSpec))
	if service.submit(claudeSpec, id, "222333444555", planningTasks[0], "New", 1, true) == nil {
		t.Fatal("unknown outcome did not block another task")
	}
	planningMust(t, service.stop(id, interrupted, true))
	_, l = planningRecord(t, s, id)
	if l.committed() != 320000 {
		t.Fatal("reconciliation erased unknown cost")
	}
}

type planningTransport func(*http.Request) (*http.Response, error)

func (f planningTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClaudeConnectionWithoutWorkspaceID(t *testing.T) {
	c := newClaudePlanner("")
	c.key = func(context.Context) (string, error) { return "fixture", nil }
	c.client.Transport = planningTransport(func(r *http.Request) (*http.Response, error) {
		if _, sent := r.Header[http.CanonicalHeaderKey("anthropic-workspace-id")]; sent {
			t.Fatal("scoped key received an empty workspace header")
		}
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"This request must include the anthropic-workspace-id header."}}`))}, nil
	})
	if err := c.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "settings.local.json") {
		t.Fatal("missing workspace instruction on connection check")
	}
}

func TestClaudePlanningWireAndCitations(t *testing.T) {
	checks, posts := 0, 0
	const workspaceID = "wrkspc_Fixture01"
	provider := newClaudePlanner(workspaceID)
	provider.key = func(context.Context) (string, error) { return "fixture-private-key", nil }
	provider.client.Transport = planningTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.anthropic.com" || r.Header.Get("x-api-key") != "fixture-private-key" || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatal("wrong host or auth")
		}
		if r.Header.Get("anthropic-workspace-id") != workspaceID {
			t.Fatal("missing Claude workspace on a planning request")
		}
		var result any = map[string]string{"id": planningModel}
		if r.URL.Path == "/v1/models/"+planningModel && r.Method == "GET" {
			checks++
		} else {
			if r.URL.Path != "/v1/messages" || r.Method != "POST" {
				t.Fatalf("unexpected %v", r.URL)
			}
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			planningMust(t, json.Unmarshal(b, &body))
			if body["model"] != planningModel || body["max_tokens"] != float64(3000) || strings.Contains(string(b), "fixture-private-key") {
				t.Fatal("bad body")
			}
			posts++
			usage := map[string]any{"input_tokens": 300, "output_tokens": 100}
			var blocks []any
			stop := "tool_use"
			if strings.Contains(string(b), "web_search_20250305") {
				stop = "end_turn"
				usage["server_tool_use"] = map[string]int{"web_search_requests": 1}
				url := "https://museum.example/exhibit"
				blocks = []any{map[string]any{"type": "web_search_tool_result", "content": []any{map[string]string{"type": "web_search_result", "url": url, "title": "Exhibit catalog"}}}, map[string]any{"type": "text", "text": "The catalog describes paper lamps.", "citations": []any{map[string]string{"type": "web_search_result_location", "url": url, "cited_text": "paper lamps"}}}}
			} else {
				blocks = []any{map[string]any{"type": "tool_use", "name": "propose", "input": map[string]any{"reply": "Use soft lighting.", "questions": []string{"Which station?"}, "sources": []any{map[string]string{"URL": "https://invented.example"}}}}}
			}
			result = map[string]any{"id": "msg_fixture", "model": planningModel, "stop_reason": stop, "usage": usage, "content": blocks}
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Request-Id": {"req_fixture"}}, Body: io.NopCloser(strings.NewReader(jsonText(result)))}, nil
	})
	planningMust(t, provider.Check(context.Background()))
	first, err := provider.Develop(context.Background(), planningInput{Task: "Discuss or revise"})
	planningMust(t, err)
	second, err := provider.Develop(context.Background(), planningInput{Task: researchTask})
	planningMust(t, err)
	if checks != 1 || posts != 2 || first.RequestID != "req_fixture" || len(first.Output.Sources) != 0 || second.Usage.Estimate != 12400 || len(second.Output.Sources) != 1 {
		t.Fatalf("wrong receipt %v / %v", first, second)
	}
	if _, err = researchOutput([]claudeBlock{{Type: "text", Text: "Claim without retrieval"}}); err == nil {
		t.Fatal("accepted invented research")
	}
	var msg claudeMessage
	planningMust(t, json.Unmarshal([]byte(`{"usage":{"input_tokens":30}}`), &msg))
	if msg.estimate(false) != nil {
		t.Fatal("unknown usage counted as free")
	}
	t.Setenv("ANTHROPIC_API_KEY", "fixture-private-key")
	t.Setenv("OPENAI_API_KEY", "fixture-openai-key")
	for _, entry := range childEnvironment() {
		if strings.HasPrefix(entry, "ANTHROPIC_API_KEY=") || strings.HasPrefix(entry, "OPENAI_API_KEY=") {
			t.Fatal("child inherited planning key")
		}
	}
}
