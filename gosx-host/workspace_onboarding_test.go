package main

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var onboardingFormRe = regexp.MustCompile(`(?s)<form[^>]*data-onboarding-starter="([^"]+)"[^>]*>(.*?)</form>`)
var templateInputRe = regexp.MustCompile(`<input[^>]*name="template"[^>]*value="([^"]*)"`)

func TestWelcomeOnboardingRendersStartersAndToastRegion(t *testing.T) {
	store := testStore(t)
	h := &workspaceHandler{store: store, csrf: "welcome-token"}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET empty workspace status = %d, body = %s", w.Code, w.Body.String())
	}
	body := w.Body.String()

	for _, want := range []string{
		`data-onboarding-welcome="true"`,
		`class="onboarding-grid"`,
		`data-starter-card="western-vignette"`,
		`data-starter-card="narrative-episode"`,
		`data-starter-card="music-video"`,
		`Western Vignette Demo`,
		`Narrative Episode Starter`,
		`Music Video Starter`,
		`3 shots · 16:9`,
		`3 shots · 9:16 · Music Video`,
		`id="studio-toast-region"`,
		`role="status"`,
		`aria-live="polite"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty workspace HTML missing %q", want)
		}
	}

	if strings.Contains(body, ` style="`) {
		t.Fatal("empty workspace HTML emitted an inline style attribute, violating style-src 'self' CSP")
	}

	forms := onboardingFormRe.FindAllStringSubmatch(body, -1)
	if len(forms) != 3 {
		t.Fatalf("expected 3 onboarding starter forms, found %d", len(forms))
	}
}

