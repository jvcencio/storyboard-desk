package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/ratelimit"
)

const (
	roleOwner  = "owner"
	roleEditor = "editor"
	roleViewer = "viewer"

	mcpProtocolVersion = "2025-03-26"
	mcpMaxBodyBytes    = 1 << 20

	jsonRPCParseError       = -32700
	jsonRPCInvalidRequest   = -32600
	jsonRPCMethodNotFound   = -32601
	jsonRPCInvalidParams    = -32602
	jsonRPCInternalError    = -32603
	jsonRPCForbidden        = -32003
	jsonRPCNotFound         = -32004
	jsonRPCRevisionConflict = -32009
	jsonRPCRateLimited      = -32029
)

type webmcpToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type webmcpTool struct {
	Name         string                `json:"name"`
	Description  string                `json:"description"`
	InputSchema  map[string]any        `json:"inputSchema"`
	Annotations  webmcpToolAnnotations `json:"annotations"`
	RequiredRole string                `json:"-"`
}

type webmcpCaller struct {
	ID              string
	Name            string
	Role            string
	AllowedProjects []string
	RateKey         string
}

func normalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case roleOwner:
		return roleOwner
	case roleEditor:
		return roleEditor
	case roleViewer:
		return roleViewer
	default:
		return ""
	}
}

func roleAllows(actual, required string) bool {
	rank := func(r string) int {
		switch normalizeRole(r) {
		case roleViewer:
			return 1
		case roleEditor:
			return 2
		case roleOwner:
			return 3
		default:
			return 0
		}
	}
	rActual := rank(actual)
	rRequired := rank(required)
	return rActual > 0 && rRequired > 0 && rActual >= rRequired
}

func (c webmcpCaller) canAccessProject(projectID string) bool {
	if len(c.AllowedProjects) == 0 {
		return true
	}
	for _, allowed := range c.AllowedProjects {
		if allowed == "*" || allowed == projectID {
			return true
		}
	}
	return false
}

func (c webmcpCaller) canCreateProject() bool {
	if !roleAllows(c.Role, roleOwner) {
		return false
	}
	return c.canAccessProject("*")
}

// webmcpFormAttrs emits declarative WebMCP HTML attributes so WebMCP-capable
// browsers can discover forms alongside the imperative navigator.modelContext API.
func webmcpFormAttrs(toolName, description string) gosx.AttrList {
	pairs := make([]string, 0, 4)
	if name := strings.TrimSpace(toolName); name != "" {
		pairs = append(pairs, "toolname", name)
	}
	if desc := strings.TrimSpace(description); desc != "" {
		pairs = append(pairs, "tooldescription", desc)
	}
	return attrs(pairs...)
}

