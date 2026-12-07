package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"m31labs.dev/gosx/game/audio/wav"
	"m31labs.dev/gosx/game/audio/worklet"
)

func assertCloseFloat(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.6f, want %.6f (tol %.6f)", label, got, want, tol)
	}
}

func TestParseCicadaEdition1SongAndSceneTempos(t *testing.T) {
	src := `
// Edition 1 song with humanized labels, track intensity, and coda tempo step
title "Harbor Run"
tempo 120
meter 4/4
key a minor
seed 777

track drums drums {}
track bass fm_bass {}
track chords poly_keys {}
track lead acid {}

pattern beat drums { bd: X... ch: x.x. }
pattern sub { 1 . 5, . }
pattern pad { [1 3 5] - - . }
pattern hook { 5' . 3' . }

scene intro {
  drums = off
  bass = sub
  chords = pad
  lead = off
}

scene verse {
  drums = beat
  bass = keep
  chords = keep
}

scene chorus_2 {
  drums = beat
  bass = sub
  chords = pad
  lead = hook
}

scene outro {
  drums = stop
  lead = stop
  tempo = 80
}

song {
  intro*4
  verse*8
  chorus_2*8
  outro*2
}
`
	score, err := ParseCicadaScore(src)
	if err != nil {
		t.Fatalf("ParseCicadaScore failed: %v", err)
	}
	if score.Edition != 1 || score.Title != "Harbor Run" || score.KeyRoot != "a" || score.KeyMode != "minor" || score.Seed != 777 {
		t.Fatalf("unexpected header metadata: %+v", score)
	}
	if len(score.Sections) != 4 {
		t.Fatalf("expected 4 sections, got %d", len(score.Sections))
	}

	// At 120 BPM in 4/4: 1 bar = 4 beats * 0.5s = 2.0s.
	// intro*4 -> bars 1..4 -> 0.0..8.0s (2 active tracks: bass, chords)
	// verse*8 -> bars 5..12 -> 8.0..24.0s (3 active tracks: drums, bass, chords)
	// chorus_2*8 -> bars 13..20 -> 24.0..40.0s (4 active tracks: all 4)
	// outro*2 at 80 BPM -> 1 bar = 4 * (60/80) = 3.0s -> 2 bars = 6.0s -> 40.0..46.0s (2 active tracks: bass, chords)
	s0, s1, s2, s3 := score.Sections[0], score.Sections[1], score.Sections[2], score.Sections[3]
	if s0.Label != "Intro" || s0.BarStart != 1 || s0.BarCount != 4 || s0.ActiveTracks != 2 || s0.HasDrums {
		t.Fatalf("unexpected intro section: %+v", s0)
	}
	assertCloseFloat(t, "intro start", s0.StartSeconds, 0, 1e-5)
	assertCloseFloat(t, "intro end", s0.EndSeconds, 8.0, 1e-5)

	if s1.Label != "Verse" || s1.BarStart != 5 || s1.BarCount != 8 || s1.ActiveTracks != 3 || !s1.HasDrums {
		t.Fatalf("unexpected verse section: %+v", s1)
	}
	assertCloseFloat(t, "verse start", s1.StartSeconds, 8.0, 1e-5)
	assertCloseFloat(t, "verse end", s1.EndSeconds, 24.0, 1e-5)

	if s2.Label != "Chorus 2" || s2.Kind != "chorus" || s2.BarStart != 13 || s2.BarCount != 8 || s2.ActiveTracks != 4 {
		t.Fatalf("unexpected chorus_2 section: %+v", s2)
	}
	assertCloseFloat(t, "chorus_2 start", s2.StartSeconds, 24.0, 1e-5)
	assertCloseFloat(t, "chorus_2 end", s2.EndSeconds, 40.0, 1e-5)
	if !(s2.Intensity > s1.Intensity && s1.Intensity > s0.Intensity) {
		t.Fatalf("expected rising intensity across intro->verse->chorus: %.2f, %.2f, %.2f", s0.Intensity, s1.Intensity, s2.Intensity)
	}

	if s3.Label != "Outro" || s3.BarStart != 21 || s3.BarCount != 2 || s3.BPM != 80 || s3.ActiveTracks != 2 {
		t.Fatalf("unexpected outro section: %+v", s3)
	}
	assertCloseFloat(t, "outro start", s3.StartSeconds, 40.0, 1e-5)
	assertCloseFloat(t, "outro end", s3.EndSeconds, 46.0, 1e-5)
	assertCloseFloat(t, "total duration", score.DurationSeconds, 46.0, 1e-5)

	// Verify 3/4 waltz meter bar-to-seconds math (3 quarter beats per bar).
	waltz, err := ParseCicadaScore(`
title "Waltz Cue"
tempo 120
meter 3/4
track p piano {}
pattern m { step = 1/4 1 3 5 }
scene main { p = m }
song { main*4 }
`)
	if err != nil {
		t.Fatalf("3/4 parse failed: %v", err)
	}
	// 4 bars * 3 beats * 0.5s = 6.0s
	assertCloseFloat(t, "3/4 duration", waltz.DurationSeconds, 6.0, 1e-5)
}

