package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/query"
	"m31labs.dev/gosx/ratelimit"
	gosxwebmcp "m31labs.dev/gosx/webmcp"
	"m31labs.dev/gosx/webmcp/wire"
)

const (
	roleOwner  = "owner"
	roleEditor = "editor"
	roleViewer = "viewer"

	mcpProtocolVersion = wire.ProtocolVersion

	jsonRPCParseError       = wire.CodeParseError
	jsonRPCInvalidRequest   = wire.CodeInvalidRequest
	jsonRPCMethodNotFound   = wire.CodeMethodNotFound
	jsonRPCInvalidParams    = wire.CodeInvalidParams
	jsonRPCInternalError    = wire.CodeInternalError
	jsonRPCForbidden        = wire.CodeForbidden
	jsonRPCNotFound         = wire.CodeNotFound
	jsonRPCRevisionConflict = wire.CodeRevisionConflict
	jsonRPCRateLimited      = wire.CodeRateLimited
)

type webmcpTool = wire.ManifestTool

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

// webmcpFormAttrs delegates declarative W3C WebMCP form attributes to GoSX.
func webmcpFormAttrs(toolName, description string) gosx.AttrList {
	return gosxwebmcp.FormAttrs(toolName, description)
}

type webmcpServer struct {
	store    *ProjectStore
	server   *gosxwebmcp.Server[webmcpCaller]
	onMutate func(projectID string, revision int, caller webmcpCaller, shotID string)
}

func newWebMCPServer(store *ProjectStore, limiter *ratelimit.Keyed, rateLimit int, rateWindow time.Duration, onMutate func(string, int, webmcpCaller, string)) *webmcpServer {
	if limiter == nil {
		limiter = ratelimit.NewKeyed(1024, time.Now)
	}
	if rateLimit <= 0 {
		rateLimit = 60
	}
	if rateWindow <= 0 {
		rateWindow = time.Minute
	}
	s := &webmcpServer{
		store:    store,
		onMutate: onMutate,
	}
	s.server = gosxwebmcp.NewServer(gosxwebmcp.Config[webmcpCaller]{
		ServerName:    "storyboard-desk",
		ServerVersion: "0.12.0",
		Instructions:  "Storyboard Desk MCP server exposes read-only inspection and revision-checked editorial/blocking tools. Paid cloud generation and billing endpoints are strictly disabled.",
		EndpointPath:  "/mcp",
		Limiter:       limiter,
		RateLimit:     rateLimit,
		RateWindow:    rateWindow,
		LimiterKey: func(_ *http.Request, caller webmcpCaller) string {
			if caller.RateKey != "" {
				return "mcp:" + caller.RateKey
			}
			return "mcp:" + caller.Role + ":" + caller.ID
		},
		Tools: s.tools(),
	})
	return s
}

type webmcpManifestQuery struct {
	Project string `query:"project"`
	Shot    string `query:"shot"`
}

func (s *webmcpServer) serveManifest(w http.ResponseWriter, r *http.Request, caller webmcpCaller, mode string) {
	var q webmcpManifestQuery
	_ = query.Decode(r.URL.Query(), &q)
	projectID := strings.TrimSpace(q.Project)
	shotID := strings.TrimSpace(q.Shot)
	if projectID != "" && !caller.canAccessProject(projectID) {
		projectID = ""
		shotID = ""
	}
	s.server.ServeManifest(w, r, caller, normalizeRole(caller.Role), map[string]any{
		"mode":    mode,
		"project": projectID,
		"shot":    shotID,
	})
}

func (s *webmcpServer) serveMCP(w http.ResponseWriter, r *http.Request, caller webmcpCaller) {
	s.server.ServeRPC(&unknownToolErrorWriter{ResponseWriter: w}, r, caller)
}

// unknownToolErrorWriter preserves JSON-RPC -32602 (InvalidParams) when tools/call
// names an unknown or disallowed tool, matching Storyboard Desk's fail-closed contract.
type unknownToolErrorWriter struct {
	http.ResponseWriter
}

