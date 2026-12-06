package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"m31labs.dev/gosx/desktop"
	"m31labs.dev/gosx/desktop/applog"
	"m31labs.dev/gosx/server"
	"m31labs.dev/gosx/telemetry"
	"m31labs.dev/gosx/telemetry/metric"
)

const (
	desktopAppTitle   = "Storyboard Desk · GoSX"
	desktopAppID      = "com.gosx.storyboarddesk"
	desktopAppVersion = "0.12.0"
	desktopLogMaxSize = 5 << 20
	desktopLogKeep    = 3
)

type runtimeMetricsSnapshot struct {
	Saves            uint64  `json:"saves"`
	Exports          uint64  `json:"exports"`
	BlockingPreviews uint64  `json:"blocking_previews"`
	ActiveRooms      float64 `json:"active_rooms"`
	PolledJobs       uint64  `json:"polled_jobs"`
	Series           int     `json:"series"`
	Bytes            int64   `json:"bytes"`
}

type healthDiagnostics struct {
	Metrics runtimeMetricsSnapshot `json:"metrics"`
	Poller  struct {
		Enabled bool  `json:"enabled"`
		Polls   int64 `json:"polls"`
		Errors  int64 `json:"errors"`
	} `json:"poller"`
	Log struct {
		Rotating bool   `json:"rotating"`
		File     string `json:"file,omitempty"`
	} `json:"log"`
}

type healthResponse struct {
	App         string            `json:"app"`
	Backend     string            `json:"backend"`
	Version     string            `json:"version"`
	Storage     string            `json:"storage"`
	Diagnostics healthDiagnostics `json:"diagnostics"`
}

// desktopRuntime owns the rotating applog file logger and bounded GoSX
// telemetry registry for a Storyboard Desk host instance.
type desktopRuntime struct {
	Log     *applog.Log
	Logger  *slog.Logger
	LogPath string

	app       *server.App
	telemetry *telemetry.Telemetry
	registry  *metric.Registry

	saves            *metric.Counter
	exports          *metric.Counter
	blockingPreviews *metric.Counter
	activeRooms      *metric.Gauge
	polledJobs       *metric.Counter

	mu     sync.Mutex
	closed bool
}

type desktopRuntimeOptions struct {
	LogDir   string
	LogName  string
	MaxBytes int64
	Keep     int
}