// webmcpTools returns the canonical Storyboard Desk WebMCP / MCP tool registry.
// Paid cloud generation and billing endpoints are intentionally excluded.
func webmcpTools() []webmcpTool {
	shotFieldProps := map[string]any{}
	for _, name := range shotFields {
		shotFieldProps[name] = map[string]any{"type": "string"}
	}
	updateShotProps := map[string]any{
		"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
		"shot_id":    map[string]any{"type": "string", "description": "Shot ID to update."},
		"revision":   map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision for optimistic concurrency."},
		"duration":   map[string]any{"type": "number", "minimum": 1, "maximum": 60, "description": "Optional target shot duration in seconds (1-60)."},
		"fields":     map[string]any{"type": "object", "description": "Map of shot brief text fields to update.", "properties": shotFieldProps, "additionalProperties": false},
	}
	for _, name := range shotFields {
		updateShotProps[name] = map[string]any{"type": "string"}
	}

	return []webmcpTool{
		{
			Name:        "storyboard_list_projects",
			Description: "List accessible Storyboard Desk projects with titles, aspect ratios, shot counts, and revisions.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_get_project",
			Description: "Read a storyboard project's metadata, revision, brief, look, continuity, and shot summaries.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
				},
				"required":             []string{"project_id"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_list_shots",
			Description: "List all shots in a storyboard project, optionally filtered by scene.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"scene":      map[string]any{"type": "string", "description": "Optional exact scene name filter."},
				},
				"required":             []string{"project_id"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_get_shot",
			Description: "Read full directing brief fields, duration, revision, and blocking summary for one shot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":    map[string]any{"type": "string", "description": "Shot ID."},
				},
				"required":             []string{"project_id", "shot_id"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_get_blocking",
			Description: "Read a shot's 3D blocking scene (actors, camera, lighting, shader) and concurrency version.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":    map[string]any{"type": "string", "description": "Shot ID."},
				},
				"required":             []string{"project_id", "shot_id"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_get_handoff",
			Description: "Read the manual direction handoff, planning intake, and clean JSON plan for a project, scene, or shot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"scope":      map[string]any{"type": "string", "enum": []string{"episode", "scene", "shot"}, "description": "Review scope (default episode)."},
					"scene":      map[string]any{"type": "string", "description": "Scene name when scope is scene."},
					"shot_id":    map[string]any{"type": "string", "description": "Shot ID when scope is shot."},
				},
				"required":             []string{"project_id"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleViewer,
		},
		{
			Name:        "storyboard_create_project",
			Description: "Create a new storyboard project with a title, brief, aspect ratio, and initial opening shot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":       map[string]any{"type": "string", "description": "Project title."},
					"brief":       map[string]any{"type": "string", "description": "Story premise or brief."},
					"aspect":      map[string]any{"type": "string", "enum": []string{"9:16", "16:9", "1:1"}, "description": "Aspect ratio (default 9:16)."},
					"music_video": map[string]any{"type": "boolean", "description": "Whether this project is a music video."},
				},
				"required":             []string{"title"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false},
			RequiredRole: roleOwner,
		},
		{
			Name:        "storyboard_update_shot",
			Description: "Update one shot's brief fields or duration using optimistic revision checking.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           updateShotProps,
				"required":             []string{"project_id", "shot_id", "revision"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleEditor,
		},
		{
			Name:        "storyboard_insert_shot",
			Description: "Insert a new draft shot immediately before or after an anchor shot using optimistic revision checking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":    map[string]any{"type": "string", "description": "Anchor shot ID."},
					"position":   map[string]any{"type": "string", "enum": []string{"before", "after"}, "description": "Insert before or after the anchor shot."},
					"revision":   map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision."},
				},
				"required":             []string{"project_id", "shot_id", "position", "revision"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false},
			RequiredRole: roleEditor,
		},
		{
			Name:        "storyboard_move_shot",
			Description: "Move a shot one position earlier (-1) or later (+1) in the sequence using optimistic revision checking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":    map[string]any{"type": "string", "description": "Shot ID to move."},
					"delta":      map[string]any{"type": "integer", "enum": []int{-1, 1}, "description": "Direction: -1 (earlier) or 1 (later)."},
					"revision":   map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision."},
				},
				"required":             []string{"project_id", "shot_id", "delta", "revision"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false},
			RequiredRole: roleEditor,
		},
		{
			Name:        "storyboard_update_blocking",
			Description: "Update a shot's 3D blocking actors, camera, or lighting with validation and optimistic revision checking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id":    map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":       map[string]any{"type": "string", "description": "Shot ID."},
					"revision":      map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision."},
					"blocking_base": map[string]any{"type": "string", "description": "Optional expected blocking version hash."},
					"light":         map[string]any{"type": "string", "description": "Optional lighting preset key."},
					"camera": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"x":    map[string]any{"type": "number"},
							"y":    map[string]any{"type": "number"},
							"z":    map[string]any{"type": "number"},
							"pan":  map[string]any{"type": "number"},
							"tilt": map[string]any{"type": "number"},
							"lens": map[string]any{"type": "number"},
						},
					},
					"actors": map[string]any{
						"type":     "array",
						"minItems": 1,
						"maxItems": 8,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":      map[string]any{"type": "string"},
								"name":    map[string]any{"type": "string"},
								"x":       map[string]any{"type": "number"},
								"z":       map[string]any{"type": "number"},
								"heading": map[string]any{"type": "number"},
								"height":  map[string]any{"type": "number"},
								"colour":  map[string]any{"type": "string"},
								"pose":    map[string]any{"type": "string"},
								"arms":    map[string]any{"type": "string"},
								"look":    map[string]any{"type": "string"},
							},
						},
					},
				},
				"required":             []string{"project_id", "shot_id", "revision"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleEditor,
		},
		{
			Name:        "storyboard_frame_actors",
			Description: "Reframe the blocking camera to fit all posed actors within the shot's aspect ratio and save with optimistic revision checking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id":    map[string]any{"type": "string", "description": "Storyboard project ID."},
					"shot_id":       map[string]any{"type": "string", "description": "Shot ID."},
					"revision":      map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision."},
					"blocking_base": map[string]any{"type": "string", "description": "Optional expected blocking version hash."},
				},
				"required":             []string{"project_id", "shot_id", "revision"},
				"additionalProperties": false,
			},
			Annotations:  webmcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true},
			RequiredRole: roleEditor,
		},
	}
}