func (u *unknownToolErrorWriter) Write(p []byte) (int, error) {
	const from = `"code":-32601,"message":"Unknown tool: `
	const to = `"code":-32602,"message":"Unknown tool: `
	if bytes.Contains(p, []byte(from)) {
		replaced := bytes.Replace(p, []byte(from), []byte(to), 1)
		if _, err := u.ResponseWriter.Write(replaced); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return u.ResponseWriter.Write(p)
}

func mapWebMCPError(err error) error {
	if err == nil {
		return nil
	}
	var rpcErr *wire.Error
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	switch {
	case errors.Is(err, ErrRevision):
		return wire.NewError(wire.CodeRevisionConflict, err.Error())
	case errors.Is(err, ErrNotFound):
		return wire.NewError(wire.CodeNotFound, err.Error())
	default:
		return wire.NewError(wire.CodeInvalidParams, err.Error())
	}
}

func checkWebMCPProjectAccess(caller webmcpCaller, projectID string) error {
	if !projectIDPattern.MatchString(projectID) {
		return wire.NewError(wire.CodeInvalidParams, "invalid project_id")
	}
	if !caller.canAccessProject(projectID) {
		return wire.NewError(wire.CodeForbidden, "project access denied")
	}
	return nil
}

func allowViewer(c webmcpCaller) bool { return roleAllows(c.Role, roleViewer) }
func allowEditor(c webmcpCaller) bool { return roleAllows(c.Role, roleEditor) }
func allowCreate(c webmcpCaller) bool { return c.canCreateProject() }

func (s *webmcpServer) notifyMutate(projectID string, revision int, caller webmcpCaller, shotID string) {
	if s.onMutate != nil && projectID != "" {
		s.onMutate(projectID, revision, caller, shotID)
	}
}

// tools returns the canonical Storyboard Desk WebMCP / MCP tool definitions.
// Paid cloud generation and billing endpoints are intentionally excluded.
func (s *webmcpServer) tools() []gosxwebmcp.Tool[webmcpCaller] {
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

	readOnlyAnn := wire.Annotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true}
	writeIdempotentAnn := wire.Annotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true}
	writeNonIdempotentAnn := wire.Annotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false}

	return []gosxwebmcp.Tool[webmcpCaller]{
		{
			Name:        "storyboard_list_projects",
			Description: "List accessible Storyboard Desk projects with titles, aspect ratios, shot counts, and revisions.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, _ json.RawMessage) (any, error) {
				projects, err := s.store.List()
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				rows := make([]map[string]any, 0, len(projects))
				for _, p := range projects {
					pid := shotText(p, "id")
					if !caller.canAccessProject(pid) {
						continue
					}
					rows = append(rows, projectSummaryMap(p))
				}
				return map[string]any{"projects": rows}, nil
			},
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
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				return projectDetailMap(p), nil
			},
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
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					Scene     string `json:"scene"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				snap, err := s.store.snapshot(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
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
				}, nil
			},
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
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					ShotID    string `json:"shot_id"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				shot, err := findShot(p, args.ShotID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				return shotDetailMap(p, shot), nil
			},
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
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					ShotID    string `json:"shot_id"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				shot, err := findShot(p, args.ShotID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				spec, err := readBlockingScene(shot)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				aspect := shotText(p, "aspect")
				return map[string]any{
					"project_id":    args.ProjectID,
					"shot_id":       args.ShotID,
					"revision":      documentRevision(p),
					"aspect":        aspect,
					"blocking_base": blockingVersion(shot, aspect),
					"scene":         spec,
				}, nil
			},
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
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					Scope     string `json:"scope"`
					Scene     string `json:"scene"`
					ShotID    string `json:"shot_id"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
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
						return nil, wire.NewError(wire.CodeInvalidParams, "scene is required when scope is scene")
					}
				case "shot":
					sid = strings.TrimSpace(args.ShotID)
					if sid == "" {
						return nil, wire.NewError(wire.CodeInvalidParams, "shot_id is required when scope is shot")
					}
				default:
					return nil, wire.NewError(wire.CodeInvalidParams, "scope must be episode, scene, or shot")
				}
				handoff, err := claudeHandoff(p, scene, sid)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				return map[string]any{
					"project_id":      args.ProjectID,
					"revision":        documentRevision(p),
					"scope":           scope,
					"claude_handoff":  handoff,
					"planning_intake": planningHandoff(p, scene, sid),
					"plan":            projectPlan(p),
				}, nil
			},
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
			Annotations: writeNonIdempotentAnn,
			Allow:       allowCreate,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					Title      string `json:"title"`
					Brief      string `json:"brief"`
					Aspect     string `json:"aspect"`
					MusicVideo bool   `json:"music_video"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if strings.TrimSpace(args.Title) == "" {
					return nil, wire.NewError(wire.CodeInvalidParams, "title is required")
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
					return nil, mapWebMCPError(err)
				}
				pid := shotText(created, "id")
				shots, _ := documentShots(created)
				firstShotID := ""
				if len(shots) > 0 {
					firstShotID = shotText(shots[0], "id")
				}
				rev := documentRevision(created)
				s.notifyMutate(pid, rev, caller, firstShotID)
				return map[string]any{
					"project":       projectDetailMap(created),
					"project_id":    pid,
					"first_shot_id": firstShotID,
					"revision":      rev,
				}, nil
			},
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
			Annotations: writeIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var rawMap map[string]json.RawMessage
				if err := json.Unmarshal(rawArgs, &rawMap); err != nil {
					return nil, mapWebMCPError(err)
				}
				var base struct {
					ProjectID string            `json:"project_id"`
					ShotID    string            `json:"shot_id"`
					Revision  *int              `json:"revision"`
					Duration  *float64          `json:"duration"`
					Fields    map[string]string `json:"fields"`
				}
				if err := json.Unmarshal(rawArgs, &base); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, base.ProjectID); err != nil {
					return nil, err
				}
				if base.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				patch := ProjectDocument{}
				for k, v := range base.Fields {
					if !containsField(shotFields, k) {
						return nil, wire.NewError(wire.CodeInvalidParams, fmt.Sprintf("unsupported shot field %q", k))
					}
					patch[k] = rawValue(v)
				}
				for _, k := range shotFields {
					if raw, ok := rawMap[k]; ok {
						var v string
						if err := json.Unmarshal(raw, &v); err != nil {
							return nil, wire.NewError(wire.CodeInvalidParams, fmt.Sprintf("field %q must be a string", k))
						}
						patch[k] = rawValue(v)
					}
				}
				if base.Duration != nil {
					patch["duration"] = rawValue(*base.Duration)
				}
				if len(patch) == 0 {
					return nil, wire.NewError(wire.CodeInvalidParams, "provide at least one shot field or duration to update")
				}
				updated, err := s.store.UpdateShot(base.ProjectID, base.ShotID, *base.Revision, patch)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				shot, _ := findShot(updated, base.ShotID)
				rev := documentRevision(updated)
				s.notifyMutate(base.ProjectID, rev, caller, base.ShotID)
				return map[string]any{
					"project_id": base.ProjectID,
					"shot_id":    base.ShotID,
					"revision":   rev,
					"shot":       shotDetailMap(updated, shot),
				}, nil
			},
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
			Annotations: writeNonIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					ShotID    string `json:"shot_id"`
					Position  string `json:"position"`
					Revision  *int   `json:"revision"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				if args.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				beforeDoc, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				beforeIDs := map[string]bool{}
				for _, sh := range list(beforeDoc, "shots") {
					beforeIDs[shotText(sh, "id")] = true
				}
				updated, err := s.store.Insert(args.ProjectID, args.ShotID, args.Position, *args.Revision)
				if err != nil {
					return nil, mapWebMCPError(err)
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
				rev := documentRevision(updated)
				s.notifyMutate(args.ProjectID, rev, caller, insertedID)
				return map[string]any{
					"project_id":       args.ProjectID,
					"inserted_shot_id": insertedID,
					"revision":         rev,
					"shot_count":       len(shots),
				}, nil
			},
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
			Annotations: writeNonIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
					ShotID    string `json:"shot_id"`
					Delta     int    `json:"delta"`
					Revision  *int   `json:"revision"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				if args.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				updated, err := (MoveShotCommand{
					ProjectID: args.ProjectID,
					ShotID:    args.ShotID,
					Revision:  *args.Revision,
					Delta:     args.Delta,
				}).apply(s.store)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				shots, _ := documentShots(updated)
				order := make([]string, 0, len(shots))
				for _, sh := range shots {
					order = append(order, shotText(sh, "id"))
				}
				rev := documentRevision(updated)
				s.notifyMutate(args.ProjectID, rev, caller, args.ShotID)
				return map[string]any{
					"project_id": args.ProjectID,
					"shot_id":    args.ShotID,
					"revision":   rev,
					"order":      order,
				}, nil
			},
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
					"props": map[string]any{
						"type":     "array",
						"maxItems": blockingMaxProps,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":     map[string]any{"type": "string"},
								"name":   map[string]any{"type": "string"},
								"kind":   map[string]any{"type": "string", "enum": []string{"table", "chair", "desk", "crate", "doorway", "car", "lamp", "pillar"}},
								"x":      map[string]any{"type": "number"},
								"z":      map[string]any{"type": "number"},
								"yaw":    map[string]any{"type": "number"},
								"scale":  map[string]any{"type": "number"},
								"colour": map[string]any{"type": "string"},
							},
						},
					},
				},
				"required":             []string{"project_id", "shot_id", "revision"},
				"additionalProperties": false,
			},
			Annotations: writeIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID    string          `json:"project_id"`
					ShotID       string          `json:"shot_id"`
					Revision     *int            `json:"revision"`
					BlockingBase string          `json:"blocking_base"`
					Light        *string         `json:"light"`
					Camera       *blockingCamera `json:"camera"`
					Actors       []blockingActor `json:"actors"`
					Props        []blockingProp  `json:"props"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				if args.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				if documentRevision(p) != *args.Revision {
					return nil, mapWebMCPError(ErrRevision)
				}
				shot, err := findShot(p, args.ShotID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				aspect := shotText(p, "aspect")
				currentBase := blockingVersion(shot, aspect)
				if args.BlockingBase != "" && args.BlockingBase != currentBase {
					return nil, mapWebMCPError(ErrRevision)
				}
				spec, err := readBlockingScene(shot)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				if args.Actors != nil {
					spec.Actors = args.Actors
				}
				if args.Props != nil {
					spec.Props = args.Props
				}
				if args.Camera != nil {
					spec.Camera = *args.Camera
				}
				if args.Light != nil {
					spec.Light = *args.Light
				}
				validated, fields := decodeBlockingFields(blockingFields(spec))
				if len(fields) > 0 {
					return nil, wire.NewError(wire.CodeInvalidParams, "invalid blocking scene fields")
				}
				updated, err := s.store.saveBlocking(args.ProjectID, args.ShotID, *args.Revision, currentBase, &validated, nil, 0)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				updatedShot, _ := findShot(updated, args.ShotID)
				rev := documentRevision(updated)
				s.notifyMutate(args.ProjectID, rev, caller, args.ShotID)
				return map[string]any{
					"project_id":    args.ProjectID,
					"shot_id":       args.ShotID,
					"revision":      rev,
					"blocking_base": blockingVersion(updatedShot, shotText(updated, "aspect")),
					"scene":         validated,
				}, nil
			},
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
			Annotations: writeIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID    string `json:"project_id"`
					ShotID       string `json:"shot_id"`
					Revision     *int   `json:"revision"`
					BlockingBase string `json:"blocking_base"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				if args.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				if documentRevision(p) != *args.Revision {
					return nil, mapWebMCPError(ErrRevision)
				}
				shot, err := findShot(p, args.ShotID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				aspect := shotText(p, "aspect")
				currentBase := blockingVersion(shot, aspect)
				if args.BlockingBase != "" && args.BlockingBase != currentBase {
					return nil, mapWebMCPError(ErrRevision)
				}
				spec, err := readBlockingScene(shot)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				camera, err := frameBlockingActors(spec, aspect)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				spec.Camera = camera
				updated, err := s.store.saveBlocking(args.ProjectID, args.ShotID, *args.Revision, currentBase, &spec, nil, 0)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				updatedShot, _ := findShot(updated, args.ShotID)
				rev := documentRevision(updated)
				s.notifyMutate(args.ProjectID, rev, caller, args.ShotID)
				return map[string]any{
					"project_id":    args.ProjectID,
					"shot_id":       args.ShotID,
					"revision":      rev,
					"blocking_base": blockingVersion(updatedShot, shotText(updated, "aspect")),
					"camera":        camera,
				}, nil
			},
		},
		{
			Name:        "storyboard_get_cicada_score",
			Description: "Read a storyboard project's Cicada score source, starter presets, parsed arrangement sections, bar cues, and line diagnostics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string", "description": "Storyboard project ID."},
				},
				"required":             []string{"project_id"},
				"additionalProperties": false,
			},
			Annotations: readOnlyAnn,
			Allow:       allowViewer,
			Execute: func(_ context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID string `json:"project_id"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				p, err := s.store.Load(args.ProjectID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				saved := shotText(p, "cicada_score")
				starterList := CicadaStarters()
				starters := make([]map[string]any, 0, len(starterList))
				for _, st := range starterList {
					starters = append(starters, map[string]any{
						"id":          st.ID,
						"name":        st.Name,
						"badge":       st.Badge,
						"description": st.Description,
					})
				}
				out := map[string]any{
					"project_id":   args.ProjectID,
					"revision":     documentRevision(p),
					"has_score":    strings.TrimSpace(saved) != "",
					"cicada_score": saved,
					"starters":     starters,
				}
				if strings.TrimSpace(saved) != "" {
					parsed, parseErr := ParseCicadaScore(saved)
					if parseErr != nil {
						var ce *CicadaParseError
						if errors.As(parseErr, &ce) {
							out["diagnostics"] = ce.Diagnostics
						} else {
							out["diagnostics"] = []CicadaDiagnostic{{Line: 1, Code: "CICADA-ERROR", Message: parseErr.Error()}}
						}
					} else if parsed != nil {
						out["parsed"] = parsed
					}
				}
				return out, nil
			},
		},
		{
			Name:        "storyboard_sync_cicada_score",
			Description: "Parse a Cicada score and sync exact bar-timed song sections and cues onto the storyboard, optionally synthesizing a stereo PCM16 WAV guide soundtrack.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id":     map[string]any{"type": "string", "description": "Storyboard project ID."},
					"revision":       map[string]any{"type": "integer", "minimum": 1, "description": "Expected current project revision."},
					"cicada_score":   map[string]any{"type": "string", "description": "Optional Cicada score source (.cicada Edition 1 or 2) to save before syncing."},
					"starter_id":     map[string]any{"type": "string", "description": "Optional built-in starter preset ID when cicada_score is omitted."},
					"synthesize_wav": map[string]any{"type": "boolean", "description": "When true, also render a beat-locked 44.1 kHz stereo PCM16 WAV soundtrack and bind section/cue SHA-256 hashes."},
				},
				"required":             []string{"project_id", "revision"},
				"additionalProperties": false,
			},
			Annotations: writeIdempotentAnn,
			Allow:       allowEditor,
			Execute: func(ctx context.Context, caller webmcpCaller, rawArgs json.RawMessage) (any, error) {
				var args struct {
					ProjectID     string `json:"project_id"`
					Revision      *int   `json:"revision"`
					CicadaScore   string `json:"cicada_score"`
					StarterID     string `json:"starter_id"`
					SynthesizeWAV bool   `json:"synthesize_wav"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, mapWebMCPError(err)
				}
				if err := checkWebMCPProjectAccess(caller, args.ProjectID); err != nil {
					return nil, err
				}
				if args.Revision == nil {
					return nil, wire.NewError(wire.CodeInvalidParams, "revision is required")
				}
				updated, err := s.store.SyncCicadaScore(args.ProjectID, *args.Revision, args.CicadaScore, args.StarterID)
				if err != nil {
					return nil, mapWebMCPError(err)
				}
				if args.SynthesizeWAV {
					updated, err = s.store.SynthesizeCicadaSoundtrack(ctx, args.ProjectID, documentRevision(updated), "", "")
					if err != nil {
						return nil, mapWebMCPError(err)
					}
				}
				rev := documentRevision(updated)
				s.notifyMutate(args.ProjectID, rev, caller, "")
				return map[string]any{
					"project_id":      args.ProjectID,
					"revision":        rev,
					"section_count":   len(list(updated, "music_sections")),
					"cue_count":       len(list(updated, "music_cues")),
					"synthesized_wav": args.SynthesizeWAV,
					"cicada_meta":     object(updated, "cicada_meta"),
				}, nil
			},
		},
	}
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
		h.mcp = newWebMCPServer(h.store, nil, 60, time.Minute, func(_ string, revision int, _ webmcpCaller, _ string) {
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
