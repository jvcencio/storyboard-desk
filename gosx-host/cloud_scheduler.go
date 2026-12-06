package main

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"m31labs.dev/gosx/scheduled"
)

const (
	cloudVideoPollTaskName = "cloud-video-poll"
	defaultPollInterval    = 15 * time.Second
	defaultPollTaskTimeout = 45 * time.Second
	defaultPollStallLimit  = 20 * time.Second
	defaultPollMaxAttempts = 3
	defaultPollBatchLimit  = 4
	defaultPollGrace       = 2 * time.Second
)

// CloudPollerOptions configures the opt-in background watchdog video-job poller.
type CloudPollerOptions struct {
	Interval        time.Duration
	Timeout         time.Duration
	ProgressTimeout time.Duration
	MaxAttempts     int
	MaxPollsPerTick int
	Backoff         scheduled.BackoffPolicy
	ShutdownGrace   time.Duration
	Logger          *slog.Logger
	OnPoll          func(jobID string, job ProjectDocument, err error)
}

type cloudPollerDiagnostic struct {
	Enabled bool                   `json:"enabled"`
	Polls   int64                  `json:"polls"`
	Errors  int64                  `json:"errors"`
	Tasks   []scheduled.TaskStatus `json:"tasks,omitempty"`
}

type cloudVideoPoller struct {
	cloud         *CloudService
	scheduler     *scheduled.Scheduler
	cancel        context.CancelFunc
	shutdownGrace time.Duration
	maxPerTick    int
	onPoll        func(jobID string, job ProjectDocument, err error)
	logger        *slog.Logger

	mu      sync.Mutex
	stopped bool

	polls  atomic.Int64
	errors atomic.Int64
}

// isPollableVideoJob enforces the strict money-safety invariant for background
// polling: ONLY confirmed in-flight video jobs that already hold a validated
// provider remote_id and have not reached a final or downloaded state may be
// polled automatically. Queued, submitting, unknown, image, and final jobs are
// unconditionally excluded.
func isPollableVideoJob(job ProjectDocument) bool {
	if job == nil || shotText(job, "kind") != "video" {
		return false
	}
	if cloudJobRuleFor(job).final {
		return false
	}
	rid := shotText(job, "remote_id")
	if rid == "" || !remoteJobID.MatchString(rid) {
		return false
	}
	if shotText(job, "result_file") != "" || shotText(job, "asset_id") != "" {
		return false
	}
	switch shotText(job, "status") {
	case "pending", "in_progress", "recoverable":
		return true
	default:
		return false
	}
}

func (c *CloudService) pollableVideoJobIDs(limit int) ([]string, error) {
	if limit <= 0 {
		limit = defaultPollBatchLimit
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return nil, err
	}
	type candidate struct {
		id        string
		createdAt string
	}
	candidates := make([]candidate, 0, len(c.jobs))
	for id, j := range c.jobs {
		if isPollableVideoJob(j) {
			candidates = append(candidates, candidate{id: id, createdAt: shotText(j, "created_at")})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].createdAt == candidates[j].createdAt {
			return candidates[i].id < candidates[j].id
		}
		return candidates[i].createdAt < candidates[j].createdAt
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	ids := make([]string, len(candidates))
	for i, item := range candidates {
		ids[i] = item.id
	}
	return ids, nil
}

// pollConfirmedVideoJob atomically re-verifies isPollableVideoJob under c.mu
// before advancing an existing confirmed video job by remote_id. Because
// remote_id is guaranteed non-empty and valid, c.process can never enter the
// paid submission branch or retry a queued/unknown job.
func (c *CloudService) pollConfirmedVideoJob(jid string) (ProjectDocument, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return nil, false, err
	}
	j, ok := c.jobs[jid]
	if !ok || !isPollableVideoJob(j) {
		return nil, false, nil
	}
	// Defense in depth: never invoke process unless remote_id is verified.
	if rid := shotText(j, "remote_id"); rid == "" || !remoteJobID.MatchString(rid) {
		return nil, false, nil
	}
	err := c.process(j)
	if err != nil {
		patch := ProjectDocument{
			"status":   rawValue("recoverable"),
			"message":  rawValue(err.Error()),
			"ended_at": rawValue(stamp()),
		}
		if e := c.update(j, patch); e != nil {
			return cloneDocument(j), true, fmt.Errorf("job state could not be saved; reconcile provider activity before generating again")
		}
	}
	return cloneDocument(j), true, err
}