func TestParseCicadaEdition2ArrangeVariableTempoMath(t *testing.T) {
	// Test both braced place syntax and compact inline at=@bar.beat.tick length=Nbars syntax.
	src := `cicada 2
title "Piecewise Clock"
tempo 120
meter 4/4
key d dorian
seed 42

track bass acid {}
track drums drums {}

pattern pulse { c2 . g2 . }
pattern beat drums { bd: X... sd: ..X. }

arrange {
  tempo @1.1.1 120;
  tempo @3.1.1 96;
  tempo @5.1.1 160;
  place opening bass pulse at=@1.1.1 length=2bars;
  place breathing bass pulse { at = @3.1.1 length = 2bars }
  place sprint_drums drums beat at=@5.1.1 length=2bars
  place sprint_bass bass pulse { at = @5.1.1 length = 2bars }
}
`
	score, err := ParseCicadaScore(src)
	if err != nil {
		t.Fatalf("Edition 2 arrange parse failed: %v", err)
	}
	if score.Edition != 2 || score.ArrangementMode != "arrange" || score.TotalBars != 6 {
		t.Fatalf("unexpected edition 2 metadata: %+v", score)
	}
	if len(score.Sections) != 3 {
		t.Fatalf("expected 3 sections, got %d: %+v", len(score.Sections), score.Sections)
	}

	// Bars 1..2 at 120 BPM: 8 beats * 0.5s = 4.0s (0.0 -> 4.0)
	// Bars 3..4 at 96 BPM:  8 beats * 0.625s = 5.0s (4.0 -> 9.0)
	// Bars 5..6 at 160 BPM: 8 beats * 0.375s = 3.0s (9.0 -> 12.0)
	assertCloseFloat(t, "sec0 start", score.Sections[0].StartSeconds, 0.0, 1e-5)
	assertCloseFloat(t, "sec0 end", score.Sections[0].EndSeconds, 4.0, 1e-5)
	assertCloseFloat(t, "sec1 start", score.Sections[1].StartSeconds, 4.0, 1e-5)
	assertCloseFloat(t, "sec1 end", score.Sections[1].EndSeconds, 9.0, 1e-5)
	assertCloseFloat(t, "sec2 start", score.Sections[2].StartSeconds, 9.0, 1e-5)
	assertCloseFloat(t, "sec2 end", score.Sections[2].EndSeconds, 12.0, 1e-5)
	assertCloseFloat(t, "arrange total", score.DurationSeconds, 12.0, 1e-5)

	if score.Sections[2].Label != "Sprint" || score.Sections[2].ActiveTracks != 2 || !score.Sections[2].HasDrums {
		t.Fatalf("expected grouped Sprint section with 2 tracks & drums, got %+v", score.Sections[2])
	}

	// Verify mid-bar tempo change integration (@2.3.1 = bar 2 beat 3 = 6 beats into song).
	midBar, err := ParseCicadaScore(`cicada 2
tempo 120
track bass fm_bass {}
pattern p { 1 . 5 . }
arrange {
  tempo @1.1.1 120
  tempo @2.3.1 60
  place main bass p { at = @1.1.1 length = 2bars }
}
`)
	if err != nil {
		t.Fatalf("mid-bar tempo parse failed: %v", err)
	}
	// First 6 beats at 120 BPM = 3.0s; remaining 2 beats of bar 2 at 60 BPM = 2.0s; total = 5.0s!
	assertCloseFloat(t, "mid-bar tempo total", midBar.DurationSeconds, 5.0, 1e-5)
}

