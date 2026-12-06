package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
)

const maxManagedLiveRooms = 4

type liveRoomSnapshot struct {
	Active      bool   `json:"active"`
	ProjectID   string `json:"project_id"`
	URL         string `json:"url,omitempty"`
	ListenAddr  string `json:"listen_addr,omitempty"`
	Invite      string `json:"invite,omitempty"`
	Connected   int    `json:"connected"`
	Revision    int    `json:"revision"`
	CRDTChanges int    `json:"crdt_changes"`
	StartedAt   string `json:"started_at,omitempty"`
}

type managedLiveRoom struct {
	projectID  string
	room       *storyboardRoom
	server     *http.Server
	listener   net.Listener
	url        string
	listenAddr string
	startedAt  time.Time
	done       chan struct{}
}

func (e *managedLiveRoom) snapshot() liveRoomSnapshot {
	if e == nil || e.room == nil {
		return liveRoomSnapshot{}
	}
	return liveRoomSnapshot{
		Active:      true,
		ProjectID:   e.projectID,
		URL:         e.url,
		ListenAddr:  e.listenAddr,
		Invite:      e.room.invite,
		Connected:   e.room.connectedCount(),
		Revision:    e.room.currentRevision(),
		CRDTChanges: e.room.crdt.ChangeCount(),
		StartedAt:   e.startedAt.UTC().Format(time.RFC3339),
	}
}

// liveRoomManager hosts scoped storyboardRoom listeners in-process on loopback
// ports sharing the live ProjectStore, so hosts never have to close Storyboard
// Desk to collaborate live.
type liveRoomManager struct {
	mu            sync.Mutex
	rooms         map[string]*managedLiveRoom
	onCountChange func(int)
	logger        *slog.Logger
}

func newLiveRoomManager() *liveRoomManager {
	return &liveRoomManager{rooms: map[string]*managedLiveRoom{}}
}

func (m *liveRoomManager) Start(store *ProjectStore, projectID string, port int, origin *url.URL) (liveRoomSnapshot, error) {
	if store == nil {
		return liveRoomSnapshot{}, fmt.Errorf("project store is unavailable")
	}
	if !projectIDPattern.MatchString(projectID) {
		return liveRoomSnapshot{}, fmt.Errorf("choose an existing project before starting a live room")
	}
	if port < 0 || port > 65535 {
		return liveRoomSnapshot{}, fmt.Errorf("choose a loopback port from 0 to 65535")
	}

	m.mu.Lock()
	if existing, ok := m.rooms[projectID]; ok {
		snap := existing.snapshot()
		m.mu.Unlock()
		return snap, nil
	}
	if len(m.rooms) >= maxManagedLiveRooms {
		m.mu.Unlock()
		return liveRoomSnapshot{}, fmt.Errorf("stop an active live room before starting more than %d rooms", maxManagedLiveRooms)
	}
	m.mu.Unlock()

	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return liveRoomSnapshot{}, fmt.Errorf("could not open live room listener: %w", err)
	}

	roomOrigin := origin
	if roomOrigin == nil {
		roomOrigin = &url.URL{Scheme: "http", Host: listener.Addr().String()}
	}
	room, err := newStoryboardRoom(store, projectID, roomOrigin)
	if err != nil {
		_ = listener.Close()
		return liveRoomSnapshot{}, err
	}

	srv := &http.Server{
		Handler:           room,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	entry := &managedLiveRoom{
		projectID:  projectID,
		room:       room,
		server:     srv,
		listener:   listener,
		url:        roomOrigin.String() + "/",
		listenAddr: listener.Addr().String(),
		startedAt:  time.Now().UTC(),
		done:       make(chan struct{}),
	}

	m.mu.Lock()
	if existing, ok := m.rooms[projectID]; ok {
		snap := existing.snapshot()
		m.mu.Unlock()
		_ = listener.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = room.hub.Close(ctx)
		cancel()
		return snap, nil
	}
	if len(m.rooms) >= maxManagedLiveRooms {
		m.mu.Unlock()
		_ = listener.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = room.hub.Close(ctx)
		cancel()
		return liveRoomSnapshot{}, fmt.Errorf("stop an active live room before starting more than %d rooms", maxManagedLiveRooms)
	}
	m.rooms[projectID] = entry
	count := len(m.rooms)
	onChange := m.onCountChange
	logger := m.logger
	m.mu.Unlock()

	go func() {
		defer close(entry.done)
		_ = srv.Serve(listener)
	}()

	if onChange != nil {
		onChange(count)
	}
	if logger != nil {
		logger.Info("live room started", "project_id", projectID, "url", entry.url, "listen_addr", entry.listenAddr)
	}
	return entry.snapshot(), nil
}

