package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/gosx"
)

func TestStageNavViewToStageMapping(t *testing.T) {
	cases := map[string]string{
		"direction":  "story",
		"planning":   "story",
		"music":      "story",
		"episode":    "story",
		"references": "story",

		"board":    "stage",
		"canvas":   "stage",
		"sketch":   "stage",
		"blocking": "stage",

		"review":      "cut",
		"scene-audio": "cut",
		"sections":    "cut",
		"compare":     "cut",

		"library":  "produce",
		"generate": "produce",
		"scouting": "produce",

		"exports": "ship",
		"handoff": "ship",

		"":        "stage",
		"unknown": "stage",
	}

	for view, want := range cases {
		if got := studioStageForView(view); got != want {
			t.Errorf("studioStageForView(%q) = %q, want %q", view, got, want)
		}
	}
}

func stageViewNames(stages []studioStage, stageID string) []string {
	for _, st := range stages {
		if st.ID == stageID {
			out := make([]string, 0, len(st.Views))
			for _, v := range st.Views {
				out = append(out, v.View)
			}
			return out
		}
	}
	return nil
}

func TestStageNavModeOrdering(t *testing.T) {
	standard := ProjectDocument{"title": rawValue("Standard Drama")}
	audioFirstDoc := ProjectDocument{"title": rawValue("Audio-First Drama"), "audio_first": rawValue(true), "music_video": rawValue(false)}
	musicVideoDoc := ProjectDocument{"title": rawValue("Music Video"), "music_video": rawValue(true)}

	t.Run("standard", func(t *testing.T) {
		stages := studioStages(standard)
		if len(stages) != 5 {
			t.Fatalf("len(stages) = %d, want 5", len(stages))
		}
		wantOrder := []string{"story", "stage", "cut", "produce", "ship"}
		wantDefaults := []string{"direction", "board", "review", "library", "exports"}
		for i, st := range stages {
			if st.ID != wantOrder[i] {
				t.Errorf("stage[%d].ID = %q, want %q", i, st.ID, wantOrder[i])
			}
			if st.DefaultView != wantDefaults[i] {
				t.Errorf("stage[%d].DefaultView = %q, want %q", i, st.DefaultView, wantDefaults[i])
			}
		}
		if got, want := stageViewNames(stages, "story"), []string{"direction", "planning", "music", "episode", "references"}; !reflect.DeepEqual(got, want) {
			t.Errorf("standard story views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "stage"), []string{"board", "canvas", "sketch"}; !reflect.DeepEqual(got, want) {
			t.Errorf("standard stage views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "cut"), []string{"review", "scene-audio", "sections", "compare"}; !reflect.DeepEqual(got, want) {
			t.Errorf("standard cut views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "produce"), []string{"library", "generate", "scouting"}; !reflect.DeepEqual(got, want) {
			t.Errorf("standard produce views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "ship"), []string{"exports", "handoff"}; !reflect.DeepEqual(got, want) {
			t.Errorf("standard ship views = %v, want %v", got, want)
		}
	})

	t.Run("audio-first", func(t *testing.T) {
		stages := studioStages(audioFirstDoc)
		if got, want := stageViewNames(stages, "story"), []string{"direction", "planning", "music", "episode", "references"}; !reflect.DeepEqual(got, want) {
			t.Errorf("audio-first story views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "cut"), []string{"scene-audio", "review", "compare", "sections"}; !reflect.DeepEqual(got, want) {
			t.Errorf("audio-first cut views = %v, want %v", got, want)
		}
	})

	t.Run("music-video", func(t *testing.T) {
		stages := studioStages(musicVideoDoc)
		if got, want := stageViewNames(stages, "story"), []string{"planning", "music", "direction", "episode", "references"}; !reflect.DeepEqual(got, want) {
			t.Errorf("music-video story views = %v, want %v", got, want)
		}
		if got, want := stageViewNames(stages, "cut"), []string{"sections", "review", "scene-audio", "compare"}; !reflect.DeepEqual(got, want) {
			t.Errorf("music-video cut views = %v, want %v", got, want)
		}
	})
}

func TestStageNavRenderAllViewsAndCSP(t *testing.T) {
	f := newStudioContractFixture(t)

	allViews := []struct {
		view  string
		stage string
	}{
		{"direction", "story"},
		{"planning", "story"},
		{"music", "story"},
		{"episode", "story"},
		{"references", "story"},
		{"board", "stage"},
		{"canvas", "stage"},
		{"sketch", "stage"},
		{"review", "cut"},
		{"scene-audio", "cut"},
		{"sections", "cut"},
		{"compare", "cut"},
		{"library", "produce"},
		{"generate", "produce"},
		{"scouting", "produce"},
		{"exports", "ship"},
		{"handoff", "ship"},
	}

	shortcutViews := []string{"board", "review", "library", "generate", "music", "sections"}

	for _, tc := range allViews {
		t.Run("view/"+tc.view, func(t *testing.T) {
			u := "http://127.0.0.1:4492" + pageURL(f.projectID, tc.view, f.shotID, "")
			req := httptest.NewRequest(http.MethodGet, u, nil)
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET view=%s status = %d, want 200: %s", tc.view, rec.Code, rec.Body.String())
			}
			assertStrictStudioCSP(t, "stage-nav/"+tc.view, rec.Header())
			body := rec.Body.String()
			assertNoInlineStyleAttr(t, "stage-nav/"+tc.view, body)

			for _, want := range []string{
				`data-stage-nav="true"`,
				`aria-label="Production stages"`,
				`data-stage-subnav="true"`,
				`aria-label="Workspace views"`,
				`data-active-stage="` + tc.stage + `"`,
				`class="stage-tab active" data-stage="` + tc.stage + `" aria-current="page"`,
				`data-studio-view="` + tc.view + `" data-view-tab="` + tc.view + `" aria-current="page"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("view=%s missing expected stage nav markup %q", tc.view, want)
				}
			}

			// Every Alt+1..Alt+6 shortcut target must be present in the DOM for workbenchClient.openView.
			for _, sc := range shortcutViews {
				if !strings.Contains(body, `data-studio-view="`+sc+`"`) {
					t.Errorf("view=%s missing shortcut target data-studio-view=%q", tc.view, sc)
				}
			}

			// 3D Blocking link appears in Stage & Draw when a shot is selected and not in room mode.
			hasBlockingLink := strings.Contains(body, `class="tab stage-subtab stage-blocking-link blocking-open"`)
			if tc.stage == "stage" && !hasBlockingLink {
				t.Errorf("view=%s expected 3D Blocking link in Stage & Draw subnav", tc.view)
			}
			if tc.stage != "stage" && hasBlockingLink {
				t.Errorf("view=%s unexpected 3D Blocking link outside Stage & Draw", tc.view)
			}
		})
	}
}

func TestStageNavBlockingLinkHiddenInRoomOrWithoutShot(t *testing.T) {
	base := workspacePage{
		project: ProjectDocument{"id": rawValue("p1"), "title": rawValue("Test")},
		shot:    ProjectDocument{"id": rawValue("s1"), "title": rawValue("Shot 1")},
		view:    "board",
	}

	normalHTML := gosx.RenderHTML(base.studioStageNav())
	if !strings.Contains(normalHTML, `stage-blocking-link`) || !strings.Contains(normalHTML, `3D Blocking`) {
		t.Errorf("expected 3D Blocking link when shot != nil and !shared, got: %s", normalHTML)
	}

	room := base
	room.shared = true
	roomHTML := gosx.RenderHTML(room.studioStageNav())
	if strings.Contains(roomHTML, `stage-blocking-link`) {
		t.Errorf("did not expect 3D Blocking link in shared room mode")
	}

	noShot := base
	noShot.shot = nil
	noShotHTML := gosx.RenderHTML(noShot.studioStageNav())
	if strings.Contains(noShotHTML, `stage-blocking-link`) {
		t.Errorf("did not expect 3D Blocking link when shot == nil")
	}
}

func TestStageNavScoutingWithoutProject(t *testing.T) {
	store, err := OpenProjectStore(t.TempDir(), true)
	if err != nil {
		t.Fatalf("OpenProjectStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	handler := &workspaceHandler{store: store, csrf: "test-csrf"}
	t.Cleanup(func() { handler.Close() })

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4492/?view=scouting", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /?view=scouting (no project) status = %d, want 200", rec.Code)
	}
	assertNoInlineStyleAttr(t, "scouting-no-project", rec.Body.String())

	// Also verify studioStageNav itself does not panic when w.project == nil.
	nilPage := workspacePage{view: "scouting"}
	html := gosx.RenderHTML(nilPage.studioStageNav())
	if !strings.Contains(html, `data-active-stage="produce"`) {
		t.Errorf("nil-project studioStageNav missing produce active stage: %s", html)
	}
}

func TestStageNavCSSThemesAndResponsive(t *testing.T) {
	data, err := workspaceAssets.ReadFile("workspace.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	for _, want := range []string{
		".studio-stage-nav",
		".stage-tabs",
		".stage-tab",
		".stage-subtabs",
		".stage-shortcut-anchors",
		`[data-theme="screening"] .stage-tabs`,
		`[data-theme="screening"] .stage-subtabs`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("workspace.css missing %q", want)
		}
	}
}