func TestParseCicadaStructuredLineDiagnostics(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantLine int
		wantCode string
	}{
		{
			name: "unknown scene in song",
			src: `title "Bad"
track b fm_bass {}
pattern p { 1 }
scene intro { b = p }
song {
  intro*2
  missing_chorus*4
}`,
			wantLine: 7,
			wantCode: "CICADA-REFERENCE",
		},
		{
			name: "invalid tempo range",
			src: `title "Fast"
tempo 999
track b fm_bass {}
pattern p { 1 }
scene s { b = p }
song { s*2 }`,
			wantLine: 2,
			wantCode: "CICADA-PARAM",
		},
		{
			name: "invalid meter denominator",
			src: `title "Odd"
meter 5/7
track b fm_bass {}
pattern p { 1 }
scene s { b = p }
song { s*2 }`,
			wantLine: 2,
			wantCode: "CICADA-PARAM",
		},
		{
			name: "unclosed brace",
			src: `title "Open"
track b fm_bass {}
scene intro {
  b = stop
`,
			wantLine: 3,
			wantCode: "CICADA-SYNTAX",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCicadaScore(tc.src)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			var ce *CicadaParseError
			if !errors.As(err, &ce) || len(ce.Diagnostics) == 0 {
				t.Fatalf("expected *CicadaParseError with diagnostics, got %T: %v", err, err)
			}
			d := ce.Diagnostics[0]
			if d.Line != tc.wantLine || d.Code != tc.wantCode {
				t.Fatalf("diagnostic = %+v, want line=%d code=%s", d, tc.wantLine, tc.wantCode)
			}
		})
	}
}

func TestCicadaStartersAndPureGoGoSXSynthesis(t *testing.T) {
	t.Setenv("STORYBOARD_CICADA_BIN", "none")

	starters := CicadaStarters()
	if len(starters) < 3 {
		t.Fatalf("expected at least 3 built-in starter scores, got %d", len(starters))
	}
	for _, st := range starters {
		t.Run(st.ID, func(t *testing.T) {
			data, score, engine, err := RenderCicadaWAV(context.Background(), st.Source)
			if err != nil {
				t.Fatalf("RenderCicadaWAV(%s) failed: %v", st.ID, err)
			}
			if engine != "gosx-synth" {
				t.Fatalf("engine = %q, want gosx-synth under STORYBOARD_CICADA_BIN=none", engine)
			}
			frames := wav.Frames(data, 2)
			if frames <= 0 {
				t.Fatalf("expected positive stereo PCM16 frames, got %d", frames)
			}
			expectedFrames := int(math.Ceil(score.DurationSeconds * float64(cicadaSynthRate)))
			if frames != expectedFrames {
				t.Fatalf("frames = %d, want %d", frames, expectedFrames)
			}

			// Verify deterministic byte-identical synthesis on repeated calls.
			data2, _, _, err := RenderCicadaWAV(context.Background(), st.Source)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, data2) {
				t.Fatal("pure-Go Cicada WAV synthesis was not byte-deterministic")
			}

			decoded, err := decodePCMWAV(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatalf("decodePCMWAV failed: %v", err)
			}
			analysis := analyzeDecodedWAV("proj", "sha", st.ID+".wav", decoded)
			if analysis.Loudness.Silent || analysis.Loudness.LUFS <= -50 {
				t.Fatalf("expected audible musical signal, got loudness %+v", analysis.Loudness)
			}
			if len(analysis.Beats) == 0 {
				t.Fatalf("expected detected beat onsets for starter %s", st.ID)
			}
		})
	}
}

func TestCicadaOptionalCLIBridgeWhenAvailable(t *testing.T) {
	const localCicada = "/home/draco/work/cicada/build/cicada"
	if info, err := os.Stat(localCicada); err != nil || info.IsDir() {
		t.Skip("local cicada binary not present; skipping optional CLI subprocess check")
	}
	t.Setenv("STORYBOARD_CICADA_BIN", localCicada)
	starter, _ := StarterCicadaScore("neon-drive")
	data, _, engine, err := RenderCicadaWAV(context.Background(), starter.Source)
	if err != nil {
		t.Fatalf("RenderCicadaWAV via cicada CLI failed: %v", err)
	}
	if engine != "cicada-cli" {
		t.Fatalf("expected cicada-cli engine, got %q", engine)
	}
	if _, err := decodePCMWAV(bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("CLI-rendered WAV failed decodePCMWAV: %v", err)
	}
}