func TestOnboardingStartersCreateValidProjectsWithFreshShotIDs(t *testing.T) {
	store := testStore(t)
	h := &workspaceHandler{store: store, csrf: "starter-csrf"}

	// Fetch the actual rendered empty-workspace page and extract each starter's template JSON.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	forms := onboardingFormRe.FindAllStringSubmatch(rec.Body.String(), -1)
	if len(forms) != 3 {
		t.Fatalf("expected 3 starter forms, got %d", len(forms))
	}

	expectations := map[string]struct {
		aspect     string
		musicVideo bool
		shotCount  int
		titlePart  string
	}{
		"western-vignette":  {aspect: "16:9", musicVideo: false, shotCount: 3, titlePart: "A quiet break"},
		"narrative-episode": {aspect: "16:9", musicVideo: false, shotCount: 3, titlePart: "Narrative Episode Starter"},
		"music-video":       {aspect: "9:16", musicVideo: true, shotCount: 3, titlePart: "Music Video Starter"},
	}

	seenProjectIDs := map[string]bool{}
	seenShotIDs := map[string]bool{}

	for _, match := range forms {
		starterID := match[1]
		formHTML := match[2]
		exp, ok := expectations[starterID]
		if !ok {
			t.Fatalf("unexpected starter ID %q", starterID)
		}
		if !strings.Contains(formHTML, `name="csrf" value="starter-csrf"`) {
			t.Fatalf("starter %q form missing CSRF token", starterID)
		}
		tplMatch := templateInputRe.FindStringSubmatch(formHTML)
		if len(tplMatch) != 2 {
			t.Fatalf("starter %q form missing hidden template input", starterID)
		}
		templateJSON := html.UnescapeString(tplMatch[1])

		var parsed map[string]any
		if err := json.Unmarshal([]byte(templateJSON), &parsed); err != nil {
			t.Fatalf("starter %q template JSON invalid: %v", starterID, err)
		}
		if kind, _ := parsed["template_kind"].(string); kind != "storyboard-project-v1" {
			t.Fatalf("starter %q template_kind = %q, want storyboard-project-v1", starterID, kind)
		}

		// Create twice from the exact same starter template to verify fresh IDs every time.
		var createdID string
		for run := range 2 {
			beforeState, err := store.State()
			if err != nil {
				t.Fatalf("store.State before create: %v", err)
			}
			known := map[string]bool{}
			for _, p := range beforeState.Projects {
				known[p.ID] = true
			}

			post := workspacePost(h, "/create", url.Values{
				"csrf":     {"starter-csrf"},
				"view":     {"board"},
				"template": {templateJSON},
			})
			if post.Code != http.StatusSeeOther {
				t.Fatalf("starter %q run %d POST /create status = %d, body = %s", starterID, run, post.Code, post.Body.String())
			}

			afterState, err := store.State()
			if err != nil {
				t.Fatalf("store.State after create: %v", err)
			}
			newID := ""
			for _, p := range afterState.Projects {
				if !known[p.ID] {
					newID = p.ID
					break
				}
			}
			if newID == "" {
				t.Fatalf("starter %q run %d did not persist a new project", starterID, run)
			}
			if seenProjectIDs[newID] {
				t.Fatalf("starter %q run %d reused project ID %q", starterID, run, newID)
			}
			seenProjectIDs[newID] = true
			createdID = newID

			doc, err := store.Load(newID)
			if err != nil {
				t.Fatalf("load created project %q: %v", newID, err)
			}
			if got := shotText(doc, "aspect"); got != exp.aspect {
				t.Errorf("starter %q aspect = %q, want %q", starterID, got, exp.aspect)
			}
			if got := boolean(doc, "music_video"); got != exp.musicVideo {
				t.Errorf("starter %q music_video = %v, want %v", starterID, got, exp.musicVideo)
			}
			if got := shotText(doc, "title"); !strings.Contains(got, exp.titlePart) {
				t.Errorf("starter %q title = %q, want substring %q", starterID, got, exp.titlePart)
			}
			shots, err := documentShots(doc)
			if err != nil {
				t.Fatalf("documentShots(%q): %v", newID, err)
			}
			if len(shots) != exp.shotCount {
				t.Fatalf("starter %q shot count = %d, want %d", starterID, len(shots), exp.shotCount)
			}
			for _, s := range shots {
				sid := shotText(s, "id")
				if sid == "" {
					t.Fatalf("starter %q created shot with empty ID", starterID)
				}
				if seenShotIDs[sid] {
					t.Fatalf("starter %q reused shot ID %q across creations", starterID, sid)
				}
				seenShotIDs[sid] = true
			}
		}

		// Verify key views render cleanly for the created starter project with zero inline styles and toast region.
		for _, view := range []string{"board", "canvas", "sketch", "review", "music"} {
			viewRec := httptest.NewRecorder()
			h.ServeHTTP(viewRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(createdID, view, "", ""), nil))
			if viewRec.Code != http.StatusOK {
				t.Fatalf("starter %q view %q status = %d", starterID, view, viewRec.Code)
			}
			viewBody := viewRec.Body.String()
			if strings.Contains(viewBody, ` style="`) {
				t.Errorf("starter %q view %q emitted inline style attribute", starterID, view)
			}
			if !strings.Contains(viewBody, `id="studio-toast-region"`) {
				t.Errorf("starter %q view %q missing #studio-toast-region", starterID, view)
			}
		}
	}
}

func TestWorkspaceCSSDesignSystemCoverage(t *testing.T) {
	data, err := workspaceAssets.ReadFile("workspace.css")
	if err != nil {
		t.Fatalf("read workspace.css: %v", err)
	}
	css := string(data)
	required := []string{
		"--sbd-sidebar:228px",
		`[data-theme="screening"]`,
		"@media (max-width: 920px)",
		"@media (prefers-reduced-motion: reduce)",
		".sketch-studio",
		".sketch-toolbar",
		".sketch-swatches",
		".sketch-canvas-wrap",
		".sketch-underlay-controls",
		".canvas-board-shell",
		".color-script-strip",
		".color-swatch",
		".beat-card-index",
		".waveform-hud",
		".loudness-badge",
		".waveform-svg",
		".beat-markers",
		".spectrum-ribbon",
		".review-scrubber",
		".review-timecode",
		".review-speed-group",
		".review-jump-strip",
		".readiness-strip",
		".board-filter-bar",
		".filter-pill",
		".readiness-badges",
		".readiness-badge",
		".shot-card.is-dragging",
		".shot-card.is-drop-target",
		".peer-pill",
		".live-room-card",
		"#collaborator-presence-bar",
		`[data-oauth-provider="google"]`,
		".onboarding-grid",
		".starter-card",
		"#studio-toast-region",
		".studio-toast",
	}
	for _, token := range required {
		if !strings.Contains(css, token) {
			t.Errorf("workspace.css missing required design-system rule/selector %q", token)
		}
	}
}