func (m *liveRoomManager) shutdownEntry(entry *managedLiveRoom) {
	if entry == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = entry.server.Shutdown(ctx)
	if entry.room != nil && entry.room.hub != nil {
		_ = entry.room.hub.Close(ctx)
	}
	<-entry.done
}

func (m *liveRoomManager) Stop(projectID string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	entry, ok := m.rooms[projectID]
	if ok {
		delete(m.rooms, projectID)
	}
	count := len(m.rooms)
	onChange := m.onCountChange
	logger := m.logger
	m.mu.Unlock()
	if !ok {
		return false
	}
	m.shutdownEntry(entry)
	if onChange != nil {
		onChange(count)
	}
	if logger != nil {
		logger.Info("live room stopped", "project_id", projectID, "listen_addr", entry.listenAddr)
	}
	return true
}

func (m *liveRoomManager) StopAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	entries := make([]*managedLiveRoom, 0, len(m.rooms))
	for id, entry := range m.rooms {
		entries = append(entries, entry)
		delete(m.rooms, id)
	}
	onChange := m.onCountChange
	logger := m.logger
	m.mu.Unlock()

	for _, entry := range entries {
		m.shutdownEntry(entry)
		if logger != nil {
			logger.Info("live room stopped", "project_id", entry.projectID, "listen_addr", entry.listenAddr)
		}
	}
	if len(entries) > 0 && onChange != nil {
		onChange(0)
	}
}

func (m *liveRoomManager) Status(projectID string) liveRoomSnapshot {
	if m == nil || projectID == "" {
		return liveRoomSnapshot{ProjectID: projectID}
	}
	m.mu.Lock()
	entry := m.rooms[projectID]
	m.mu.Unlock()
	if entry == nil {
		return liveRoomSnapshot{ProjectID: projectID}
	}
	return entry.snapshot()
}

func (m *liveRoomManager) ActiveCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rooms)
}

func (m *liveRoomManager) Room(projectID string) *storyboardRoom {
	if m == nil || projectID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if entry := m.rooms[projectID]; entry != nil {
		return entry.room
	}
	return nil
}

// NotifySave mirrors a host-side save into the active live room's CRDT mirror
// and broadcasts the new revision to connected collaborators.
func (m *liveRoomManager) NotifySave(projectID string, revision int, message string) {
	if m == nil || projectID == "" {
		return
	}
	room := m.Room(projectID)
	if room == nil {
		return
	}
	room.publishFrom(revision, "host", message)
}

func (h *workspaceHandler) roomManager() *liveRoomManager {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	if h.liveRooms == nil {
		h.liveRooms = newLiveRoomManager()
		if h.runtime != nil {
			h.liveRooms.logger = h.runtime.Logger
			h.liveRooms.onCountChange = h.runtime.SetActiveRooms
		}
	}
	return h.liveRooms
}

func (h *workspaceHandler) Close() {
	h.saveMu.Lock()
	rooms := h.liveRooms
	h.saveMu.Unlock()
	if rooms != nil {
		rooms.StopAll()
	}
}

