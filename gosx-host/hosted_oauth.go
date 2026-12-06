package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"m31labs.dev/gosx/auth"
	"m31labs.dev/gosx/session"
)

const (
	hostedGoogleBeginPath    = "/auth/google"
	hostedGoogleCallbackPath = "/auth/google/callback"
	hostedOAuthFlashKey      = "auth.oauth"
)

// hostedGoogleOAuthConfig configures GoSX's built-in Google OAuth provider
// (auth.GoogleProvider) for the hosted multi-collaborator site.
type hostedGoogleOAuthConfig struct {
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	OwnerEmails    []string
	EditorEmails   []string
	ViewerEmails   []string
	AllowedDomains []string
	DefaultRole    string

	// Optional overrides for deterministic offline tests; left blank in production
	// so auth.GoogleProvider's canonical Google OIDC endpoints are used.
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
	HTTPClient   *http.Client
	Now          func() time.Time
}

func (c hostedGoogleOAuthConfig) configured() bool {
	return strings.TrimSpace(c.ClientID) != "" || strings.TrimSpace(c.ClientSecret) != ""
}

func splitCSVList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		item := strings.ToLower(strings.TrimSpace(part))
		item = strings.TrimPrefix(item, "@")
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func firstNonEmptyEnv(getenv func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func hostedGoogleOAuthFromEnv(getenv func(string) string) hostedGoogleOAuthConfig {
	return hostedGoogleOAuthConfig{
		ClientID:       firstNonEmptyEnv(getenv, "STORYBOARD_GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_ID"),
		ClientSecret:   firstNonEmptyEnv(getenv, "STORYBOARD_GOOGLE_CLIENT_SECRET", "GOOGLE_CLIENT_SECRET"),
		RedirectURL:    strings.TrimSpace(getenv("STORYBOARD_GOOGLE_REDIRECT_URL")),
		OwnerEmails:    splitCSVList(getenv("STORYBOARD_GOOGLE_OWNERS")),
		EditorEmails:   splitCSVList(getenv("STORYBOARD_GOOGLE_EDITORS")),
		ViewerEmails:   splitCSVList(getenv("STORYBOARD_GOOGLE_VIEWERS")),
		AllowedDomains: splitCSVList(getenv("STORYBOARD_GOOGLE_DOMAINS")),
		DefaultRole:    strings.TrimSpace(getenv("STORYBOARD_GOOGLE_DEFAULT_ROLE")),
	}
}

type googleRolePolicy struct {
	owners         map[string]bool
	editors        map[string]bool
	viewers        map[string]bool
	domains        map[string]bool
	defaultRole    string
	hasAllowlist   bool
	allowedProject []string
}

func newGoogleRolePolicy(cfg hostedGoogleOAuthConfig, allowedProjects []string) (googleRolePolicy, error) {
	p := googleRolePolicy{
		owners:         map[string]bool{},
		editors:        map[string]bool{},
		viewers:        map[string]bool{},
		domains:        map[string]bool{},
		allowedProject: append([]string(nil), allowedProjects...),
	}
	for _, e := range cfg.OwnerEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			p.owners[e] = true
		}
	}
	for _, e := range cfg.EditorEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			p.editors[e] = true
		}
	}
	for _, e := range cfg.ViewerEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			p.viewers[e] = true
		}
	}
	for _, d := range cfg.AllowedDomains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if d != "" {
			p.domains[d] = true
		}
	}
	p.hasAllowlist = len(p.owners) > 0 || len(p.editors) > 0 || len(p.viewers) > 0 || len(p.domains) > 0
	if raw := strings.TrimSpace(cfg.DefaultRole); raw != "" {
		role := normalizeRole(raw)
		if role != roleEditor && role != roleViewer {
			return googleRolePolicy{}, fmt.Errorf("STORYBOARD_GOOGLE_DEFAULT_ROLE must be %q or %q", roleEditor, roleViewer)
		}
		p.defaultRole = role
	}
	return p, nil
}

