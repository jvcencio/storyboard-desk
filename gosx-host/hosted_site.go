package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
	"m31labs.dev/gosx/auth"
	"m31labs.dev/gosx/hub"
	"m31labs.dev/gosx/ratelimit"
	"m31labs.dev/gosx/session"
)

const hostedEventsPath = "/hosted/events"

type hostedSiteOptions struct {
	Store           *ProjectStore
	Origin          *url.URL
	SessionSecret   string
	HostToken       string
	EditorInvite    string
	ViewerInvite    string
	MCPToken        string
	MCPTokenRole    string
	AllowedProjects []string
	GoogleOAuth     hostedGoogleOAuthConfig
	Now             func() time.Time

	JoinRateLimit  int
	MCPRateLimit   int
	WriteRateLimit int
	RateWindow     time.Duration
}

type hostedCollaborator struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	Shot string `json:"shot,omitempty"`
}

type hostedProjectHub struct {
	projectID string
	hub       *hub.Hub

	mu       sync.Mutex
	revision int
	clients  map[string]hostedCollaborator // clientID -> collaborator presence
}

type hostedHubs struct {
	origin *url.URL

	mu   sync.Mutex
	hubs map[string]*hostedProjectHub
}

func newHostedHubs(origin *url.URL) *hostedHubs {
	return &hostedHubs{
		origin: origin,
		hubs:   map[string]*hostedProjectHub{},
	}
}

func (hh *hostedHubs) getOrCreate(projectID string, initialRevision int) *hostedProjectHub {
	hh.mu.Lock()
	defer hh.mu.Unlock()
	if ph, ok := hh.hubs[projectID]; ok {
		ph.mu.Lock()
		ph.revision = max(ph.revision, initialRevision)
		ph.mu.Unlock()
		return ph
	}
	h := hub.New("storyboard-" + projectID)
	h.RequireOrigin = true
	h.MaxClients = 64
	h.MaxMessagesPerSecond = 8
	if hh.origin != nil {
		expected := hh.origin.String()
		h.CheckOrigin = func(r *http.Request) bool {
			return r.Header.Get("Origin") == expected
		}
	}
	ph := &hostedProjectHub{
		projectID: projectID,
		hub:       h,
		revision:  initialRevision,
		clients:   map[string]hostedCollaborator{},
	}
	h.On("join", func(ctx *hub.Context) {
		if ctx != nil && ctx.Client != nil {
			name, _ := ctx.Client.Metadata("name")
			role, _ := ctx.Client.Metadata("role")
			shot, _ := ctx.Client.Metadata("shot")
			ph.mu.Lock()
			ph.clients[ctx.Client.ID] = hostedCollaborator{
				ID:   ctx.Client.ID,
				Name: name,
				Role: role,
				Shot: shot,
			}
			ph.mu.Unlock()
		}
		ph.broadcast("presence", "", "")
	})
	h.On("leave", func(ctx *hub.Context) {
		if ctx != nil && ctx.Client != nil {
			ph.mu.Lock()
			delete(ph.clients, ctx.Client.ID)
			ph.mu.Unlock()
		}
		ph.broadcast("presence", "", "")
	})
	h.On("focus", func(ctx *hub.Context) {
		if ctx == nil || ctx.Client == nil {
			return
		}
		var payload struct {
			Shot string `json:"shot"`
		}
		if json.Unmarshal(ctx.Data, &payload) == nil {
			shot := strings.TrimSpace(payload.Shot)
			name, _ := ctx.Client.Metadata("name")
			role, _ := ctx.Client.Metadata("role")
			ph.mu.Lock()
			entry := ph.clients[ctx.Client.ID]
			entry.ID = ctx.Client.ID
			if entry.Name == "" {
				entry.Name = name
			}
			if entry.Role == "" {
				entry.Role = role
			}
			entry.Shot = shot
			ph.clients[ctx.Client.ID] = entry
			ph.mu.Unlock()
			ph.broadcast("presence", entry.Name, shot)
		}
	})
	hh.hubs[projectID] = ph
	return ph
}