func openDesktopRuntime(dataDir string) (*desktopRuntime, error) {
	var logDir string
	if dataDir != "" {
		logDir = filepath.Join(dataDir, "runtime")
		if info, err := os.Lstat(logDir); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return nil, fmt.Errorf("runtime log path must be a regular directory")
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	return openDesktopRuntimeWithOptions(desktopRuntimeOptions{
		LogDir:   logDir,
		LogName:  "server",
		MaxBytes: desktopLogMaxSize,
		Keep:     desktopLogKeep,
	})
}

func openDesktopRuntimeWithOptions(opts desktopRuntimeOptions) (*desktopRuntime, error) {
	rt := &desktopRuntime{}
	if opts.LogDir != "" {
		name := opts.LogName
		if name == "" {
			name = "server"
		}
		maxBytes := opts.MaxBytes
		if maxBytes <= 0 {
			maxBytes = desktopLogMaxSize
		}
		keep := opts.Keep
		if keep <= 0 {
			keep = desktopLogKeep
		}
		logFile, err := applog.Open(applog.Options{
			Dir:      opts.LogDir,
			Name:     name,
			MaxBytes: maxBytes,
			Keep:     keep,
		})
		if err != nil {
			return nil, err
		}
		rt.Log = logFile
		rt.Logger = logFile.Logger()
		rt.LogPath = logFile.Path()
	}

	app := server.New()
	telOpts := telemetry.Defaults()
	telOpts.Identity = telemetry.Identity{App: "storyboard-desk", Version: desktopAppVersion}
	telOpts.Logger = rt.Logger
	telOpts.Listen.Addr = "off"
	telOpts.Metrics.MaxSeries = 256
	telOpts.Metrics.DisableRequests = true
	telOpts.Metrics.DisableOperations = true
	telOpts.Metrics.DisableClientEvents = true
	telOpts.Metrics.DisableRuntime = true
	telOpts.Metrics.DisableReadiness = true
	telOpts.Metrics.DisableScheduled = true
	telOpts.Activities.Disabled = true

	tel, err := telemetry.Enable(app, telOpts)
	if err != nil {
		if rt.Log != nil {
			_ = rt.Log.Close()
		}
		return nil, err
	}
	rt.app = app
	rt.telemetry = tel

	reg := tel.Metrics()
	if reg == nil {
		reg, err = metric.NewRegistry(metric.RegistryOptions{MaxSeries: 64, MaxBytes: 64 << 10})
		if err != nil {
			_ = rt.Close()
			return nil, err
		}
	}
	rt.registry = reg

	if err := rt.registerMetrics(reg); err != nil {
		_ = rt.Close()
		return nil, err
	}
	return rt, nil
}

func (rt *desktopRuntime) registerMetrics(reg *metric.Registry) error {
	savesVec, err := reg.NewCounter(metric.CounterOptions{
		Name: "storyboard_saves_total",
		Help: "Total saved storyboard project and shot edits.",
	})
	if err != nil {
		return err
	}
	if rt.saves, err = savesVec.Bind(); err != nil {
		return err
	}

	exportsVec, err := reg.NewCounter(metric.CounterOptions{
		Name: "storyboard_exports_total",
		Help: "Total storyboard review and handoff exports.",
	})
	if err != nil {
		return err
	}
	if rt.exports, err = exportsVec.Bind(); err != nil {
		return err
	}

	previewsVec, err := reg.NewCounter(metric.CounterOptions{
		Name: "storyboard_blocking_previews_total",
		Help: "Total 3D blocking preview and poster captures.",
	})
	if err != nil {
		return err
	}
	if rt.blockingPreviews, err = previewsVec.Bind(); err != nil {
		return err
	}

	roomsVec, err := reg.NewGauge(metric.GaugeOptions{
		Name: "storyboard_active_rooms",
		Help: "Number of active in-process collaborative live rooms.",
	})
	if err != nil {
		return err
	}
	if rt.activeRooms, err = roomsVec.Bind(); err != nil {
		return err
	}

	polledVec, err := reg.NewCounter(metric.CounterOptions{
		Name: "storyboard_polled_jobs_total",
		Help: "Total background video-job status polls executed.",
	})
	if err != nil {
		return err
	}
	if rt.polledJobs, err = polledVec.Bind(); err != nil {
		return err
	}
	return nil
}

func (rt *desktopRuntime) loggerOrNil() *slog.Logger {
	if rt == nil {
		return nil
	}
	return rt.Logger
}

func (rt *desktopRuntime) RecordSave() {
	if rt != nil && rt.saves != nil {
		rt.saves.Add(1)
	}
}

func (rt *desktopRuntime) RecordExport() {
	if rt != nil && rt.exports != nil {
		rt.exports.Add(1)
	}
}

func (rt *desktopRuntime) RecordBlockingPreview() {
	if rt != nil && rt.blockingPreviews != nil {
		rt.blockingPreviews.Add(1)
	}
}

func (rt *desktopRuntime) SetActiveRooms(count int) {
	if rt != nil && rt.activeRooms != nil {
		if count < 0 {
			count = 0
		}
		_ = rt.activeRooms.Set(float64(count))
	}
}

func (rt *desktopRuntime) RecordPolledJob() {
	if rt != nil && rt.polledJobs != nil {
		rt.polledJobs.Add(1)
	}
}

func (rt *desktopRuntime) MetricsSnapshot() runtimeMetricsSnapshot {
	var out runtimeMetricsSnapshot
	if rt == nil || rt.registry == nil {
		return out
	}
	usage := rt.registry.Usage()
	out.Series = usage.Samples
	out.Bytes = usage.Bytes
	_ = rt.registry.WithSnapshot(context.Background(), func(snap metric.Snapshot) error {
		for _, fam := range snap.Families {
			if len(fam.Series) == 0 {
				continue
			}
			s := fam.Series[0]
			switch fam.Name {
			case "storyboard_saves_total":
				out.Saves = s.Counter
			case "storyboard_exports_total":
				out.Exports = s.Counter
			case "storyboard_blocking_previews_total":
				out.BlockingPreviews = s.Counter
			case "storyboard_active_rooms":
				out.ActiveRooms = s.Gauge
			case "storyboard_polled_jobs_total":
				out.PolledJobs = s.Counter
			}
		}
		return nil
	})
	return out
}

func (rt *desktopRuntime) Close() error {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return nil
	}
	rt.closed = true
	rt.mu.Unlock()

	var err error
	if rt.telemetry != nil && rt.telemetry.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = errors.Join(err, rt.telemetry.Close(ctx))
		cancel()
	}
	if rt.Log != nil {
		err = errors.Join(err, rt.Log.Close())
	}
	return err
}

