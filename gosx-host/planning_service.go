package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

type planningService struct {
	store      *ProjectStore
	providers  map[string]*connectedPlanner
	slots      chan struct{}
	mu         sync.Mutex
	active     map[string]planningWorker
	saveErrors map[string]string
	closed     bool
	workers    sync.WaitGroup
}
type connectedPlanner struct {
	planningProvider
	verified atomic.Bool
}
type planningWorker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *ProjectStore) Planning() (*planningService, error) {
	s.featuresMu.Lock()
	defer s.featuresMu.Unlock()
	if s.planner == nil {
		var workspaceID string
		if s.settings != nil {
			workspaceID = s.settings.AnthropicWorkspaceID
		}
		p, err := newPlanningService(s, newClaudePlanner(workspaceID), newOpenAIPlanner())
		if err != nil {
			return nil, err
		}
		s.planner = p
	}
	return s.planner, nil
}
func newPlanningService(s *ProjectStore, claude, openAI planningProvider) (*planningService, error) {
	service := &planningService{store: s, slots: make(chan struct{}, 2), active: map[string]planningWorker{}, saveErrors: map[string]string{},
		providers: map[string]*connectedPlanner{claudeSpec.Name: {planningProvider: claude}, openAISpec.Name: {planningProvider: openAI}}}
	return service, nil
}

// Project the restart state without changing the saved receipt while browsing.
// The service mutex protects live workers, including the gap between recording
// a queued job and registering its worker.
func (s *planningService) interrupted(id string, l *songPlanning) bool {
	changed := false
	for i := range l.Jobs {
		j := &l.Jobs[i]
		if _, live := s.active[id+"/"+j.ID]; live {
			continue
		}
		switch j.Status {
		case "queued":
			j.Status, j.Message = "cancelled", "Stopped before submission when the app closed."
		case "running", "stopping":
			j.Status, j.Message = "unknown", "The app closed during submission. Check provider usage before sending another task."
		default:
			continue
		}
		changed = true
		j.Completed = stamp()
	}
	return changed
}

func (s *planningService) preview(id string) (ProjectDocument, songPlanning, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.store.Load(id)
	if err != nil {
		return nil, songPlanning{}, err
	}
	l, err := readPlanning(p)
	if err == nil {
		s.interrupted(id, &l)
	}
	return p, l, err
}

