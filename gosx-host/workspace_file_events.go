package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Progress is tied to a single, explicit browser request. Disconnecting
// cancels the read. No job, cached project state or report is persisted.
func (h *workspaceHandler) fileEvents(rw http.ResponseWriter, r *http.Request) {
	if !h.store.lab && !h.store.inspect {
		http.NotFound(rw, r)
		return
	}
	q := r.URL.Query()
	mode := q.Get("check")
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") || mode != "files" && mode != "hashes" {
		http.Error(rw, "Choose a source check in Readiness", http.StatusForbidden)
		return
	}
	rw.Header().Set("Content-Type", "text/event-stream")
	rw.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	controller := http.NewResponseController(rw)
	send := func(event string, payload any) {
		body, err := json.Marshal(payload)
		if err == nil {
			_, err = fmt.Fprintf(rw, "event: %s\ndata: %s\n\n", event, body)
		}
		if err != nil || controller.Flush() != nil {
			cancel()
		}
	}
	send("checking", map[string]any{"Label": "Reading saved board…"})
	if ctx.Err() != nil {
		return
	}
	p, e := h.store.snapshot(q.Get("project"))
	if e != nil || q.Get("revision") != strconv.Itoa(documentRevision(p.document)) {
		send("stopped", "The saved board changed or became unavailable. Refresh before checking files.")
		return
	}
	w := workspacePage{project: p.document, shots: p.shots, store: h.store}
	var next time.Time
	w.files = w.scanFiles(ctx, mode == "hashes", func(index, total int, fraction float64, label string) {
		now := time.Now()
		if now.Before(next) || ctx.Err() != nil {
			return
		}
		next = now.Add(120 * time.Millisecond)
		send("checking", map[string]any{"Label": fmt.Sprintf("%d of %d · %s", index+1, total, label), "Progress": (float64(index) + fraction) / float64(total)})
	})
	if ctx.Err() != nil {
		return
	}
	if w.files.interrupted != "" {
		send("stopped", w.files.interrupted)
		return
	}
	send("complete", w.sourceResults())
}