func webmcpToolsForCaller(caller webmcpCaller) []webmcpTool {
	all := webmcpTools()
	filtered := make([]webmcpTool, 0, len(all))
	for _, tool := range all {
		if !roleAllows(caller.Role, tool.RequiredRole) {
			continue
		}
		if tool.Name == "storyboard_create_project" && !caller.canCreateProject() {
			continue
		}
		filtered = append(filtered, tool)
	}
	return filtered
}

func findWebMCPTool(name string) (webmcpTool, bool) {
	for _, tool := range webmcpTools() {
		if tool.Name == name {
			return tool, true
		}
	}
	return webmcpTool{}, false
}

type webmcpServer struct {
	store      *ProjectStore
	limiter    *ratelimit.Keyed
	rateLimit  int
	rateWindow time.Duration
	onMutate   func(projectID string, revision int, caller webmcpCaller, shotID string)
}

func newWebMCPServer(store *ProjectStore, limiter *ratelimit.Keyed, onMutate func(string, int, webmcpCaller, string)) *webmcpServer {
	if limiter == nil {
		limiter = ratelimit.NewKeyed(1024, time.Now)
	}
	return &webmcpServer{
		store:      store,
		limiter:    limiter,
		rateLimit:  60,
		rateWindow: time.Minute,
		onMutate:   onMutate,
	}
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

func writeJSONRPC(w http.ResponseWriter, status int, id json.RawMessage, result any, rpcErr *jsonRPCError) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   rpcErr,
	})
}

func (s *webmcpServer) serveManifest(w http.ResponseWriter, r *http.Request, caller webmcpCaller, mode string) {
	q := r.URL.Query()
	projectID := strings.TrimSpace(q.Get("project"))
	shotID := strings.TrimSpace(q.Get("shot"))
	if projectID != "" && !caller.canAccessProject(projectID) {
		projectID = ""
		shotID = ""
	}
	manifest := map[string]any{
		"protocol":    "webmcp-v1",
		"mcpEndpoint": "/mcp",
		"role":        normalizeRole(caller.Role),
		"context": map[string]any{
			"mode":    mode,
			"project": projectID,
			"shot":    shotID,
		},
		"tools": webmcpToolsForCaller(caller),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(manifest)
}

func (s *webmcpServer) serveMCP(w http.ResponseWriter, r *http.Request, caller webmcpCaller) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMaxBodyBytes))
	if err != nil {
		writeJSONRPC(w, http.StatusRequestEntityTooLarge, nil, nil, &jsonRPCError{
			Code:    jsonRPCInvalidRequest,
			Message: "request body too large or unreadable",
		})
		return
	}
	var req jsonRPCRequest
	if err := json.Unmarshal(bytes.TrimSpace(body), &req); err != nil {
		writeJSONRPC(w, http.StatusBadRequest, nil, nil, &jsonRPCError{
			Code:    jsonRPCParseError,
			Message: "invalid JSON-RPC payload",
		})
		return
	}
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		writeJSONRPC(w, http.StatusBadRequest, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCInvalidRequest,
			Message: "invalid JSON-RPC 2.0 request",
		})
		return
	}

	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	if req.Method == "notifications/initialized" || strings.HasPrefix(req.Method, "notifications/") {
		if isNotification {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{}, nil)
		return
	}

	switch req.Method {
	case "initialize":
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "storyboard-desk",
				"version": "0.12.0",
			},
			"instructions": "Storyboard Desk MCP server exposes read-only inspection and revision-checked editorial/blocking tools. Paid cloud generation and billing endpoints are strictly disabled.",
		}, nil)
	case "ping":
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{}, nil)
	case "tools/list":
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{
			"tools": webmcpToolsForCaller(caller),
		}, nil)
	case "tools/call":
		s.handleToolsCall(w, req, caller)
	case "resources/list":
		s.handleResourcesList(w, req, caller)
	case "resources/read":
		s.handleResourcesRead(w, req, caller)
	default:
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCMethodNotFound,
			Message: fmt.Sprintf("method %q not found", req.Method),
		})
	}
}