// Persist recovery only for the song targeted by a planning command.
func (s *planningService) recoverProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.editPlanning(id, false, func(_ ProjectDocument, l *songPlanning) error {
		if !s.interrupted(id, l) {
			return errNoProjectChange
		}
		return nil
	})
}
func activePlanningStatus(s string) bool { return s == "queued" || s == "running" || s == "stopping" }
func (s *planningService) check(ctx context.Context, spec plannerSpec) error {
	backend := s.providers[spec.Name]
	err := backend.Check(ctx)
	backend.verified.Store(err == nil)
	return err
}
func (s *planningService) saveError(project string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveErrors[project]
}
func (s *planningService) submit(spec plannerSpec, project, token, kind, prompt string, rev int, confirmed bool) error {
	if !confirmed {
		return fmt.Errorf("confirm this single paid planning request")
	}
	if !preparedJobID.MatchString(token) || !slices.Contains(planningTasks, kind) {
		return fmt.Errorf("reload the planning form and choose a task")
	}
	prompt = strings.TrimSpace(prompt)
	if len([]rune(prompt)) > 4000 {
		return fmt.Errorf("keep the request under 4,000 characters")
	}
	if prompt == "" {
		prompt = taskInstruction(kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("the planning workspace is closing")
	}
	var input planningInput
	created := false
	err := s.store.editPlanning(project, false, func(p ProjectDocument, l *songPlanning) error {
		if _, err := l.job(token); err == nil {
			return errNoProjectChange
		}
		if !s.providers[spec.Name].verified.Load() {
			return fmt.Errorf("check the %s connection first", spec.Label)
		}
		if documentRevision(p) != rev {
			return ErrRevision
		}
		if len(s.active) >= 8 {
			return fmt.Errorf("the planning queue is full; wait for a task to finish")
		}
		for _, j := range l.Jobs {
			if activePlanningStatus(j.Status) || j.Status == "unknown" {
				return fmt.Errorf("finish or reconcile the existing task for this song first")
			}
		}
		reserved := spec.reserve(kind)
		if l.Allowance-l.committed() < reserved {
			return fmt.Errorf("this task needs %s of remaining planning allowance", money(reserved))
		}
		var err error
		input, err = planningContext(p, *l, kind, prompt)
		if err != nil {
			return err
		}
		l.Jobs = append(l.Jobs, planningJob{ID: token, Project: project, Kind: kind, Prompt: prompt, Input: &input, Revision: rev, Provider: spec.Name, Model: spec.Model, Created: stamp(), Status: "queued", Reserved: reserved})
		created = true
		return nil
	})
	if err != nil || !created {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	key := project + "/" + token
	done := make(chan struct{})
	s.active[key] = planningWorker{cancel: cancel, done: done}
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		defer func() { cancel(); s.mu.Lock(); delete(s.active, key); close(done); s.mu.Unlock() }()
		if err := s.process(ctx, s.providers[spec.Name], project, token, input); err != nil {
			s.mu.Lock()
			s.saveErrors[project] = "The task receipt could not be saved. Reopen the app and check provider usage before continuing."
			s.mu.Unlock()
		}
	}()
	return nil
}

func (s *planningService) process(ctx context.Context, provider planningProvider, project, id string, in planningInput) error {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
	}
	sent := false
	err := s.store.editPlanning(project, false, func(_ ProjectDocument, l *songPlanning) error {
		j, err := l.job(id)
		if err != nil {
			return err
		}
		if j.Status != "queued" {
			return errNoProjectChange
		}
		if ctx.Err() != nil {
			j.Status, j.Completed = "cancelled", stamp()
			return nil
		}
		j.Status = "running"
		sent = true
		return nil
	})
	if err != nil || !sent {
		return err
	}
	result, providerErr := provider.Develop(ctx, in)
	return s.store.editPlanning(project, false, func(_ ProjectDocument, l *songPlanning) error {
		j, err := l.job(id)
		if err != nil {
			return err
		}
		j.RequestID, j.MessageID, j.Usage, j.Completed = result.RequestID, result.MessageID, result.Usage, stamp()
		switch {
		case result.Rejected:
			j.Status = "rejected"
		case providerErr != nil && !result.Received:
			j.Status = "unknown"
		case j.Status == "stopping":
			j.Status = "stopped"
		case providerErr != nil || result.Output == nil:
			j.Status = "failed"
		default:
			j.Status, j.Output = "review", result.Output
		}
		if providerErr != nil {
			j.Message = providerErr.Error()
		}
		return nil
	})
}
func (s *planningService) stop(project, task string, reconcile bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.store.editPlanning(project, false, func(_ ProjectDocument, l *songPlanning) error {
		j, err := l.job(task)
		if err != nil {
			return err
		}
		if reconcile {
			if j.Status != "unknown" {
				return fmt.Errorf("only an unknown request can be reconciled")
			}
			j.Status, j.Message = "reconciled", "Provider activity checked. The reservation remains because final usage is unknown."
			return nil
		}
		switch j.Status {
		case "queued":
			j.Status, j.Completed = "cancelled", stamp()
		case "running":
			j.Status = "stopping"
		default:
			return fmt.Errorf("this task is no longer queued or running")
		}
		return nil
	})
	if err == nil {
		if worker, ok := s.active[project+"/"+task]; ok {
			worker.cancel()
		}
	}
	return err
}
func (s *planningService) close() {
	s.mu.Lock()
	s.closed = true
	for _, worker := range s.active {
		worker.cancel()
	}
	s.mu.Unlock()
	s.workers.Wait()
}
