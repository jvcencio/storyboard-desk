package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newHostedTestStore(t *testing.T) (*ProjectStore, string) {
	t.Helper()
	store, err := OpenProjectStore(t.TempDir(), true)
	if err != nil {
		t.Fatalf("OpenProjectStore: %v", err)
	}
	project, err := store.CreateTemplate(ProjectDocument{
		"title":  rawValue("OAuth Studio Test"),
		"brief":  rawValue("Verify GoSX Google OAuth"),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("Opening"), "purpose": rawValue("Establish the studio."), "duration": rawValue(4)},
		}),
	})
	if err != nil {
		store.Close()
		t.Fatalf("CreateTemplate: %v", err)
	}
	return store, shotText(project, "id")
}

func TestHostedGoogleOAuthFullPKCEFlowAndRoles(t *testing.T) {
	store, pid := newHostedTestStore(t)
	defer store.Close()

	var currentUser map[string]any
	var lastCodeChallenge string
	mockGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if r.PostForm.Get("client_id") != "test-google-client-id" || r.PostForm.Get("client_secret") != "test-google-client-secret" {
				http.Error(w, "bad client credentials", http.StatusUnauthorized)
				return
			}
			verifier := r.PostForm.Get("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			if lastCodeChallenge != "" && gotChallenge != lastCodeChallenge {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "ya29.mock-access-token",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer ya29.mock-access-token" {
				http.Error(w, "missing token", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(currentUser)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGoogle.Close()

	origin, _ := parseHostedOrigin("https://desk.example.com")
	site, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		JoinRateLimit: 30,
		GoogleOAuth: hostedGoogleOAuthConfig{
			ClientID:       "test-google-client-id",
			ClientSecret:   "test-google-client-secret",
			OwnerEmails:    []string{"director@studio.com"},
			EditorEmails:   []string{"dp@freelance.org"},
			ViewerEmails:   []string{"client@agency.com"},
			AllowedDomains: []string{"studio.com"},
			DefaultRole:    roleEditor,
			AuthorizeURL:   mockGoogle.URL + "/authorize",
			TokenURL:       mockGoogle.URL + "/token",
			UserInfoURL:    mockGoogle.URL + "/userinfo",
			HTTPClient:     mockGoogle.Client(),
		},
	})
	if err != nil {
		t.Fatalf("newHostedSite with Google OAuth: %v", err)
	}
	if site.googleRedirect != "https://desk.example.com/auth/google/callback" {
		t.Fatalf("unexpected default redirect URL: %q", site.googleRedirect)
	}

	// Join page advertises GoSX Google OAuth sign-in button.
	joinRec := httptest.NewRecorder()
	joinReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/join", nil)
	site.ServeHTTP(joinRec, joinReq)
	if joinRec.Code != http.StatusOK || !strings.Contains(joinRec.Body.String(), `href="/auth/google"`) || !strings.Contains(joinRec.Body.String(), "Sign in with Google") {
		t.Fatalf("join page missing Google OAuth link: status=%d body=%s", joinRec.Code, joinRec.Body.String())
	}

	runOAuth := func(user map[string]any) ([]*http.Cookie, *httptest.ResponseRecorder) {
		t.Helper()
		currentUser = user
		beginRec := httptest.NewRecorder()
		beginReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/auth/google?next=/?project="+pid, nil)
		site.ServeHTTP(beginRec, beginReq)
		if beginRec.Code != http.StatusTemporaryRedirect {
			t.Fatalf("begin status=%d body=%s", beginRec.Code, beginRec.Body.String())
		}
		loc, err := url.Parse(beginRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse authorize redirect: %v", err)
		}
		q := loc.Query()
		if q.Get("client_id") != "test-google-client-id" || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "https://desk.example.com/auth/google/callback" {
			t.Fatalf("unexpected authorize params: %v", q)
		}
		lastCodeChallenge = q.Get("code_challenge")
		stateCookies := beginRec.Result().Cookies()

		cbRec := httptest.NewRecorder()
		cbReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/auth/google/callback?code=mock-auth-code&state="+url.QueryEscape(q.Get("state")), nil)
		for _, c := range stateCookies {
			cbReq.AddCookie(c)
		}
		site.ServeHTTP(cbRec, cbReq)
		return cbRec.Result().Cookies(), cbRec
	}

	// 1. Owner email -> owner role, 12 WebMCP tools, can access workspace + /music/waveform + /blocking/headless-preview.
	ownerCookies, ownerCB := runOAuth(map[string]any{
		"sub":            "1001",
		"email":          "Director@Studio.com",
		"email_verified": true,
		"name":           "Ada Director",
		"picture":        "https://example.com/ada.png",
	})
	if ownerCB.Code != http.StatusSeeOther || ownerCB.Header().Get("Location") != "/?project="+pid {
		t.Fatalf("owner callback: status=%d location=%q", ownerCB.Code, ownerCB.Header().Get("Location"))
	}
	toolsRec := httptest.NewRecorder()
	toolsReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/api/webmcp/tools", nil)
	for _, c := range ownerCookies {
		toolsReq.AddCookie(c)
	}
	site.ServeHTTP(toolsRec, toolsReq)
	if toolsRec.Code != http.StatusOK {
		t.Fatalf("owner webmcp tools: %d %s", toolsRec.Code, toolsRec.Body.String())
	}
	var manifest struct {
		Role  string `json:"role"`
		Tools []any  `json:"tools"`
	}
	if err := json.Unmarshal(toolsRec.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Role != roleOwner || len(manifest.Tools) != 12 {
		t.Fatalf("owner manifest: role=%q tools=%d", manifest.Role, len(manifest.Tools))
	}

	// 2. Domain-matched teammate -> default role (editor), 11 WebMCP tools.
	domainCookies, domainCB := runOAuth(map[string]any{
		"sub":            "1002",
		"email":          "artist@studio.com",
		"email_verified": true,
		"name":           "Sam Artist",
	})
	if domainCB.Code != http.StatusSeeOther {
		t.Fatalf("domain user callback: %d", domainCB.Code)
	}
	wsRec := httptest.NewRecorder()
	wsReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/?project="+pid, nil)
	for _, c := range domainCookies {
		wsReq.AddCookie(c)
	}
	site.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusOK || !strings.Contains(wsRec.Body.String(), "Sam Artist") || !strings.Contains(wsRec.Body.String(), `data-collaborator-role="editor"`) {
		t.Fatalf("domain editor workspace failed: status=%d", wsRec.Code)
	}

	// 3. Viewer email -> viewer role (6 read-only WebMCP tools).
	viewerCookies, _ := runOAuth(map[string]any{
		"sub":            "1003",
		"email":          "client@agency.com",
		"email_verified": true,
		"name":           "Client Reviewer",
	})
	vToolsRec := httptest.NewRecorder()
	vToolsReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/api/webmcp/tools", nil)
	for _, c := range viewerCookies {
		vToolsReq.AddCookie(c)
	}
	site.ServeHTTP(vToolsRec, vToolsReq)
	manifest = struct {
		Role  string `json:"role"`
		Tools []any  `json:"tools"`
	}{}
	_ = json.Unmarshal(vToolsRec.Body.Bytes(), &manifest)
	if manifest.Role != roleViewer || len(manifest.Tools) != 6 {
		t.Fatalf("viewer manifest: role=%q tools=%d", manifest.Role, len(manifest.Tools))
	}

	// 4. Unauthorized email fails closed and shows alert on /join via flash.
	unauthCookies, unauthCB := runOAuth(map[string]any{
		"sub":            "1004",
		"email":          "stranger@evil.example",
		"email_verified": true,
		"name":           "Stranger",
	})
	if unauthCB.Code != http.StatusSeeOther || unauthCB.Header().Get("Location") != "/join" {
		t.Fatalf("unauthorized email expected redirect to /join, got %d %q", unauthCB.Code, unauthCB.Header().Get("Location"))
	}
	errPageRec := httptest.NewRecorder()
	errPageReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/join", nil)
	for _, c := range unauthCookies {
		errPageReq.AddCookie(c)
	}
	site.ServeHTTP(errPageRec, errPageReq)
	if errPageRec.Code != http.StatusOK || !strings.Contains(errPageRec.Body.String(), "not authorized") {
		t.Fatalf("expected authorization flash alert on /join, got: %s", errPageRec.Body.String())
	}

	// 5. Unverified email fails closed.
	_, unverifiedCB := runOAuth(map[string]any{
		"sub":            "1005",
		"email":          "director@studio.com",
		"email_verified": false,
		"name":           "Unverified Director",
	})
	if unverifiedCB.Code != http.StatusSeeOther || unverifiedCB.Header().Get("Location") != "/join" {
		t.Fatalf("unverified email must be rejected, got %d %q", unverifiedCB.Code, unverifiedCB.Header().Get("Location"))
	}

	// 6. Tampered OAuth state fails closed.
	badStateRec := httptest.NewRecorder()
	badStateReq := httptest.NewRequest(http.MethodGet, "https://desk.example.com/auth/google/callback?code=abc&state=forged", nil)
	badStateReq.Header.Set("Accept", "application/json")
	site.ServeHTTP(badStateRec, badStateReq)
	if badStateRec.Code != http.StatusUnauthorized {
		body, _ := io.ReadAll(badStateRec.Body)
		t.Fatalf("forged state expected 401, got %d %s", badStateRec.Code, string(body))
	}
}

func TestHostedGoogleOAuthValidationAndRateLimit(t *testing.T) {
	store, _ := newHostedTestStore(t)
	defer store.Close()
	origin, _ := parseHostedOrigin("https://desk.example.com")

	// Missing secret fails closed.
	if _, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		GoogleOAuth:   hostedGoogleOAuthConfig{ClientID: "only-id"},
	}); err == nil {
		t.Fatal("expected error when Google client secret is missing")
	}

	// Invalid default role (e.g. owner cannot be blanket default) fails closed.
	if _, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		GoogleOAuth: hostedGoogleOAuthConfig{
			ClientID:     "id",
			ClientSecret: "secret",
			DefaultRole:  roleOwner,
		},
	}); err == nil {
		t.Fatal("expected error when DefaultRole is owner")
	}

	// Rate limit on /auth/google.
	now := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)
	site, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: "0123456789abcdef0123456789abcdef",
		JoinRateLimit: 1,
		RateWindow:    time.Minute,
		Now:           func() time.Time { return now },
		GoogleOAuth: hostedGoogleOAuthConfig{
			ClientID:     "id",
			ClientSecret: "secret",
			OwnerEmails:  []string{"owner@studio.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	req1 := httptest.NewRequest(http.MethodGet, "https://desk.example.com/auth/google", nil)
	req1.RemoteAddr = "198.51.100.10:1234"
	rec1 := httptest.NewRecorder()
	site.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusTemporaryRedirect {
		t.Fatalf("first oauth begin: %d", rec1.Code)
	}
	req2 := httptest.NewRequest(http.MethodGet, "https://desk.example.com/auth/google", nil)
	req2.RemoteAddr = "198.51.100.10:1235"
	rec2 := httptest.NewRecorder()
	site.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second oauth begin expected 429, got %d", rec2.Code)
	}
}