func (s *webmcpServer) handleToolsCall(w http.ResponseWriter, req jsonRPCRequest, caller webmcpCaller) {
	rateKey := caller.RateKey
	if rateKey == "" {
		rateKey = "mcp:" + caller.Role + ":" + caller.ID
	}
	if !s.limiter.Allow("mcp:"+rateKey, s.rateLimit, s.rateWindow) {
		w.Header().Set("Retry-After", "60")
		writeJSONRPC(w, http.StatusTooManyRequests, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCRateLimited,
			Message: "rate limit exceeded",
			Data:    map[string]any{"code": "rate_limited"},
		})
		return
	}
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCInvalidParams,
			Message: "tools/call requires a tool name",
		})
		return
	}
	tool, ok := findWebMCPTool(params.Name)
	if !ok {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCInvalidParams,
			Message: fmt.Sprintf("unknown or disallowed tool %q", params.Name),
			Data:    map[string]any{"code": "unknown_tool", "tool": params.Name},
		})
		return
	}
	if !roleAllows(caller.Role, tool.RequiredRole) {
		msg := fmt.Sprintf("role %q cannot invoke %s", normalizeRole(caller.Role), tool.Name)
		if normalizeRole(caller.Role) == roleViewer {
			msg = "viewer role is read-only"
		}
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCForbidden,
			Message: msg,
			Data:    map[string]any{"code": "forbidden", "role": normalizeRole(caller.Role), "required_role": tool.RequiredRole},
		})
		return
	}
	if tool.Name == "storyboard_create_project" && !caller.canCreateProject() {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCForbidden,
			Message: "owner role with site-wide project access is required to create projects",
			Data:    map[string]any{"code": "forbidden", "role": normalizeRole(caller.Role)},
		})
		return
	}
	rawArgs := bytes.TrimSpace(params.Arguments)
	if len(rawArgs) == 0 || bytes.Equal(rawArgs, []byte("null")) {
		rawArgs = []byte("{}")
	}

	result, projectID, shotID, revision, rpcErr := s.executeTool(tool.Name, rawArgs, caller)
	if rpcErr != nil {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, rpcErr)
		return
	}
	if !tool.Annotations.ReadOnlyHint && s.onMutate != nil && projectID != "" {
		s.onMutate(projectID, revision, caller, shotID)
	}
	textBytes, _ := json.Marshal(result)
	writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": string(textBytes)},
		},
		"structuredContent": result,
		"isError":           false,
	}, nil)
}