func (h *workspaceHandler) roomStatus(projectID string) liveRoomSnapshot {
	if projectID == "" {
		return liveRoomSnapshot{}
	}
	h.saveMu.Lock()
	rooms := h.liveRooms
	h.saveMu.Unlock()
	if rooms == nil {
		return liveRoomSnapshot{ProjectID: projectID}
	}
	return rooms.Status(projectID)
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCaptureWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (h *workspaceHandler) serveCoreAction(rw http.ResponseWriter, r *http.Request, handler action.Handler) {
	capture := &statusCaptureWriter{ResponseWriter: rw}
	h.serveFormAction(capture, r, handler)
	if capture.status >= 200 && capture.status < 400 {
		h.notifyHostSave(r.PostForm.Get("project"), nil, r.URL.Path)
	}
}

func (h *workspaceHandler) notifyHostSave(projectID string, updated ProjectDocument, actionPath string) {
	if h.runtime != nil {
		h.runtime.RecordSave()
	}
	if projectID == "" && updated != nil {
		projectID = shotText(updated, "id")
	}
	if projectID == "" {
		return
	}
	h.saveMu.Lock()
	rooms := h.liveRooms
	h.saveMu.Unlock()
	if rooms == nil {
		return
	}
	rev := 0
	if updated != nil {
		rev = documentRevision(updated)
	}
	msg := "Host " + strings.TrimPrefix(actionPath, "/")
	if msg == "Host " {
		msg = "Host save"
	}
	rooms.NotifySave(projectID, rev, msg)
}

func (h *workspaceHandler) liveRoomCommand(rw http.ResponseWriter, r *http.Request) {
	values := r.PostForm
	projectID := strings.TrimSpace(values.Get("project"))
	shotID := values.Get("shot")
	view := values.Get("view")
	if view == "" {
		view = "board"
	}
	scene := values.Get("scene_filter")
	wantsJSON := action.WantsJSON(r) || strings.Contains(r.Header.Get("Accept"), "application/json")

	mgr := h.roomManager()
	switch r.URL.Path {
	case "/room/start":
		port := 0
		if rawPort := strings.TrimSpace(values.Get("room_port")); rawPort != "" {
			parsed, err := strconv.Atoi(rawPort)
			if err != nil || parsed < 0 || parsed > 65535 {
				h.liveRoomError(rw, r, projectID, shotID, view, values, wantsJSON, fmt.Errorf("choose a loopback port from 0 to 65535"))
				return
			}
			port = parsed
		}
		var origin *url.URL
		if rawOrigin := strings.TrimSpace(values.Get("share_origin")); rawOrigin != "" {
			parsed, err := parseShareOrigin(rawOrigin)
			if err != nil {
				h.liveRoomError(rw, r, projectID, shotID, view, values, wantsJSON, err)
				return
			}
			origin = parsed
		}
		snap, err := mgr.Start(h.store, projectID, port, origin)
		if err != nil {
			h.liveRoomError(rw, r, projectID, shotID, view, values, wantsJSON, err)
			return
		}
		if wantsJSON {
			rw.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(rw).Encode(snap)
			return
		}
		http.Redirect(rw, r, pageURL(projectID, view, shotID, scene), http.StatusSeeOther)
	case "/room/stop":
		if !projectIDPattern.MatchString(projectID) {
			h.liveRoomError(rw, r, projectID, shotID, view, values, wantsJSON, fmt.Errorf("choose an existing project"))
			return
		}
		stopped := mgr.Stop(projectID)
		if wantsJSON {
			rw.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(rw).Encode(map[string]any{"stopped": stopped, "project_id": projectID, "active": false})
			return
		}
		http.Redirect(rw, r, pageURL(projectID, view, shotID, scene), http.StatusSeeOther)
	default:
		http.NotFound(rw, r)
	}
}

func (h *workspaceHandler) liveRoomError(rw http.ResponseWriter, r *http.Request, projectID, shotID, view string, values url.Values, wantsJSON bool, err error) {
	if wantsJSON {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(rw).Encode(map[string]string{"error": err.Error()})
		return
	}
	q := r.URL.Query()
	q.Set("project", projectID)
	q.Set("shot", shotID)
	q.Set("view", view)
	r.URL.RawQuery = q.Encode()
	h.render(rw, r, http.StatusBadRequest, formFailure(r.URL.Path, formValues(values), err))
}

func collaboratorLabel(count int) string {
	if count == 1 {
		return "1 collaborator online"
	}
	return fmt.Sprintf("%d collaborators online", count)
}

func (w workspacePage) liveRoomCard() gosx.Node {
	if w.shared || w.project == nil {
		return gosx.Fragment()
	}
	status := w.liveRoom
	if !status.Active {
		start := w.controls("/room/start")
		start = append(start,
			el("label", txt("Port (0 = automatic)"), el("input", attrs("type", "number", "name", "room_port", "value", "0", "min", "0", "max", "65535", "step", "1"))),
			button("Start live room"),
		)
		return cls("details", "paper live-room-card", attrs("id", "live-room", "data-live-room", "inactive"),
			el("summary", txt("Live Room · Offline")),
			el("p", attrs("class", "fine"), txt("Host an invite-only collaborative board on loopback while keeping Storyboard Desk open.")),
			el("form", start...),
		)
	}
	stop := w.controls("/room/stop")
	stop = append(stop, el("button", attrs("type", "submit", "class", "button secondary"), txt("Stop live room")))
	return cls("section", "paper live-room-card", attrs(
		"id", "live-room",
		"data-live-room", "active",
		"data-room-url", status.URL,
		"data-room-connected", strconv.Itoa(status.Connected),
		"data-room-crdt-changes", strconv.Itoa(status.CRDTChanges),
	),
		cls("p", "eyebrow", txt("LIVE ROOM · ACTIVE")),
		el("p", attrs("id", "live-room-online", "role", "status"), txt(fmt.Sprintf("%s · revision %d · %d CRDT changes", collaboratorLabel(status.Connected), status.Revision, status.CRDTChanges))),
		el("label", txt("Room URL"),
			el("input", attrs("id", "live-room-url", "type", "text", "readonly", "readonly", "value", status.URL)),
			el("button", attrs("type", "button", "class", "button secondary", "data-copy", "live-room-url"), txt("Copy room URL")),
			link("Open room ↗", status.URL, "button secondary"),
		),
		el("label", txt("Invite code"),
			el("input", attrs("id", "live-room-invite", "type", "text", "readonly", "readonly", "value", status.Invite)),
			el("button", attrs("type", "button", "class", "button secondary", "data-copy", "live-room-invite"), txt("Copy invite code")),
		),
		el("form", stop...),
	)
}