func (ph *hostedProjectHub) snapshot(actor, shot string) map[string]any {
	clients := ph.hub.Presence().List()
	ph.mu.Lock()
	rev := ph.revision
	collaborators := make([]hostedCollaborator, 0, len(clients))
	for _, info := range clients {
		if known, ok := ph.clients[info.ID]; ok {
			collaborators = append(collaborators, known)
			continue
		}
		// Skip peers whose concurrent join handler has not yet populated
		// identity metadata; their own join callback broadcasts immediately after.
		if name := info.Meta["name"]; name != "" {
			collaborators = append(collaborators, hostedCollaborator{
				ID:   info.ID,
				Name: name,
				Role: info.Meta["role"],
				Shot: info.Meta["shot"],
			})
		}
	}
	ph.mu.Unlock()

	payload := map[string]any{
		"project_id":    ph.projectID,
		"revision":      rev,
		"connected":     len(collaborators),
		"collaborators": collaborators,
	}
	if actor != "" {
		payload["actor"] = actor
	}
	if shot != "" {
		payload["shot"] = shot
	}
	return payload
}

func (ph *hostedProjectHub) broadcast(event, actor, shot string) {
	ph.hub.Broadcast(event, ph.snapshot(actor, shot))
}

func (hh *hostedHubs) publish(projectID string, revision int, actor, shot string) {
	hh.mu.Lock()
	ph := hh.hubs[projectID]
	hh.mu.Unlock()
	if ph == nil {
		return
	}
	ph.mu.Lock()
	ph.revision = max(ph.revision, revision)
	ph.mu.Unlock()
	ph.broadcast("board", actor, shot)
}

func (hh *hostedHubs) activeCollaborators(projectID string) []hostedCollaborator {
	hh.mu.Lock()
	ph := hh.hubs[projectID]
	hh.mu.Unlock()
	if ph == nil {
		return nil
	}
	snap := ph.snapshot("", "")
	list, _ := snap["collaborators"].([]hostedCollaborator)
	return list
}

func (hh *hostedHubs) Close(ctx context.Context) error {
	hh.mu.Lock()
	list := make([]*hostedProjectHub, 0, len(hh.hubs))
	for _, ph := range hh.hubs {
		list = append(list, ph)
	}
	hh.mu.Unlock()
	var firstErr error
	for _, ph := range list {
		if err := ph.hub.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type hostedSite struct {
	store           *ProjectStore
	origin          *url.URL
	socketOrigin    string
	sessions        *session.Manager
	auth            *auth.Manager
	oauth           *auth.OAuth
	googleRedirect  string
	limiter         *ratelimit.Keyed
	hubs            *hostedHubs
	webmcp          *webmcpServer
	hostToken       string
	editorInvite    string
	viewerInvite    string
	mcpToken        string
	mcpTokenRole    string
	allowedProjects []string

	joinRateLimit  int
	writeRateLimit int
	rateWindow     time.Duration

	handler http.Handler
}

func randomSecretHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func isLoopbackHost(hostname string) bool {
	h := strings.ToLower(strings.TrimSpace(hostname))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func parseHostedOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !shareHost.MatchString(u.Host) || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("-public-origin must be an HTTPS origin (or loopback HTTP origin for local dev)")
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "http" && !isLoopbackHost(host) {
		return nil, fmt.Errorf("plain HTTP hosted origin is only permitted on loopback (127.0.0.1 or localhost)")
	}
	normalizedHost := host
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("-public-origin has an invalid port")
		}
		if (u.Scheme == "https" && n != 443) || (u.Scheme == "http" && n != 80) {
			normalizedHost += ":" + strconv.Itoa(n)
		}
	}
	return &url.URL{Scheme: u.Scheme, Host: normalizedHost}, nil
}