func TestWorkspaceCicadaEndToEndSyncUndoSynthesizeAndWaveformHTTP(t *testing.T) {
	t.Setenv("STORYBOARD_CICADA_BIN", "none")

	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "cicada-csrf"}

	scoreText := `cicada 2
title "Midnight Circuit"
tempo 120
meter 4/4
key a minor
seed 101

track drums drums {}
track bass fm_bass {}
track chords poly_keys { octave = 3 }

pattern beat drums {
  bd: X... X... X... X...
  sd: .... X... .... X...
  ch: x.x. x.x. x.x. x.x.
}
pattern sub { 1 . 5, . 6, . 7, . }
pattern pad { [1 3 5] - - . [6, 1 3] - - . }

arrange {
  tempo @1.1.1 120
  tempo @3.1.1 150
  marker intro { at = @1.1.1 }
  place intro_chords chords pad { at = @1.1.1 length = 2bars }
  place intro_bass bass sub { at = @1.1.1 length = 2bars }
  marker drop { at = @3.1.1 }
  place drop_drums drums beat { at = @3.1.1 length = 2bars }
  place drop_bass bass sub { at = @3.1.1 length = 2bars }
  place drop_chords chords pad { at = @3.1.1 length = 2bars }
}
`

	// 1. Save .cicada score via HTTP POST /cicada-save
	rev := strconv.Itoa(documentRevision(p))
	res := workspacePost(h, "/cicada-save", url.Values{
		"csrf":         {"cicada-csrf"},
		"project":      {id},
		"revision":     {rev},
		"view":         {"music"},
		"cicada_score": {scoreText},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("POST /cicada-save status = %d, body = %s", res.Code, res.Body.String())
	}
	p, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if shotText(p, "cicada_score") != scoreText {
		t.Fatal("saved cicada_score mismatch")
	}

	// 2. Sync sections & cues via HTTP POST /cicada-sync
	rev = strconv.Itoa(documentRevision(p))
	res = workspacePost(h, "/cicada-sync", url.Values{
		"csrf":     {"cicada-csrf"},
		"project":  {id},
		"revision": {rev},
		"view":     {"music"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("POST /cicada-sync status = %d, body = %s", res.Code, res.Body.String())
	}
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	sections := list(p, "music_sections")
	if len(sections) != 2 {
		t.Fatalf("expected 2 synced music_sections, got %d", len(sections))
	}
	if shotText(sections[0], "label") != "Intro" || shotText(sections[1], "label") != "Drop" {
		t.Fatalf("unexpected section labels: %q, %q", shotText(sections[0], "label"), shotText(sections[1], "label"))
	}
	// Bars 1..2 @ 120 BPM = 0..4.0s; Bars 3..4 @ 150 BPM (0.4s/beat * 8 = 3.2s) = 4.0..7.2s
	assertCloseFloat(t, "synced Intro end", number(sections[0], "end_seconds"), 4.0, 1e-4)
	assertCloseFloat(t, "synced Drop end", number(sections[1], "end_seconds"), 7.2, 1e-4)
	if len(list(p, "music_cues")) < 2 {
		t.Fatalf("expected >= 2 synced music_cues, got %d", len(list(p, "music_cues")))
	}
	if len(list(p, "section_history")) != 1 {
		t.Fatalf("expected section_history entry for undo, got %d", len(list(p, "section_history")))
	}

	// 3. Verify section_history undo via POST /section-undo restores previous empty sections!
	rev = strconv.Itoa(documentRevision(p))
	res = workspacePost(h, "/section-undo", url.Values{
		"csrf":     {"cicada-csrf"},
		"project":  {id},
		"revision": {rev},
		"view":     {"sections"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("POST /section-undo status = %d", res.Code)
	}
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(list(p, "music_sections")) != 0 {
		t.Fatalf("expected 0 sections after undo, got %d", len(list(p, "music_sections")))
	}

	// Re-sync sections before synthesizing soundtrack WAV.
	rev = strconv.Itoa(documentRevision(p))
	res = workspacePost(h, "/cicada-sync", url.Values{
		"csrf":     {"cicada-csrf"},
		"project":  {id},
		"revision": {rev},
		"view":     {"music"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("re-sync failed: %d", res.Code)
	}
	p, _ = s.Load(id)

	// 4. Synthesize soundtrack WAV via POST /cicada-render
	rev = strconv.Itoa(documentRevision(p))
	res = workspacePost(h, "/cicada-render", url.Values{
		"csrf":     {"cicada-csrf"},
		"project":  {id},
		"revision": {rev},
		"view":     {"music"},
	})
	if res.Code != http.StatusSeeOther {
		t.Fatalf("POST /cicada-render status = %d, body = %s", res.Code, res.Body.String())
	}
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	track := object(p, "soundtrack")
	if track == nil || !boolean(p, "music_video") {
		t.Fatalf("expected attached soundtrack and music_video=true, got track=%v music_video=%v", track, boolean(p, "music_video"))
	}
	// Synced sections & cues should now carry the synthesized soundtrack's sha256.
	for _, sec := range list(p, "music_sections") {
		if shotText(sec, "track_sha256") != shotText(track, "sha256") {
			t.Fatalf("section %q track_sha256 = %q, want %q", shotText(sec, "label"), shotText(sec, "track_sha256"), shotText(track, "sha256"))
		}
	}

	// 5. Verify GET /music/waveform returns HTTP 200 with non-zero LUFS, peaks, beats, and 3-band spectrum.
	wfReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/music/waveform?project="+url.QueryEscape(id), nil)
	wfRec := httptest.NewRecorder()
	h.ServeHTTP(wfRec, wfReq)
	if wfRec.Code != http.StatusOK {
		t.Fatalf("GET /music/waveform status = %d, body = %s", wfRec.Code, wfRec.Body.String())
	}
	var wf WaveformAnalysis
	if err := json.Unmarshal(wfRec.Body.Bytes(), &wf); err != nil {
		t.Fatalf("failed to decode WaveformAnalysis JSON: %v", err)
	}
	if wf.Loudness.Silent || wf.Loudness.LUFS == 0 || wf.Loudness.LUFS <= -50 {
		t.Fatalf("expected non-silent LUFS, got %+v", wf.Loudness)
	}
	var maxPeak float64
	for _, b := range wf.Buckets {
		if b.Peak > maxPeak {
			maxPeak = b.Peak
		}
	}
	if len(wf.Buckets) == 0 || maxPeak <= 0.05 {
		t.Fatalf("expected non-zero waveform bucket peaks, got len=%d maxPeak=%.4f", len(wf.Buckets), maxPeak)
	}
	if len(wf.Beats) == 0 {
		t.Fatal("expected non-empty detected beat onsets in synthesized WAV")
	}
	var sumLow, sumMid, sumHigh float64
	for _, sf := range wf.Spectrum {
		sumLow += sf.Low
		sumMid += sf.Mid
		sumHigh += sf.High
	}
	if len(wf.Spectrum) == 0 || sumLow <= 0 || sumMid <= 0 || sumHigh <= 0 {
		t.Fatalf("expected non-zero 3-band spectrum energy, got low=%.3f mid=%.3f high=%.3f", sumLow, sumMid, sumHigh)
	}

	// 6. Verify zero inline style="..." and WebMCP + highlight markup on view=music and view=sections.
	for _, view := range []string{"music", "sections"} {
		pageReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, view, "", ""), nil)
		pageRec := httptest.NewRecorder()
		h.ServeHTTP(pageRec, pageReq)
		if pageRec.Code != http.StatusOK {
			t.Fatalf("GET view=%s status = %d", view, pageRec.Code)
		}
		html := pageRec.Body.String()
		if strings.Contains(strings.ToLower(html), ` style="`) || strings.Contains(strings.ToLower(html), ` style='`) {
			t.Fatalf("view=%s rendered forbidden inline style attribute", view)
		}
		if view == "music" {
			for _, needle := range []string{
				`Cicada Score &amp; Section Bridge`,
				`toolname="storyboard_sync_cicada_score"`,
				`data-webmcp-tool="storyboard_sync_cicada_score"`,
				`class="cicada-kw"`,
				`class="cicada-str"`,
				`class="cicada-num"`,
				`data-waveform-svg="true"`,
				`data-waveform-playhead="true"`,
				`data-waveform-readout="true"`,
				`data-soundtrack-player="true"`,
				`data-audition-start=`,
				`data-audition-end=`,
			} {
				if !strings.Contains(html, needle) {
					t.Fatalf("view=music missing expected markup %q", needle)
				}
			}
		}
	}
}

func TestWorkspaceAudioWorkletEndpoint(t *testing.T) {
	s := testStore(t)
	h := &workspaceHandler{store: s, csrf: "worklet-csrf"}

	target := "http://127.0.0.1:4444/audio/worklet/" + worklet.Path()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d", target, rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("Content-Type = %q, want text/javascript", ct)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("expected strict 'self' script CSP header, got %q", csp)
	}
	if !bytes.Equal(rec.Body.Bytes(), worklet.Source()) {
		t.Fatalf("worklet body length %d did not match worklet.Source() length %d", rec.Body.Len(), len(worklet.Source()))
	}

	// HEAD request with ETag conditional match should return 304 Not Modified.
	headReq := httptest.NewRequest(http.MethodHead, target, nil)
	headReq.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	headRec := httptest.NewRecorder()
	h.ServeHTTP(headRec, headReq)
	if headRec.Code != http.StatusNotModified {
		t.Fatalf("HEAD conditional status = %d, want 304", headRec.Code)
	}

	// Unknown path under /audio/worklet/ must return 404.
	badReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/audio/worklet/unknown.js", nil)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusNotFound {
		t.Fatalf("unknown worklet asset status = %d, want 404", badRec.Code)
	}
}