func (s *webmcpServer) executeTool(name string, rawArgs []byte, caller webmcpCaller) (any, string, string, int, *jsonRPCError) {
	mapErr := func(err error) *jsonRPCError {
		if err == nil {
			return nil
		}
		switch {
		case errors.Is(err, ErrRevision):
			return &jsonRPCError{
				Code:    jsonRPCRevisionConflict,
				Message: err.Error(),
				Data:    map[string]any{"code": "revision_conflict"},
			}
		case errors.Is(err, ErrNotFound):
			return &jsonRPCError{
				Code:    jsonRPCNotFound,
				Message: err.Error(),
				Data:    map[string]any{"code": "not_found"},
			}
		default:
			return &jsonRPCError{
				Code:    jsonRPCInvalidParams,
				Message: err.Error(),
				Data:    map[string]any{"code": "invalid_params"},
			}
		}
	}

	checkProjectAccess := func(projectID string) *jsonRPCError {
		if !projectIDPattern.MatchString(projectID) {
			return &jsonRPCError{
				Code:    jsonRPCInvalidParams,
				Message: "invalid project_id",
				Data:    map[string]any{"code": "invalid_params"},
			}
		}
		if !caller.canAccessProject(projectID) {
			return &jsonRPCError{
				Code:    jsonRPCForbidden,
				Message: "project access denied",
				Data:    map[string]any{"code": "forbidden", "project_id": projectID},
			}
		}
		return nil
	}

	switch name {
	case "storyboard_list_projects":
		projects, err := s.store.List()
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		rows := make([]map[string]any, 0, len(projects))
		for _, p := range projects {
			pid := shotText(p, "id")
			if !caller.canAccessProject(pid) {
				continue
			}
			rows = append(rows, projectSummaryMap(p))
		}
		return map[string]any{"projects": rows}, "", "", 0, nil

	case "storyboard_get_project":
		var args struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		return projectDetailMap(p), args.ProjectID, "", documentRevision(p), nil

	case "storyboard_list_shots":
		var args struct {
			ProjectID string `json:"project_id"`
			Scene     string `json:"scene"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		snap, err := s.store.snapshot(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		rows := make([]map[string]any, 0, len(snap.shots))
		for i, shot := range snap.shots {
			if args.Scene != "" && shotText(shot, "scene") != args.Scene {
				continue
			}
			rows = append(rows, shotSummaryMap(i, shot))
		}
		return map[string]any{
			"project_id": args.ProjectID,
			"revision":   documentRevision(snap.document),
			"shots":      rows,
		}, args.ProjectID, "", documentRevision(snap.document), nil

	case "storyboard_get_shot":
		var args struct {
			ProjectID string `json:"project_id"`
			ShotID    string `json:"shot_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		shot, err := findShot(p, args.ShotID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		return shotDetailMap(p, shot), args.ProjectID, args.ShotID, documentRevision(p), nil

	case "storyboard_get_blocking":
		var args struct {
			ProjectID string `json:"project_id"`
			ShotID    string `json:"shot_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		shot, err := findShot(p, args.ShotID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		spec, err := readBlockingScene(shot)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		aspect := shotText(p, "aspect")
		return map[string]any{
			"project_id":    args.ProjectID,
			"shot_id":       args.ShotID,
			"revision":      documentRevision(p),
			"aspect":        aspect,
			"blocking_base": blockingVersion(shot, aspect),
			"scene":         spec,
		}, args.ProjectID, args.ShotID, documentRevision(p), nil

	case "storyboard_get_handoff":
		var args struct {
			ProjectID string `json:"project_id"`
			Scope     string `json:"scope"`
			Scene     string `json:"scene"`
			ShotID    string `json:"shot_id"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		scope := strings.TrimSpace(args.Scope)
		if scope == "" {
			scope = "episode"
		}
		scene, sid := "", ""
		switch scope {
		case "episode":
		case "scene":
			scene = strings.TrimSpace(args.Scene)
			if scene == "" {
				return nil, "", "", 0, mapErr(fmt.Errorf("scene is required when scope is scene"))
			}
		case "shot":
			sid = strings.TrimSpace(args.ShotID)
			if sid == "" {
				return nil, "", "", 0, mapErr(fmt.Errorf("shot_id is required when scope is shot"))
			}
		default:
			return nil, "", "", 0, mapErr(fmt.Errorf("scope must be episode, scene, or shot"))
		}
		handoff, err := claudeHandoff(p, scene, sid)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		return map[string]any{
			"project_id":      args.ProjectID,
			"revision":        documentRevision(p),
			"scope":           scope,
			"claude_handoff":  handoff,
			"planning_intake": planningHandoff(p, scene, sid),
			"plan":            projectPlan(p),
		}, args.ProjectID, sid, documentRevision(p), nil

	case "storyboard_create_project":
		var args struct {
			Title      string `json:"title"`
			Brief      string `json:"brief"`
			Aspect     string `json:"aspect"`
			MusicVideo bool   `json:"music_video"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if strings.TrimSpace(args.Title) == "" {
			return nil, "", "", 0, mapErr(fmt.Errorf("title is required"))
		}
		aspect := strings.TrimSpace(args.Aspect)
		if aspect == "" {
			aspect = "9:16"
		}
		raw := ProjectDocument{
			"title":       rawValue(args.Title),
			"brief":       rawValue(args.Brief),
			"aspect":      rawValue(aspect),
			"music_video": rawValue(args.MusicVideo),
			"shots": rawValue([]ProjectDocument{
				{"title": rawValue("The opening"), "purpose": rawValue("Establish the story.")},
			}),
		}
		created, err := s.store.CreateTemplate(raw)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		pid := shotText(created, "id")
		shots, _ := documentShots(created)
		firstShotID := ""
		if len(shots) > 0 {
			firstShotID = shotText(shots[0], "id")
		}
		return map[string]any{
			"project":       projectDetailMap(created),
			"project_id":    pid,
			"first_shot_id": firstShotID,
			"revision":      documentRevision(created),
		}, pid, firstShotID, documentRevision(created), nil

	case "storyboard_update_shot":
		var rawMap map[string]json.RawMessage
		if err := json.Unmarshal(rawArgs, &rawMap); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		var base struct {
			ProjectID string            `json:"project_id"`
			ShotID    string            `json:"shot_id"`
			Revision  *int              `json:"revision"`
			Duration  *float64          `json:"duration"`
			Fields    map[string]string `json:"fields"`
		}
		if err := json.Unmarshal(rawArgs, &base); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(base.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		if base.Revision == nil {
			return nil, "", "", 0, mapErr(fmt.Errorf("revision is required"))
		}
		patch := ProjectDocument{}
		for k, v := range base.Fields {
			if !containsField(shotFields, k) {
				return nil, "", "", 0, mapErr(fmt.Errorf("unsupported shot field %q", k))
			}
			patch[k] = rawValue(v)
		}
		for _, k := range shotFields {
			if raw, ok := rawMap[k]; ok {
				var v string
				if err := json.Unmarshal(raw, &v); err != nil {
					return nil, "", "", 0, mapErr(fmt.Errorf("field %q must be a string", k))
				}
				patch[k] = rawValue(v)
			}
		}
		if base.Duration != nil {
			patch["duration"] = rawValue(*base.Duration)
		}
		if len(patch) == 0 {
			return nil, "", "", 0, mapErr(fmt.Errorf("provide at least one shot field or duration to update"))
		}
		updated, err := s.store.UpdateShot(base.ProjectID, base.ShotID, *base.Revision, patch)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		shot, _ := findShot(updated, base.ShotID)
		return map[string]any{
			"project_id": base.ProjectID,
			"shot_id":    base.ShotID,
			"revision":   documentRevision(updated),
			"shot":       shotDetailMap(updated, shot),
		}, base.ProjectID, base.ShotID, documentRevision(updated), nil

	case "storyboard_insert_shot":
		var args struct {
			ProjectID string `json:"project_id"`
			ShotID    string `json:"shot_id"`
			Position  string `json:"position"`
			Revision  *int   `json:"revision"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		if args.Revision == nil {
			return nil, "", "", 0, mapErr(fmt.Errorf("revision is required"))
		}
		beforeDoc, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		beforeIDs := map[string]bool{}
		for _, sh := range list(beforeDoc, "shots") {
			beforeIDs[shotText(sh, "id")] = true
		}
		updated, err := s.store.Insert(args.ProjectID, args.ShotID, args.Position, *args.Revision)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		shots, _ := documentShots(updated)
		insertedID := ""
		for _, sh := range shots {
			sid := shotText(sh, "id")
			if !beforeIDs[sid] {
				insertedID = sid
				break
			}
		}
		return map[string]any{
			"project_id":       args.ProjectID,
			"inserted_shot_id": insertedID,
			"revision":         documentRevision(updated),
			"shot_count":       len(shots),
		}, args.ProjectID, insertedID, documentRevision(updated), nil

	case "storyboard_move_shot":
		var args struct {
			ProjectID string `json:"project_id"`
			ShotID    string `json:"shot_id"`
			Delta     int    `json:"delta"`
			Revision  *int   `json:"revision"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		if args.Revision == nil {
			return nil, "", "", 0, mapErr(fmt.Errorf("revision is required"))
		}
		updated, err := (MoveShotCommand{
			ProjectID: args.ProjectID,
			ShotID:    args.ShotID,
			Revision:  *args.Revision,
			Delta:     args.Delta,
		}).apply(s.store)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		shots, _ := documentShots(updated)
		order := make([]string, 0, len(shots))
		for _, sh := range shots {
			order = append(order, shotText(sh, "id"))
		}
		return map[string]any{
			"project_id": args.ProjectID,
			"shot_id":    args.ShotID,
			"revision":   documentRevision(updated),
			"order":      order,
		}, args.ProjectID, args.ShotID, documentRevision(updated), nil

	case "storyboard_update_blocking":
		var args struct {
			ProjectID    string          `json:"project_id"`
			ShotID       string          `json:"shot_id"`
			Revision     *int            `json:"revision"`
			BlockingBase string          `json:"blocking_base"`
			Light        *string         `json:"light"`
			Camera       *blockingCamera `json:"camera"`
			Actors       []blockingActor `json:"actors"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		if args.Revision == nil {
			return nil, "", "", 0, mapErr(fmt.Errorf("revision is required"))
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if documentRevision(p) != *args.Revision {
			return nil, "", "", 0, mapErr(ErrRevision)
		}
		shot, err := findShot(p, args.ShotID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		aspect := shotText(p, "aspect")
		currentBase := blockingVersion(shot, aspect)
		if args.BlockingBase != "" && args.BlockingBase != currentBase {
			return nil, "", "", 0, mapErr(ErrRevision)
		}
		spec, err := readBlockingScene(shot)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if args.Actors != nil {
			spec.Actors = args.Actors
		}
		if args.Camera != nil {
			spec.Camera = *args.Camera
		}
		if args.Light != nil {
			spec.Light = *args.Light
		}
		validated, fields := decodeBlockingFields(blockingFields(spec))
		if len(fields) > 0 {
			return nil, "", "", 0, &jsonRPCError{
				Code:    jsonRPCInvalidParams,
				Message: "invalid blocking scene fields",
				Data:    map[string]any{"code": "validation_error", "fields": fields},
			}
		}
		updated, err := s.store.saveBlocking(args.ProjectID, args.ShotID, *args.Revision, currentBase, &validated, nil, 0)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		updatedShot, _ := findShot(updated, args.ShotID)
		return map[string]any{
			"project_id":    args.ProjectID,
			"shot_id":       args.ShotID,
			"revision":      documentRevision(updated),
			"blocking_base": blockingVersion(updatedShot, shotText(updated, "aspect")),
			"scene":         validated,
		}, args.ProjectID, args.ShotID, documentRevision(updated), nil

	case "storyboard_frame_actors":
		var args struct {
			ProjectID    string `json:"project_id"`
			ShotID       string `json:"shot_id"`
			Revision     *int   `json:"revision"`
			BlockingBase string `json:"blocking_base"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if rpcErr := checkProjectAccess(args.ProjectID); rpcErr != nil {
			return nil, "", "", 0, rpcErr
		}
		if args.Revision == nil {
			return nil, "", "", 0, mapErr(fmt.Errorf("revision is required"))
		}
		p, err := s.store.Load(args.ProjectID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		if documentRevision(p) != *args.Revision {
			return nil, "", "", 0, mapErr(ErrRevision)
		}
		shot, err := findShot(p, args.ShotID)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		aspect := shotText(p, "aspect")
		currentBase := blockingVersion(shot, aspect)
		if args.BlockingBase != "" && args.BlockingBase != currentBase {
			return nil, "", "", 0, mapErr(ErrRevision)
		}
		spec, err := readBlockingScene(shot)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		camera, err := frameBlockingActors(spec, aspect)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		spec.Camera = camera
		updated, err := s.store.saveBlocking(args.ProjectID, args.ShotID, *args.Revision, currentBase, &spec, nil, 0)
		if err != nil {
			return nil, "", "", 0, mapErr(err)
		}
		updatedShot, _ := findShot(updated, args.ShotID)
		return map[string]any{
			"project_id":    args.ProjectID,
			"shot_id":       args.ShotID,
			"revision":      documentRevision(updated),
			"blocking_base": blockingVersion(updatedShot, shotText(updated, "aspect")),
			"camera":        camera,
		}, args.ProjectID, args.ShotID, documentRevision(updated), nil
	}

	return nil, "", "", 0, &jsonRPCError{
		Code:    jsonRPCInvalidParams,
		Message: fmt.Sprintf("unknown or disallowed tool %q", name),
	}
}

func (s *webmcpServer) handleResourcesList(w http.ResponseWriter, req jsonRPCRequest, caller webmcpCaller) {
	projects, err := s.store.List()
	if err != nil {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCInternalError,
			Message: err.Error(),
		})
		return
	}
	resources := []map[string]any{
		{
			"uri":         "storyboard://projects",
			"name":        "Storyboard Projects",
			"description": "List of accessible Storyboard Desk projects.",
			"mimeType":    "application/json",
		},
	}
	for _, p := range projects {
		pid := shotText(p, "id")
		if !caller.canAccessProject(pid) {
			continue
		}
		resources = append(resources, map[string]any{
			"uri":         "storyboard://projects/" + pid,
			"name":        shotText(p, "title"),
			"description": shotText(p, "brief"),
			"mimeType":    "application/json",
		})
	}
	writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{"resources": resources}, nil)
}

func (s *webmcpServer) handleResourcesRead(w http.ResponseWriter, req jsonRPCRequest, caller webmcpCaller) {
	var params struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
		writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
			Code:    jsonRPCInvalidParams,
			Message: "resources/read requires a uri",
		})
		return
	}
	uri := strings.TrimSpace(params.URI)
	if uri == "storyboard://projects" {
		projects, err := s.store.List()
		if err != nil {
			writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{Code: jsonRPCInternalError, Message: err.Error()})
			return
		}
		rows := make([]map[string]any, 0, len(projects))
		for _, p := range projects {
			pid := shotText(p, "id")
			if caller.canAccessProject(pid) {
				rows = append(rows, projectSummaryMap(p))
			}
		}
		data, _ := json.MarshalIndent(map[string]any{"projects": rows}, "", "  ")
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{
			"contents": []map[string]any{
				{"uri": uri, "mimeType": "application/json", "text": string(data)},
			},
		}, nil)
		return
	}
	if pid, ok := strings.CutPrefix(uri, "storyboard://projects/"); ok && projectIDPattern.MatchString(pid) {
		if !caller.canAccessProject(pid) {
			writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
				Code:    jsonRPCForbidden,
				Message: "project access denied",
				Data:    map[string]any{"code": "forbidden", "project_id": pid},
			})
			return
		}
		p, err := s.store.Load(pid)
		if err != nil {
			writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
				Code:    jsonRPCNotFound,
				Message: err.Error(),
				Data:    map[string]any{"code": "not_found"},
			})
			return
		}
		data, _ := json.MarshalIndent(projectDetailMap(p), "", "  ")
		writeJSONRPC(w, http.StatusOK, req.ID, map[string]any{
			"contents": []map[string]any{
				{"uri": uri, "mimeType": "application/json", "text": string(data)},
			},
		}, nil)
		return
	}
	writeJSONRPC(w, http.StatusOK, req.ID, nil, &jsonRPCError{
		Code:    jsonRPCNotFound,
		Message: fmt.Sprintf("unknown resource URI %q", uri),
		Data:    map[string]any{"code": "not_found"},
	})
}

func projectSummaryMap(p ProjectDocument) map[string]any {
	shots, _ := documentShots(p)
	totalDuration := 0.0
	for _, sh := range shots {
		totalDuration += number(sh, "duration")
	}
	return map[string]any{
		"id":             shotText(p, "id"),
		"title":          shotText(p, "title"),
		"brief":          shotText(p, "brief"),
		"aspect":         shotText(p, "aspect"),
		"revision":       documentRevision(p),
		"shot_count":     len(shots),
		"total_duration": totalDuration,
		"music_video":    boolean(p, "music_video"),
		"updated_at":     shotText(p, "updated_at"),
	}
}

func projectDetailMap(p ProjectDocument) map[string]any {
	shots, _ := documentShots(p)
	rows := make([]map[string]any, 0, len(shots))
	for i, sh := range shots {
		rows = append(rows, shotSummaryMap(i, sh))
	}
	out := projectSummaryMap(p)
	out["look"] = shotText(p, "look")
	out["continuity"] = shotText(p, "continuity")
	out["episode_notes"] = shotText(p, "episode_notes")
	out["runtime_limit_seconds"] = number(p, "runtime_limit_seconds")
	out["shots"] = rows
	return out
}

func shotSummaryMap(index int, shot ProjectDocument) map[string]any {
	preview, _ := boardPreview(shot)
	return map[string]any{
		"index":              index,
		"id":                 shotText(shot, "id"),
		"title":              shotText(shot, "title"),
		"scene":              shotText(shot, "scene"),
		"duration":           number(shot, "duration"),
		"purpose":            shotText(shot, "purpose"),
		"story_status":       shotText(shot, "story_status"),
		"blocking":           shotText(shot, "blocking"),
		"has_blocking_scene": len(shot["blocking_scene"]) > 0 && !nullJSON(shot["blocking_scene"]),
		"preview":            preview,
	}
}

func shotDetailMap(p ProjectDocument, shot ProjectDocument) map[string]any {
	out := map[string]any{
		"project_id":    shotText(p, "id"),
		"id":            shotText(shot, "id"),
		"revision":      documentRevision(p),
		"duration":      number(shot, "duration"),
		"shot_base":     shotBriefVersion(shot),
		"blocking_base": blockingVersion(shot, shotText(p, "aspect")),
	}
	for _, field := range shotFields {
		out[field] = shotText(shot, field)
	}
	return out
}

func (h *workspaceHandler) mcpServer() *webmcpServer {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	if h.mcp == nil {
		h.mcp = newWebMCPServer(h.store, nil, func(_ string, revision int, _ webmcpCaller, _ string) {
			if h.onSave != nil {
				h.onSave(revision)
			}
		})
	}
	return h.mcp
}

func (h *workspaceHandler) handleWebMCPTools(rw http.ResponseWriter, r *http.Request) {
	caller := webmcpCaller{
		ID:              "local",
		Name:            "Local Creator",
		Role:            roleOwner,
		AllowedProjects: []string{"*"},
		RateKey:         "local:" + remoteIPKey(r.RemoteAddr),
	}
	h.mcpServer().serveManifest(rw, r, caller, "local")
}

func (h *workspaceHandler) handleLocalMCP(rw http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Storyboard-CSRF")
	if token == "" {
		token = r.Header.Get("X-CSRF-Token")
	}
	if h.csrf == "" || subtle.ConstantTimeCompare([]byte(token), []byte(h.csrf)) != 1 {
		http.Error(rw, "Invalid token", http.StatusForbidden)
		return
	}
	caller := webmcpCaller{
		ID:              "local",
		Name:            "Local Creator",
		Role:            roleOwner,
		AllowedProjects: []string{"*"},
		RateKey:         "local:" + remoteIPKey(r.RemoteAddr),
	}
	h.mcpServer().serveMCP(rw, r, caller)
}

func remoteIPKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil || host == "" {
		return "unknown"
	}
	return host
}