func newHostedSite(opts hostedSiteOptions) (*hostedSite, error) {
	if opts.Store == nil {
		return nil, fmt.Errorf("project store is required")
	}
	if opts.Origin == nil {
		return nil, fmt.Errorf("hosted origin is required")
	}
	isHTTPS := opts.Origin.Scheme == "https"
	if !isHTTPS && !isLoopbackHost(opts.Origin.Hostname()) {
		return nil, fmt.Errorf("insecure cookies are only allowed on loopback HTTP origins")
	}
	secret := strings.TrimSpace(opts.SessionSecret)
	if secret == "" {
		var err error
		secret, err = randomSecretHex(32)
		if err != nil {
			return nil, err
		}
	}
	if len(secret) < 16 {
		return nil, fmt.Errorf("session secret must be at least 16 bytes")
	}
	ensureToken := func(v string) (string, error) {
		if t := strings.TrimSpace(v); t != "" {
			return t, nil
		}
		return randomSecretHex(18)
	}
	var err error
	hostToken, err := ensureToken(opts.HostToken)
	if err != nil {
		return nil, err
	}
	editorInvite, err := ensureToken(opts.EditorInvite)
	if err != nil {
		return nil, err
	}
	viewerInvite, err := ensureToken(opts.ViewerInvite)
	if err != nil {
		return nil, err
	}
	mcpToken, err := ensureToken(opts.MCPToken)
	if err != nil {
		return nil, err
	}
	mcpRole := normalizeRole(opts.MCPTokenRole)
	if mcpRole == "" {
		mcpRole = roleOwner
	}

	cookieName := "storyboard_hosted"
	if isHTTPS {
		cookieName = "__Host-storyboard_hosted"
	} else if port := opts.Origin.Port(); port != "" {
		cookieName = "storyboard_hosted_" + port
	}
	sessions, err := session.New(secret, session.Options{
		CookieName:       cookieName,
		Path:             "/",
		Secure:           isHTTPS,
		AllowInsecure:    !isHTTPS,
		HTTPOnly:         true,
		SameSite:         http.SameSiteLaxMode,
		Encrypt:          true,
		TrustedOrigins:   []string{opts.Origin.String()},
		AllowedHosts:     []string{opts.Origin.Host},
		MaxCSRFBodyBytes: 8 << 20,
	})
	if err != nil {
		return nil, err
	}
	authMgr := auth.New(sessions, auth.Options{
		SessionKey: "storyboard_collaborator",
		LoginPath:  "/join",
	})
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	limiter := ratelimit.NewKeyed(4096, nowFn)
	joinLimit := opts.JoinRateLimit
	if joinLimit <= 0 {
		joinLimit = 10
	}
	mcpLimit := opts.MCPRateLimit
	if mcpLimit <= 0 {
		mcpLimit = 60
	}
	writeLimit := opts.WriteRateLimit
	if writeLimit <= 0 {
		writeLimit = 120
	}
	rateWindow := opts.RateWindow
	if rateWindow <= 0 {
		rateWindow = time.Minute
	}

	wsScheme := "ws"
	if isHTTPS {
		wsScheme = "wss"
	}
	allowed := opts.AllowedProjects
	if len(allowed) == 0 {
		allowed = []string{"*"}
	}

	oauthMgr, googleRedirect, err := newHostedGoogleOAuth(authMgr, opts.Origin.String(), opts.GoogleOAuth, allowed)
	if err != nil {
		return nil, err
	}

	site := &hostedSite{
		store:           opts.Store,
		origin:          opts.Origin,
		socketOrigin:    wsScheme + "://" + opts.Origin.Host,
		sessions:        sessions,
		auth:            authMgr,
		oauth:           oauthMgr,
		googleRedirect:  googleRedirect,
		limiter:         limiter,
		hubs:            newHostedHubs(opts.Origin),
		hostToken:       hostToken,
		editorInvite:    editorInvite,
		viewerInvite:    viewerInvite,
		mcpToken:        mcpToken,
		mcpTokenRole:    mcpRole,
		allowedProjects: allowed,
		joinRateLimit:   joinLimit,
		writeRateLimit:  writeLimit,
		rateWindow:      rateWindow,
	}
	site.webmcp = newWebMCPServer(opts.Store, limiter, func(projectID string, revision int, caller webmcpCaller, shotID string) {
		site.hubs.publish(projectID, revision, caller.Name, shotID)
	})
	site.webmcp.rateLimit = mcpLimit
	site.webmcp.rateWindow = rateWindow

	protected := site.csrfBridge(sessions.Protect(http.HandlerFunc(site.serveProtected)))
	core := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Remote MCP clients authenticate with Authorization: Bearer <token>
		// rather than browser session cookies + CSRF.
		if (r.URL.Path == "/mcp" || r.URL.Path == "/api/webmcp/tools") && strings.TrimSpace(r.Header.Get("Authorization")) != "" {
			site.serveBearerMCP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})
	site.handler = sessions.Middleware(authMgr.Middleware(core))
	return site, nil
}

func (s *hostedSite) Close(ctx context.Context) error {
	return s.hubs.Close(ctx)
}