func (h *workspaceHandler) serveHealth(rw http.ResponseWriter) {
	resp := healthResponse{
		App:     "Storyboard Desk",
		Backend: "go",
		Version: desktopAppVersion,
		Storage: storageIdentity(h.store.path),
	}
	activeRooms := 0
	h.saveMu.Lock()
	rooms := h.liveRooms
	rt := h.runtime
	h.saveMu.Unlock()
	if rooms != nil {
		activeRooms = rooms.ActiveCount()
	}
	if rt != nil {
		rt.SetActiveRooms(activeRooms)
		resp.Diagnostics.Metrics = rt.MetricsSnapshot()
		if rt.Log != nil {
			resp.Diagnostics.Log.Rotating = true
			resp.Diagnostics.Log.File = filepath.Base(rt.LogPath)
		}
	} else {
		resp.Diagnostics.Metrics.ActiveRooms = float64(activeRooms)
	}
	if h.store != nil {
		poller := h.store.videoPollerDiagnostic()
		resp.Diagnostics.Poller.Enabled = poller.Enabled
		resp.Diagnostics.Poller.Polls = poller.Polls
		resp.Diagnostics.Poller.Errors = poller.Errors
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(resp)
}

type desktopMenuActions struct {
	Navigate func(rawURL string)
	Reload   func()
	Close    func()
	BaseURL  string
}

func desktopWindowOptions(target, userDataDir string) desktop.Options {
	return desktop.Options{
		Title:           desktopAppTitle,
		AppID:           desktopAppID,
		Version:         desktopAppVersion,
		Width:           1440,
		Height:          960,
		URL:             target,
		UserDataDir:     userDataDir,
		BackgroundColor: "#f4f3ed",
		NativeBridge:    false,
	}
}

func desktopStudioMenu(actions desktopMenuActions) desktop.Menu {
	nav := func(suffix string) func() {
		return func() {
			if actions.Navigate != nil && actions.BaseURL != "" {
				actions.Navigate(actions.BaseURL + suffix)
			}
		}
	}
	return desktop.Menu{
		Items: []desktop.MenuItem{
			{
				ID:    "file",
				Label: "&File",
				Submenu: &desktop.Menu{
					Items: []desktop.MenuItem{
						{ID: "file.new", Label: "&New Story...", Accelerator: "Mod+N", OnClick: nav("#new-project")},
						{ID: "file.exports", Label: "&Exports", OnClick: nav("?view=exports")},
						{Separator: true},
						{ID: "file.reload", Label: "&Reload Workspace", Accelerator: "Mod+R", OnClick: actions.Reload},
						{Separator: true},
						{ID: "file.close", Label: "&Close Window", Accelerator: "Mod+W", OnClick: actions.Close},
					},
				},
			},
			{
				ID:    "edit",
				Label: "&Edit",
				Submenu: &desktop.Menu{
					Items: []desktop.MenuItem{
						{ID: "edit.undo", Label: "&Undo", Role: desktop.MenuRoleUndo},
						{ID: "edit.redo", Label: "&Redo", Role: desktop.MenuRoleRedo},
						{Separator: true},
						{ID: "edit.cut", Label: "Cu&t", Role: desktop.MenuRoleCut},
						{ID: "edit.copy", Label: "&Copy", Role: desktop.MenuRoleCopy},
						{ID: "edit.paste", Label: "&Paste", Role: desktop.MenuRolePaste},
						{ID: "edit.select_all", Label: "Select &All", Role: desktop.MenuRoleSelectAll},
					},
				},
			},
			{
				ID:    "view",
				Label: "&View",
				Submenu: &desktop.Menu{
					Items: []desktop.MenuItem{
						{ID: "view.board", Label: "&Storyboard", Accelerator: "Alt+1", OnClick: nav("?view=board")},
						{ID: "view.review", Label: "&Review Sequence", Accelerator: "Alt+2", OnClick: nav("?view=review")},
						{ID: "view.library", Label: "Media &Library", Accelerator: "Alt+3", OnClick: nav("?view=library")},
						{ID: "view.generate", Label: "&Generate", Accelerator: "Alt+4", OnClick: nav("?view=generate")},
						{ID: "view.music", Label: "&Music && Lyrics", Accelerator: "Alt+5", OnClick: nav("?view=music")},
						{ID: "view.sections", Label: "Song &Sections", Accelerator: "Alt+6", OnClick: nav("?view=sections")},
					},
				},
			},
			{
				ID:    "collab",
				Label: "&Collaboration",
				Submenu: &desktop.Menu{
					Items: []desktop.MenuItem{
						{ID: "collab.live_room", Label: "&Live Room Controls", OnClick: nav("#live-room")},
						{ID: "collab.health", Label: "Runtime &Diagnostics", OnClick: nav("api/health")},
					},
				},
			},
		},
	}
}

func applyDesktopMenu(app *desktop.App, baseURL string, logger *slog.Logger) error {
	if app == nil {
		return nil
	}
	menu := desktopStudioMenu(desktopMenuActions{
		BaseURL: baseURL,
		Navigate: func(raw string) {
			_ = app.Navigate(raw)
		},
		Reload: func() {
			_ = app.Reload()
		},
		Close: func() {
			_ = app.Close()
		},
	})
	if _, err := desktop.BuildMenuPlan(menu); err != nil {
		return err
	}
	if err := app.SetMenuBar(menu); err != nil {
		if errors.Is(err, desktop.ErrUnsupported) {
			if logger != nil {
				logger.Info("desktop menu bar unsupported on this platform")
			}
			return nil
		}
		return err
	}
	return nil
}
