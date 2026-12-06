package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"m31labs.dev/gosx/desktop"
)

func TestDesktopRotatingLogAndBoundedTelemetryHealth(t *testing.T) {
	store := testStore(t)
	logDir := filepath.Join(store.path, "runtime")

	// Use a small MaxBytes so we can exercise real file rotation deterministically.
	rt, err := openDesktopRuntimeWithOptions(desktopRuntimeOptions{
		LogDir:   logDir,
		LogName:  "server",
		MaxBytes: 512,
		Keep:     2,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	if rt.Log == nil || rt.Logger == nil || filepath.Base(rt.LogPath) != "server.log" {
		t.Fatalf("unexpected rotating logger config: path=%q", rt.LogPath)
	}
	for i := range 25 {
		rt.Logger.Info("rotating runtime log check", "iteration", i, "payload", strings.Repeat("x", 48))
	}
	entries, err := os.ReadDir(logDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected rotated log files in %s, found %d", logDir, len(entries))
	}

	// Exercise all bounded telemetry metrics concurrently under -race.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				rt.RecordSave()
				rt.RecordExport()
				rt.RecordBlockingPreview()
				rt.RecordPolledJob()
			}
		}()
	}
	wg.Wait()
	rt.SetActiveRooms(2)

	snap := rt.MetricsSnapshot()
	if snap.Saves != 40 || snap.Exports != 40 || snap.BlockingPreviews != 40 || snap.PolledJobs != 40 || snap.ActiveRooms != 2 {
		t.Fatalf("unexpected metrics snapshot: %+v", snap)
	}
	if snap.Series == 0 || snap.Bytes <= 0 {
		t.Fatalf("expected bounded registry usage metadata, got %+v", snap)
	}

	// Verify /api/health preserves legacy contract, stays under 4096 bytes, and exposes safe diagnostics.
	h := &workspaceHandler{store: store, csrf: "health-csrf", runtime: rt}
	t.Cleanup(h.Close)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/api/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("/api/health returned %d", w.Code)
	}
	raw := w.Body.Bytes()
	if len(raw) >= 4096 {
		t.Fatalf("/api/health exceeded 4096-byte checkService/backgroundReady cap: %d bytes", len(raw))
	}
	if strings.Contains(string(raw), store.path) {
		t.Fatalf("/api/health leaked local filesystem path: %s", string(raw))
	}

	var health healthResponse
	if err := json.Unmarshal(raw, &health); err != nil {
		t.Fatalf("invalid /api/health JSON: %v", err)
	}
	if health.App != "Storyboard Desk" || health.Backend != "go" || health.Storage != storageIdentity(store.path) {
		t.Fatalf("legacy /api/health fields broken: %+v", health)
	}
	if health.Diagnostics.Metrics.Saves != 40 || health.Diagnostics.Metrics.Exports != 40 ||
		health.Diagnostics.Metrics.BlockingPreviews != 40 || health.Diagnostics.Metrics.PolledJobs != 40 {
		t.Fatalf("health diagnostics missing telemetry counts: %+v", health.Diagnostics.Metrics)
	}
	if !health.Diagnostics.Log.Rotating || health.Diagnostics.Log.File != "server.log" {
		t.Fatalf("health diagnostics missing rotating log info: %+v", health.Diagnostics.Log)
	}

	// Verify compatibility with checkService() and backgroundReady() over real HTTP!
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	if err := checkService(srv.URL + "/"); err != nil {
		t.Fatalf("checkService rejected upgraded /api/health: %v", err)
	}
	if ready, err := backgroundReady(srv.URL+"/", storageIdentity(store.path)); err != nil || !ready {
		t.Fatalf("backgroundReady rejected upgraded /api/health: ready=%v err=%v", ready, err)
	}
}

func TestDesktopRuntimeRejectsSymlinkLogDir(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "runtime")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if rt, err := openDesktopRuntime(dir); err == nil {
		_ = rt.Close()
		t.Fatal("openDesktopRuntime accepted a symlinked runtime log directory")
	}
}

func TestDesktopStudioMenuPlanAndActions(t *testing.T) {
	var navigated []string
	reloaded := false
	closed := false

	menu := desktopStudioMenu(desktopMenuActions{
		BaseURL:  "http://127.0.0.1:4492/",
		Navigate: func(raw string) { navigated = append(navigated, raw) },
		Reload:   func() { reloaded = true },
		Close:    func() { closed = true },
	})
	plan, err := desktop.BuildMenuPlan(menu)
	if err != nil {
		t.Fatalf("desktop.BuildMenuPlan rejected studio menu: %v", err)
	}
	if len(plan.Items) < 4 {
		t.Fatalf("expected File/Edit/View/Collaboration menus, got %d items", len(plan.Items))
	}

	// Trigger leaf callbacks directly to verify navigation, reload, and close wiring.
	for _, top := range menu.Items {
		if top.Submenu == nil {
			continue
		}
		for _, item := range top.Submenu.Items {
			if item.OnClick != nil {
				item.OnClick()
			}
		}
	}
	if !reloaded || !closed {
		t.Fatalf("expected reload=%v close=%v to fire", reloaded, closed)
	}
	wantFound := false
	for _, target := range navigated {
		if target == "http://127.0.0.1:4492/#live-room" {
			wantFound = true
		}
	}
	if !wantFound {
		t.Fatalf("Live Room menu item did not navigate to #live-room: %v", navigated)
	}

	opts := desktopWindowOptions("http://127.0.0.1:4492/", "/tmp/cache")
	if opts.AppID != desktopAppID || opts.Width != 1440 || opts.Height != 960 {
		t.Fatalf("unexpected desktop window options: %+v", opts)
	}
}
