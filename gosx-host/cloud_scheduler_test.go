package main

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"m31labs.dev/gosx/scheduled"
)

// threadSafeFakeProvider wraps fakeGenerationProvider with a mutex so
// concurrent background scheduler ticks and test assertions stay 100% race-free.
type threadSafeFakeProvider struct {
	mu   sync.Mutex
	base *fakeGenerationProvider
}

func (p *threadSafeFakeProvider) Ready() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.base.Ready()
}

func (p *threadSafeFakeProvider) Call(endpoint string, body any, auth bool) (ProjectDocument, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.base.Call(endpoint, body, auth)
}

func (p *threadSafeFakeProvider) Download(id string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.base.Download(id)
}

func (p *threadSafeFakeProvider) stats() (images, videos, polls int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.base.images, p.base.videos, p.base.polls
}

func (p *threadSafeFakeProvider) setPollBehavior(status string, pollErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.base.pollStatus = status
	p.base.pollError = pollErr
}

// TestCloudPollerMoneySafetyNeverSubmitsQueuedOrRetriesUnknown proves the strict
// money-safety invariant: background polling NEVER submits a queued job, NEVER
// retries an unknown job, NEVER touches image jobs, and NEVER re-polls final jobs.
func TestCloudPollerMoneySafetyNeverSubmitsQueuedOrRetriesUnknown(t *testing.T) {
	store, _, baseFake, id, sid, aid := cloudFixture(t)
	safeFake := &threadSafeFakeProvider{base: baseFake}
	c, err := newCloudService(store, safeFake)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(id); err != nil {
		t.Fatal(err)
	}

	// 1. Queued video job (confirmed by user, NOT yet submitted, remote_id == "").
	queuedQuote := videoQuote(t, store, c, id, sid, aid)
	queuedID := shotText(queuedQuote, "id")
	if _, err := c.Submit(queuedID, true); err != nil {
		t.Fatal(err)
	}

	// 2. Plant synthetic jobs covering every non-pollable state directly in memory/disk:
	//    - unknown video job WITHOUT remote_id
	//    - unknown video job WITH a remote_id (must STILL never be polled!)
	//    - submitting video job WITHOUT remote_id
	//    - queued image job
	//    - failed video job WITH remote_id (final)
	//    - done video job WITH remote_id (final)
	//    - video job WITH result_file already downloaded
	nonPollable := []ProjectDocument{
		{"id": rawValue("deadbeef0001"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("unknown"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0002"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("unknown"), "remote_id": rawValue("vid_unknown_1"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0003"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("submitting"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0004"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("image"), "status": rawValue("queued"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0005"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("failed"), "remote_id": rawValue("vid_failed_1"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0006"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("done"), "remote_id": rawValue("vid_done_1"), "reserved_usd": rawValue(1.0)},
		{"id": rawValue("deadbeef0007"), "project_id": rawValue(id), "shot_id": rawValue(sid), "kind": rawValue("video"), "status": rawValue("recoverable"), "remote_id": rawValue("vid_local_1"), "result_file": rawValue("results/deadbeef0007/video.mp4"), "reserved_usd": rawValue(1.0)},
	}
	c.mu.Lock()
	for _, j := range nonPollable {
		if isPollableVideoJob(j) {
			c.mu.Unlock()
			t.Fatalf("isPollableVideoJob wrongly accepted %s (%s)", shotText(j, "id"), shotText(j, "status"))
		}
		c.jobs[shotText(j, "id")] = j
	}
	c.mu.Unlock()

	if isPollableVideoJob(c.jobs[queuedID]) {
		t.Fatal("isPollableVideoJob wrongly accepted a queued video job")
	}

	var pollCallbacks atomic.Int32
	poller, err := c.StartVideoPoller(CloudPollerOptions{
		Interval:        15 * time.Millisecond,
		Timeout:         2 * time.Second,
		ProgressTimeout: 1 * time.Second,
		Backoff:         scheduled.Fixed(10 * time.Millisecond),
		ShutdownGrace:   time.Second,
		OnPoll: func(_ string, _ ProjectDocument, _ error) {
			pollCallbacks.Add(1)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	poller.Stop()

	images, videos, polls := safeFake.stats()
	if images != 0 || videos != 0 || polls != 0 || pollCallbacks.Load() != 0 {
		t.Fatalf("MONEY SAFETY VIOLATION: poller made provider calls! images=%d videos=%d polls=%d callbacks=%d",
			images, videos, polls, pollCallbacks.Load())
	}
	if status, _ := cloudJobStatus(t, c, id, queuedID); status != "queued" {
		t.Fatalf("queued job status mutated by poller: %q", status)
	}
	if status := shotText(c.jobs["deadbeef0001"], "status"); status != "unknown" {
		t.Fatalf("unknown job mutated by poller: %q", status)
	}
}

func TestCloudPollerAdvancesConfirmedVideoJobBackoffAndStopsOnStoreClose(t *testing.T) {
	store, _, baseFake, id, sid, aid := cloudFixture(t)
	safeFake := &threadSafeFakeProvider{base: baseFake}
	c, err := newCloudService(store, safeFake)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(id); err != nil {
		t.Fatal(err)
	}

	// Submit and run the one explicit paid Process so the provider assigns remote_id and status=pending.
	baseFake.pending = true
	qid := shotText(videoQuote(t, store, c, id, sid, aid), "id")
	if _, err := c.Submit(qid, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Process(qid); err != nil {
		t.Fatal(err)
	}
	if status, _ := cloudJobStatus(t, c, id, qid); status != "pending" {
		t.Fatalf("expected pending after initial Process, got %q", status)
	}

	// Opt-in guarantee: without StartVideoPoller, zero background polls occur.
	if diag := c.VideoPollerStatus(); diag.Enabled {
		t.Fatal("poller must be opt-in and disabled by default")
	}
	_, videosBefore, pollsBefore := safeFake.stats()
	if videosBefore != 1 || pollsBefore != 1 {
		t.Fatalf("baseline stats unexpected: videos=%d polls=%d", videosBefore, pollsBefore)
	}

	// Inject a transient poll error first to verify recoverable backoff behavior.
	safeFake.setPollBehavior("in_progress", errors.New("temporary 503"))

	var errSeen atomic.Bool
	var finalSeen atomic.Bool
	_, err = c.StartVideoPoller(CloudPollerOptions{
		Interval:        20 * time.Millisecond,
		Timeout:         2 * time.Second,
		ProgressTimeout: 1 * time.Second,
		MaxAttempts:     3,
		Backoff:         scheduled.Exponential(15*time.Millisecond, 1.5, 60*time.Millisecond),
		ShutdownGrace:   time.Second,
		OnPoll: func(_ string, job ProjectDocument, pollErr error) {
			if pollErr != nil {
				errSeen.Store(true)
				// Clear the transient error and let provider report terminal failure so we don't need ffprobe.
				safeFake.setPollBehavior("failed", nil)
				return
			}
			if shotText(job, "status") == "failed" {
				finalSeen.Store(true)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if errSeen.Load() && finalSeen.Load() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !errSeen.Load() || !finalSeen.Load() {
		t.Fatalf("poller did not recover from transient error to terminal state: errSeen=%v finalSeen=%v diag=%+v",
			errSeen.Load(), finalSeen.Load(), c.VideoPollerStatus())
	}

	// Verify the paid submission endpoint was STILL called only once!
	_, videosAfter, pollsAfter := safeFake.stats()
	if videosAfter != 1 {
		t.Fatalf("paid video submission count = %d, want 1", videosAfter)
	}
	if pollsAfter < 3 {
		t.Fatalf("expected background polls after initial check, got %d", pollsAfter)
	}
	if status, _ := cloudJobStatus(t, c, id, qid); status != "failed" {
		t.Fatalf("final status = %q, want failed", status)
	}

	// Wait briefly and verify the final job is never polled again.
	time.Sleep(60 * time.Millisecond)
	_, _, pollsSteady := safeFake.stats()
	if pollsSteady != pollsAfter {
		t.Fatalf("final job was polled again: before=%d after=%d", pollsAfter, pollsSteady)
	}

	// ProjectStore.Close() must stop the watchdog poller cleanly.
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close failed: %v", err)
	}
	if diag := c.VideoPollerStatus(); diag.Enabled {
		t.Fatalf("poller still enabled after ProjectStore.Close(): %+v", diag)
	}
}