// StartVideoPoller explicitly opts this CloudService into bounded, watchdog-
// guarded background polling of confirmed in-flight video jobs. It stops any
// prior poller attached to the ProjectStore and registers itself so
// ProjectStore.Close() always shuts it down cleanly.
func (c *CloudService) StartVideoPoller(opts CloudPollerOptions) (*cloudVideoPoller, error) {
	if c == nil || c.store == nil {
		return nil, fmt.Errorf("cloud service is unavailable")
	}
	if opts.Interval <= 0 {
		opts.Interval = defaultPollInterval
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultPollTaskTimeout
	}
	if opts.ProgressTimeout <= 0 {
		opts.ProgressTimeout = defaultPollStallLimit
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = defaultPollMaxAttempts
	}
	if opts.MaxPollsPerTick <= 0 {
		opts.MaxPollsPerTick = defaultPollBatchLimit
	}
	if opts.Backoff == nil {
		opts.Backoff = scheduled.Exponential(2*time.Second, 2.0, 30*time.Second)
	}
	if opts.ShutdownGrace <= 0 {
		opts.ShutdownGrace = defaultPollGrace
	}

	sched := scheduled.New(scheduled.Options{
		Logger:        opts.Logger,
		ShutdownGrace: opts.ShutdownGrace,
	})
	ctx, cancel := context.WithCancel(context.Background())
	poller := &cloudVideoPoller{
		cloud:         c,
		scheduler:     sched,
		cancel:        cancel,
		shutdownGrace: opts.ShutdownGrace,
		maxPerTick:    opts.MaxPollsPerTick,
		onPoll:        opts.OnPoll,
		logger:        opts.Logger,
	}

	err := sched.Register(scheduled.Task{
		Name:            cloudVideoPollTaskName,
		Schedule:        scheduled.Interval(opts.Interval),
		Timeout:         opts.Timeout,
		ProgressTimeout: opts.ProgressTimeout,
		MaxAttempts:     opts.MaxAttempts,
		Backoff:         opts.Backoff,
		Metadata: map[string]string{
			"subsystem": "cloud-video",
			"scope":     "confirmed-remote-id-only",
		},
		Fn: poller.pollTick,
	})
	if err != nil {
		cancel()
		return nil, err
	}

	c.store.featuresMu.Lock()
	previous := c.store.cloudPoller
	c.store.cloudPoller = poller
	c.store.featuresMu.Unlock()
	if previous != nil {
		previous.Stop()
	}

	sched.Start(ctx)
	if opts.Logger != nil {
		opts.Logger.Info("cloud video poller started", "interval", opts.Interval.String(), "progress_timeout", opts.ProgressTimeout.String())
	}
	return poller, nil
}

// StopVideoPoller stops any active background video-job poller on the store.
func (c *CloudService) StopVideoPoller() {
	if c == nil || c.store == nil {
		return
	}
	c.store.featuresMu.Lock()
	poller := c.store.cloudPoller
	c.store.cloudPoller = nil
	c.store.featuresMu.Unlock()
	if poller != nil {
		poller.Stop()
	}
}

func (c *CloudService) VideoPollerStatus() cloudPollerDiagnostic {
	if c == nil || c.store == nil {
		return cloudPollerDiagnostic{}
	}
	return c.store.videoPollerDiagnostic()
}

func (s *ProjectStore) videoPollerDiagnostic() cloudPollerDiagnostic {
	if s == nil {
		return cloudPollerDiagnostic{}
	}
	s.featuresMu.Lock()
	poller := s.cloudPoller
	s.featuresMu.Unlock()
	if poller == nil {
		return cloudPollerDiagnostic{}
	}
	return poller.Diagnostic()
}

func (p *cloudVideoPoller) pollTick(ctx context.Context, tick scheduled.TickHandle) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if tick != nil {
		tick.Progress("scanning confirmed video jobs")
	}
	ids, err := p.cloud.pollableVideoJobIDs(p.maxPerTick)
	if err != nil {
		p.errors.Add(1)
		if p.logger != nil {
			p.logger.Warn("cloud video poller scan failed", "error", err)
		}
		return err
	}
	if len(ids) == 0 {
		if tick != nil {
			tick.Progress("idle")
		}
		return nil
	}
	var firstErr error
	for _, jid := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if tick != nil {
			tick.Progress("polling video job " + jid)
		}
		job, polled, err := p.cloud.pollConfirmedVideoJob(jid)
		if !polled {
			continue
		}
		p.polls.Add(1)
		if err != nil {
			p.errors.Add(1)
			if firstErr == nil {
				firstErr = err
			}
			if p.logger != nil {
				p.logger.Warn("cloud video poll error", "job_id", jid, "error", err)
			}
		} else if p.logger != nil {
			p.logger.Info("cloud video job polled", "job_id", jid, "status", shotText(job, "status"))
		}
		if p.onPoll != nil {
			p.onPoll(jid, job, err)
		}
	}
	if tick != nil {
		tick.Progress("poll cycle complete")
	}
	return firstErr
}

// Stop halts the scheduler gracefully and waits for in-flight ticks to drain.
func (p *cloudVideoPoller) Stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	p.mu.Unlock()

	p.cancel()
	p.scheduler.Stop(p.shutdownGrace)
	if p.logger != nil {
		p.logger.Info("cloud video poller stopped", "polls", p.polls.Load(), "errors", p.errors.Load())
	}
}

func (p *cloudVideoPoller) Diagnostic() cloudPollerDiagnostic {
	if p == nil {
		return cloudPollerDiagnostic{}
	}
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	tasks, _ := p.scheduler.StatusLimit(4)
	return cloudPollerDiagnostic{
		Enabled: !stopped,
		Polls:   p.polls.Load(),
		Errors:  p.errors.Load(),
		Tasks:   tasks,
	}
}