func (p googleRolePolicy) roleForEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" {
		return "", fmt.Errorf("Google account did not provide a valid verified email")
	}
	if p.owners[email] {
		return roleOwner, nil
	}
	if p.editors[email] {
		return roleEditor, nil
	}
	if p.viewers[email] {
		return roleViewer, nil
	}
	if p.domains[domain] {
		if p.defaultRole != "" {
			return p.defaultRole, nil
		}
		return roleEditor, nil
	}
	if !p.hasAllowlist && p.defaultRole != "" {
		return p.defaultRole, nil
	}
	return "", fmt.Errorf("Google account %q is not authorized for this studio (configure STORYBOARD_GOOGLE_OWNERS, STORYBOARD_GOOGLE_EDITORS, STORYBOARD_GOOGLE_VIEWERS, STORYBOARD_GOOGLE_DOMAINS, or STORYBOARD_GOOGLE_DEFAULT_ROLE)", email)
}

func newHostedGoogleOAuth(authMgr *auth.Manager, origin string, cfg hostedGoogleOAuthConfig, allowedProjects []string) (*auth.OAuth, string, error) {
	if !cfg.configured() {
		return nil, "", nil
	}
	clientID := strings.TrimSpace(cfg.ClientID)
	clientSecret := strings.TrimSpace(cfg.ClientSecret)
	if clientID == "" || clientSecret == "" {
		return nil, "", fmt.Errorf("Google OAuth requires both client ID and client secret")
	}
	policy, err := newGoogleRolePolicy(cfg, allowedProjects)
	if err != nil {
		return nil, "", err
	}
	redirectURL := strings.TrimSpace(cfg.RedirectURL)
	if redirectURL == "" {
		redirectURL = strings.TrimRight(origin, "/") + hostedGoogleCallbackPath
	}

	provider := auth.GoogleProvider(clientID, clientSecret, redirectURL)
	if cfg.AuthorizeURL != "" {
		provider.AuthorizeURL = cfg.AuthorizeURL
	}
	if cfg.TokenURL != "" {
		provider.TokenURL = cfg.TokenURL
	}
	if cfg.UserInfoURL != "" {
		provider.UserInfoURL = cfg.UserInfoURL
	}
	provider.Resolver = auth.OAuthUserResolverFunc(func(ctx context.Context, p auth.OAuthProvider, client *http.Client, token auth.OAuthToken) (auth.User, error) {
		return resolveHostedGoogleUser(ctx, p, client, token, policy)
	})

	oauthMgr := authMgr.OAuth(auth.OAuthOptions{
		Providers:   []auth.OAuthProvider{provider},
		SuccessPath: "/",
		FailurePath: "/join",
		FlashKey:    hostedOAuthFlashKey,
		HTTPClient:  cfg.HTTPClient,
		Now:         cfg.Now,
	})
	return oauthMgr, redirectURL, nil
}

func resolveHostedGoogleUser(ctx context.Context, provider auth.OAuthProvider, client *http.Client, token auth.OAuthToken, policy googleRolePolicy) (auth.User, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.UserInfoURL, nil)
	if err != nil {
		return auth.User{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return auth.User{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return auth.User{}, fmt.Errorf("Google userinfo failed: %s", strings.TrimSpace(string(body)))
	}
	var payload struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&payload); err != nil {
		return auth.User{}, fmt.Errorf("invalid Google userinfo payload: %w", err)
	}
	if !payload.EmailVerified || strings.TrimSpace(payload.Email) == "" {
		return auth.User{}, fmt.Errorf("Google account must have a verified email address")
	}
	email := strings.ToLower(strings.TrimSpace(payload.Email))
	role, err := policy.roleForEmail(email)
	if err != nil {
		return auth.User{}, err
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		name = email
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	sub := strings.TrimSpace(payload.Sub)
	if sub == "" {
		sub = email
	}
	meta := map[string]any{
		"provider":         "google",
		"allowed_projects": append([]string(nil), policy.allowedProject...),
	}
	if pic := strings.TrimSpace(payload.Picture); pic != "" {
		meta["avatar"] = pic
	}
	return auth.User{
		ID:            "google:" + sub,
		Email:         email,
		EmailVerified: true,
		Name:          name,
		Roles:         []string{role},
		Meta:          meta,
	}, nil
}

func oauthFlashMessage(r *http.Request) string {
	flashes := session.FlashValues(r)
	if len(flashes) == 0 {
		return ""
	}
	entries := flashes[hostedOAuthFlashKey]
	for i := len(entries) - 1; i >= 0; i-- {
		m, ok := entries[i].(map[string]any)
		if !ok {
			continue
		}
		if status, _ := m["status"].(string); status == "error" {
			if msg, _ := m["error"].(string); strings.TrimSpace(msg) != "" {
				return strings.TrimSpace(msg)
			}
		}
	}
	return ""
}