func (s *hostedSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.Host, s.origin.Host) {
		http.Error(w, "Use the configured hosted site address", http.StatusForbidden)
		return
	}
	workspaceHeaders(w, "'self' "+s.socketOrigin)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(r.URL.Path, "/client/assets/") {
		(&workspaceHandler{store: s.store}).clientAsset(w, r)
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/workspace.css" || r.URL.Path == "/blocking.css") {
		data, err := workspaceAssets.ReadFile(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(data)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/health" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"app":     "Storyboard Desk",
			"backend": "go",
			"mode":    "hosted",
			"version": "0.12.0",
		})
		return
	}
	s.handler.ServeHTTP(w, r)
}

// csrfBridge lets GoSX session.Manager.Protect validate existing Storyboard Desk
// forms (hidden field "csrf") and WebMCP browser calls (X-Storyboard-CSRF)
// without duplicating origin/token cryptography or modifying workspace forms.
func (s *hostedSite) csrfBridge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete) &&
			r.Header.Get("X-CSRF-Token") == "" {
			if token := strings.TrimSpace(r.Header.Get("X-Storyboard-CSRF")); token != "" {
				r.Header.Set("X-CSRF-Token", token)
			} else if r.Body != nil {
				contentType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if contentType == "application/x-www-form-urlencoded" || contentType == "multipart/form-data" {
					body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
					if err != nil {
						http.Error(w, "request body too large or unreadable", http.StatusRequestEntityTooLarge)
						return
					}
					r.Body = io.NopCloser(bytes.NewReader(body))
					token := ""
					if contentType == "multipart/form-data" {
						token = readMultipartField(body, params["boundary"], "csrf")
					} else if form, err := url.ParseQuery(string(body)); err == nil {
						if form.Get("csrf_token") == "" {
							token = form.Get("csrf")
						}
					}
					if token != "" {
						r.Header.Set("X-CSRF-Token", token)
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func readMultipartField(body []byte, boundary, fieldName string) string {
	if boundary == "" {
		return ""
	}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := reader.NextPart()
		if err != nil {
			return ""
		}
		if part.FormName() == fieldName && part.FileName() == "" {
			data, err := io.ReadAll(io.LimitReader(part, 256))
			_ = part.Close()
			if err == nil {
				return string(data)
			}
			return ""
		}
		_ = part.Close()
	}
}

func (s *hostedSite) serveBearerMCP(w http.ResponseWriter, r *http.Request) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		token, ok = strings.CutPrefix(header, "bearer ")
	}
	token = strings.TrimSpace(token)
	if !ok || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.mcpToken)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="storyboard-desk"`)
		http.Error(w, "Invalid bearer token", http.StatusUnauthorized)
		return
	}
	caller := webmcpCaller{
		ID:              "mcp-bearer",
		Name:            "MCP Client",
		Role:            s.mcpTokenRole,
		AllowedProjects: s.allowedProjects,
		RateKey:         "bearer:" + remoteIPKey(r.RemoteAddr),
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/webmcp/tools" {
		s.webmcp.serveManifest(w, r, caller, "hosted")
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/mcp" {
		s.webmcp.serveMCP(w, r, caller)
		return
	}
	http.NotFound(w, r)
}

func (s *hostedSite) serveProtected(w http.ResponseWriter, r *http.Request) {
	if s.oauth != nil && (r.URL.Path == hostedGoogleBeginPath || r.URL.Path == hostedGoogleCallbackPath) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if !s.limiter.Allow("oauth:"+remoteIPKey(r.RemoteAddr), s.joinRateLimit, s.rateWindow) {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Too many sign-in attempts; try again later", http.StatusTooManyRequests)
			return
		}
		if r.URL.Path == hostedGoogleBeginPath {
			s.oauth.BeginHandler("google").ServeHTTP(w, r)
			return
		}
		s.oauth.CallbackHandler("google").ServeHTTP(w, r)
		return
	}
	if r.URL.Path == "/join" {
		if r.Method == http.MethodGet {
			if _, ok := auth.Current(r); ok {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			s.renderJoinPage(w, http.StatusOK, oauthFlashMessage(r))
			return
		}
		if r.Method == http.MethodPost {
			s.handleJoin(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}

	user, ok := auth.Current(r)
	if !ok {
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			s.renderJoinPage(w, http.StatusOK, oauthFlashMessage(r))
			return
		}
		http.Error(w, "Sign in to Storyboard Desk first", http.StatusUnauthorized)
		return
	}
	caller := collaboratorCaller(user, remoteIPKey(r.RemoteAddr))
	if caller.Role == "" {
		s.auth.SignOut(r)
		http.Error(w, "Collaborator role invalid", http.StatusUnauthorized)
		return
	}

	if r.Method == http.MethodPost && r.URL.Path == "/signout" {
		s.auth.SignOut(r)
		session.Destroy(r)
		http.Redirect(w, r, "/join", http.StatusSeeOther)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/webmcp/tools" {
		s.webmcp.serveManifest(w, r, caller, "hosted")
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/mcp" {
		s.webmcp.serveMCP(w, r, caller)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == hostedEventsPath {
		s.serveProjectHub(w, r, caller)
		return
	}

	if r.Method == http.MethodGet {
		s.serveHostedGet(w, r, caller)
		return
	}
	if r.Method == http.MethodPost {
		s.serveHostedPost(w, r, caller)
		return
	}
	http.NotFound(w, r)
}

func (s *hostedSite) handleJoin(w http.ResponseWriter, r *http.Request) {
	key := "join:" + remoteIPKey(r.RemoteAddr)
	if !s.limiter.Allow(key, s.joinRateLimit, s.rateWindow) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many join attempts; try again later", http.StatusTooManyRequests)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		s.renderJoinPage(w, http.StatusBadRequest, "Invalid form submission.")
		return
	}
	code := strings.TrimSpace(r.PostForm.Get("invite"))
	role := s.roleForInvite(code)
	if role == "" {
		s.renderJoinPage(w, http.StatusForbidden, "That invite code is invalid.")
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	if name == "" {
		switch role {
		case roleOwner:
			name = "Host"
		case roleEditor:
			name = "Editor"
		default:
			name = "Viewer"
		}
	}
	userID, err := randomSecretHex(8)
	if err != nil {
		http.Error(w, "Could not start session", http.StatusInternalServerError)
		return
	}
	allowed := append([]string(nil), s.allowedProjects...)
	user := auth.User{
		ID:    userID,
		Name:  name,
		Roles: []string{role},
		Meta: map[string]any{
			"allowed_projects": allowed,
		},
	}
	if !s.auth.SignIn(r, user) {
		http.Error(w, "Could not create collaborator session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *hostedSite) roleForInvite(code string) string {
	if code == "" {
		return ""
	}
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.hostToken)) == 1 {
		return roleOwner
	}
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.editorInvite)) == 1 {
		return roleEditor
	}
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.viewerInvite)) == 1 {
		return roleViewer
	}
	return ""
}

func collaboratorCaller(user auth.User, ip string) webmcpCaller {
	role := ""
	if len(user.Roles) > 0 {
		role = normalizeRole(user.Roles[0])
	}
	allowed := extractAllowedProjects(user.Meta)
	rateKey := user.ID
	if rateKey == "" {
		rateKey = ip
	}
	return webmcpCaller{
		ID:              user.ID,
		Name:            user.Name,
		Role:            role,
		AllowedProjects: allowed,
		RateKey:         rateKey,
	}
}

func extractAllowedProjects(meta map[string]any) []string {
	if meta == nil {
		return []string{"*"}
	}
	raw, ok := meta["allowed_projects"]
	if !ok || raw == nil {
		return []string{"*"}
	}
	switch v := raw.(type) {
	case []string:
		if len(v) == 0 {
			return []string{"*"}
		}
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return []string{"*"}
		}
		return out
	case string:
		if v != "" {
			return []string{v}
		}
	}
	return []string{"*"}
}

func (s *hostedSite) serveProjectHub(w http.ResponseWriter, r *http.Request, caller webmcpCaller) {
	projectID := strings.TrimSpace(r.URL.Query().Get("project"))
	if !projectIDPattern.MatchString(projectID) {
		http.Error(w, "Choose a valid project ID", http.StatusBadRequest)
		return
	}
	if !caller.canAccessProject(projectID) {
		http.Error(w, "Project access denied", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != s.origin.String() {
		http.Error(w, "Invalid hosted site origin", http.StatusForbidden)
		return
	}
	p, err := s.store.Load(projectID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ph := s.hubs.getOrCreate(projectID, documentRevision(p))
	meta := hub.ConnectionMetadata{
		"user_id": caller.ID,
		"name":    caller.Name,
		"role":    caller.Role,
		"shot":    strings.TrimSpace(r.URL.Query().Get("shot")),
	}
	ph.hub.ServeHTTPWithMetadata(w, r, meta)
}

func (s *hostedSite) serveHostedGet(w http.ResponseWriter, r *http.Request, caller webmcpCaller) {
	if r.URL.Path == "/" {
		s.renderWorkspace(w, r, http.StatusOK, action.View{}, caller)
		return
	}
	if r.URL.Path == "/download/script" || r.URL.Path == "/download/plan" || r.URL.Path == "/music/waveform" || r.URL.Path == "/blocking/headless-preview" {
		projectID := strings.TrimSpace(r.URL.Query().Get("project"))
		if !caller.canAccessProject(projectID) {
			http.Error(w, "Project access denied", http.StatusForbidden)
			return
		}
		ws := &workspaceHandler{store: s.store, skipLoopbackCheck: true}
		ws.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/media/") {
		rest := strings.TrimPrefix(r.URL.Path, "/media/")
		projectID, _, _ := strings.Cut(rest, "/")
		if !projectIDPattern.MatchString(projectID) || !caller.canAccessProject(projectID) {
			http.Error(w, "Project access denied", http.StatusForbidden)
			return
		}
		ws := &workspaceHandler{store: s.store, skipLoopbackCheck: true}
		ws.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

func hostedRouteRequiredRole(path string) (string, bool) {
	switch path {
	case "/save", "/insert", "/move", "/sketch/save",
		"/blocking/save", "/blocking/sketch", "/blocking/end-sketch", "/blocking/preview", "/blocking/poster", "/blocking/end-poster", "/blocking/frame",
		"/upload", "/select", "/bin", "/clip-range", "/place", "/undo-placement", "/review-clip",
		"/music-cue", "/section-save", "/section-split", "/coverage-add", "/coverage-edit",
		"/section-edit", "/section-undo", "/section-reel", "/section-export",
		"/draw", "/draw-cancel", "/draw-recover",
		"/reference-note", "/references",
		"/export", "/claude", "/download":
		return roleEditor, true
	case "/create", "/project", "/plan",
		"/cloud-prepare", "/cloud-connect", "/cloud-allowance", "/cloud-brief",
		"/cloud-approve-brief", "/cloud-submit", "/cloud-resume", "/cloud-reconcile":
		return roleOwner, true
	default:
		return "", false
	}
}

func (s *hostedSite) serveHostedPost(w http.ResponseWriter, r *http.Request, caller webmcpCaller) {
	required, known := hostedRouteRequiredRole(r.URL.Path)
	if !known {
		http.NotFound(w, r)
		return
	}
	if !roleAllows(caller.Role, required) {
		http.Error(w, fmt.Sprintf("Role %q is not permitted to invoke %s", caller.Role, r.URL.Path), http.StatusForbidden)
		return
	}
	if !s.limiter.Allow("write:"+caller.RateKey, s.writeRateLimit, s.rateWindow) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many write requests; slow down and retry", http.StatusTooManyRequests)
		return
	}
	if r.URL.Path == "/create" && !caller.canCreateProject() {
		http.Error(w, "Owner role with site-wide project access is required to create projects", http.StatusForbidden)
		return
	}

	// Read body once so we can validate project scope and mirror session CSRF
	// cleanly into workspaceHandler without breaking multipart or URL-encoded forms.
	limit := int64(2 << 20)
	if r.URL.Path == "/blocking/poster" || r.URL.Path == "/blocking/end-poster" {
		limit = 4*blockingPosterLimit + 1<<20
	} else if r.URL.Path == "/upload" {
		limit = 32 << 20
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	projectID, shotID, verifiedToken := extractPostContext(r, body)
	if r.URL.Path != "/create" && projectID != "" && !caller.canAccessProject(projectID) {
		http.Error(w, "Project access denied", http.StatusForbidden)
		return
	}
	// If the caller supplied csrf_token (standard GoSX field) without csrf, mirror it
	// for workspaceHandler's form validator since session.Protect already verified it.
	if verifiedToken == "" {
		verifiedToken = r.Header.Get("X-CSRF-Token")
	}
	if contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); contentType == "application/x-www-form-urlencoded" {
		if values, err := url.ParseQuery(string(body)); err == nil && values.Get("csrf") == "" && verifiedToken != "" {
			values.Set("csrf", verifiedToken)
			body = []byte(values.Encode())
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
		}
	}

	published := false
	ws := &workspaceHandler{
		store:             s.store,
		csrf:              verifiedToken,
		skipLoopbackCheck: true,
		onSave: func(rev int) {
			if projectID != "" {
				published = true
				s.hubs.publish(projectID, rev, caller.Name, shotID)
			}
		},
	}
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	ws.ServeHTTP(rec, r)
	if !published && projectID != "" && rec.status >= 200 && rec.status < 400 {
		if updated, err := s.store.Load(projectID); err == nil {
			s.hubs.publish(projectID, documentRevision(updated), caller.Name, shotID)
		}
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func extractPostContext(r *http.Request, body []byte) (projectID, shotID, csrf string) {
	contentType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType == "application/x-www-form-urlencoded" {
		if values, err := url.ParseQuery(string(body)); err == nil {
			projectID = values.Get("project")
			shotID = values.Get("shot")
			csrf = values.Get("csrf")
			if csrf == "" {
				csrf = values.Get("csrf_token")
			}
		}
		return
	}
	if contentType == "multipart/form-data" {
		projectID = readMultipartField(body, params["boundary"], "project")
		shotID = readMultipartField(body, params["boundary"], "shot")
		csrf = readMultipartField(body, params["boundary"], "csrf")
		if csrf == "" {
			csrf = readMultipartField(body, params["boundary"], "csrf_token")
		}
	}
	return
}

func (s *hostedSite) renderJoinPage(w http.ResponseWriter, status int, message string) {
	subtitle := "Enter your display name and an owner, editor, or viewer invite code."
	if s.oauth != nil {
		subtitle = "Sign in with Google or enter a studio invite code."
	}
	children := []any{
		cls("p", "eyebrow", txt("HOSTED MULTI-COLLABORATOR STUDIO")),
		el("h1", txt("Join Storyboard Desk")),
		el("p", txt(subtitle)),
	}
	if message != "" {
		children = append(children, cls("p", "error", attrs("role", "alert"), txt(message)))
	}
	if s.oauth != nil {
		children = append(children, cls("div", "button-row",
			el("a", attrs("href", hostedGoogleBeginPath, "class", "button primary", "data-oauth-provider", "google"), txt("Sign in with Google")),
		))
	}
	children = append(children, el("form",
		attrs("method", "post", "action", "/join"),
		el("label", txt("Your name"), el("input", attrs("type", "text", "name", "name", "placeholder", "Alex", "maxlength", "60", "required", "required"))),
		el("label", txt("Invite code"), el("input", attrs("type", "password", "name", "invite", "required", "required", "maxlength", "128"))),
		button("Join studio"),
	))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprint(w, "<!doctype html>", gosx.RenderHTML(el("html", attrs("lang", "en"),
		el("head",
			el("meta", attrs("charset", "utf-8")),
			el("meta", attrs("name", "viewport", "content", "width=device-width, initial-scale=1")),
			el("title", txt("Join Storyboard Desk")),
			el("link", attrs("rel", "stylesheet", "href", "/workspace.css")),
		),
		el("body", cls("main", "workspace room-workspace", cls("section", "paper", children...))),
	)))
}

func (s *hostedSite) renderWorkspace(rw http.ResponseWriter, r *http.Request, status int, submission action.View, caller webmcpCaller) {
	runtime, err := editorRuntime()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query()
	id := query.Get("project")
	if id != "" && !caller.canAccessProject(id) {
		http.Error(rw, "Project access denied", http.StatusForbidden)
		return
	}
	ws := &workspaceHandler{store: s.store, skipLoopbackCheck: true}
	var scoutUsage map[string][]scoutUse
	if query.Get("view") == "scouting" {
		scoutUsage = map[string][]scoutUse{}
	}
	allProjects, _, err := ws.workspaceProjects(id, scoutUsage)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	var allowedProjects []ProjectDocument
	var selected projectSnapshot
	for _, p := range allProjects {
		pid := shotText(p, "id")
		if !caller.canAccessProject(pid) {
			continue
		}
		allowedProjects = append(allowedProjects, p)
		if id != "" {
			if pid == id {
				if snap, e := s.store.snapshot(pid); e == nil {
					selected = snap
				}
			}
		} else if selected.document == nil || projectBefore(p, selected.document) {
			if snap, e := s.store.snapshot(pid); e == nil {
				selected = snap
			}
		}
	}
	if selected.document == nil && id != "" && len(allowedProjects) > 0 {
		http.Error(rw, "Project not found", http.StatusNotFound)
		return
	}

	csrfToken := session.Token(r)
	page := workspacePage{
		store:      s.store,
		quoteID:    query.Get("quote"),
		projects:   allowedProjects,
		project:    selected.document,
		shots:      selected.shots,
		csrf:       csrfToken,
		view:       query.Get("view"),
		scene:      query.Get("scene"),
		message:    submission.Message(),
		submission: submission,
	}
	page.scoutSearch = query.Get("q")
	page.scoutUsage = scoutUsage
	page.backend, _ = choosePlanner(query.Get("planner"))
	if page.backend.Name == "" {
		page.backend = claudeSpec
	}
	page.promptProvider = query.Get("provider")
	if !containsField([]string{"grok", "flow", "gemini", "other"}, page.promptProvider) {
		page.promptProvider = "grok"
	}
	if page.view == "" {
		page.view = "board"
	}
	page.selectShot(query.Get("shot"))
	ws.loadPageFeatures(&page)

	projectID := shotText(page.project, "id")
	shotID := shotText(page.shot, "id")
	var body gosx.Node
	if page.view == "blocking" {
		body = cls("main", "workspace blocking-workspace",
			s.collaboratorBar(caller, csrfToken, projectID, shotID, documentRevision(page.project)),
			cls("header", "topbar", txt(shotText(page.project, "title")), cls("span", "status", attrs("id", "save-status"), txt("Hosted studio"))),
			page.blockingEditor(runtime),
		)
	} else {
		body = gosx.Fragment(
			s.collaboratorBar(caller, csrfToken, projectID, shotID, documentRevision(page.project)),
			page.render(),
		)
	}
	bodyAttrs := attrs(
		"data-native-save", "false",
		"data-hosted-mode", "true",
		"data-collaborator-role", caller.Role,
	)
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.WriteHeader(status)
	fmt.Fprint(rw, gosx.RenderHTML(workspaceDocument(runtime, r, status, body, bodyAttrs, page.view == "blocking")))
}

func (s *hostedSite) collaboratorBar(caller webmcpCaller, csrfToken, projectID, shotID string, revision int) gosx.Node {
	eventsURL := ""
	if projectID != "" {
		q := url.Values{"project": {projectID}}
		if shotID != "" {
			q.Set("shot", shotID)
		}
		eventsURL = hostedEventsPath + "?" + q.Encode()
	}
	peers := s.hubs.activeCollaborators(projectID)
	peerSummary := fmt.Sprintf("%d online", len(peers))
	if len(peers) > 0 {
		names := make([]string, 0, len(peers))
		for _, peer := range peers {
			label := peer.Name
			if peer.Shot != "" {
				label += " (" + peer.Shot + ")"
			}
			names = append(names, label)
		}
		peerSummary = fmt.Sprintf("%d online: %s", len(peers), strings.Join(names, ", "))
	}
	roleNote := strings.ToUpper(caller.Role)
	if caller.Role == roleViewer {
		roleNote = "VIEWER (READ-ONLY)"
	}
	signOutForm := el("form",
		attrs("method", "post", "action", "/signout"),
		hidden("csrf_token", csrfToken),
		el("button", attrs("type", "submit", "class", "button secondary"), txt("Sign out")),
	)
	barAttrs := attrs(
		"id", "collaborator-presence-bar",
		"data-hosted-events", eventsURL,
		"data-revision", strconv.Itoa(revision),
		"data-collaborator-name", caller.Name,
		"data-collaborator-role", caller.Role,
	)
	return cls("div", "room-status", barAttrs,
		el("meta", attrs("name", "csrf-token", "content", csrfToken)),
		el("span", attrs("id", "collaborator-identity"), txt(fmt.Sprintf("%s · %s", caller.Name, roleNote))),
		el("span", attrs("id", "hosted-presence", "role", "status"), txt(peerSummary)),
		signOutForm,
	)
}
