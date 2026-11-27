package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func productionClip(t *testing.T, color string) []byte {
	t.Helper()
	if _, e := exec.LookPath(videoTool("ffmpeg")); e != nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal(e)
		}
		t.Skip("ffmpeg unavailable")
	}
	file := filepath.Join(t.TempDir(), "fixture.mp4")
	_, e := runMedia(30*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c="+color+":s=96x64:r=25", "-t", "2", "-c:v", "libx264", "-pix_fmt", "yuv420p", file)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestDirectorProductionWorkflow(t *testing.T) {
	s := testStore(t)
	film := productionClip(t, "red")
	other := productionClip(t, "blue")
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	scout := url.Values{"title": {"Wave at counter"}, "source": {"Original reel"}, "notes": {"The pause before the turn"}, "in_frame": {"13"}, "out_frame": {"30"}}
	check(s.saveScout(scout, "source.mp4", int64(len(film)), bytes.NewReader(film)))
	lib, e := s.scoutRows()
	check(e)
	if len(lib) != 1 || number(lib[0], "fps_num") != 25 {
		t.Fatal("source-frame clock lost")
	}
	p := createTestProject(t, s)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	p, e = s.promoteScout(id, sid, shotText(lib[0], "id"), documentRevision(p))
	check(e)
	p, e = s.promoteScout(id, sid, shotText(lib[0], "id"), documentRevision(p))
	check(e)
	takes := list(list(p, "shots")[0], "assets")
	if len(takes) != 1 || sourceTime(takes[0], number(takes[0], "in_seconds")) != "13/25s" || sourceTime(takes[0], 327.32) != "8183/25s" {
		t.Fatalf("wrong range %s", jsonText(takes))
	}
	a := shotText(takes[0], "id")
	p, e = s.ImportMedia(id, sid, "clip", "B.mp4", int64(len(other)), bytes.NewReader(other), documentRevision(p), "", "")
	check(e)
	b := shotText(list(list(p, "shots")[0], "assets")[1], "id")
	wave := fixtureWAV(2)
	p, e = s.ImportMedia(id, sid, "soundtrack", "cue.wav", int64(len(wave)), bytes.NewReader(wave), documentRevision(p), "", "")
	check(e)
	v := url.Values{"before": {a}, "after": {b}, "before_frame": {"1"}, "after_frame": {"2"}, "fps": {"25"}, "frames": {"25"}, "start_frame": {"3"}, "title": {"Turn"}, "question": {"Does the gesture read?"}, "protect": {"Hold the glance"}}
	p, e = s.preparePassage(id, sid, documentRevision(p), v)
	check(e)
	cut, e := s.loadCutComparison(id)
	check(e)
	if cut == nil || cut.AfterFrame != 2 || cut.StartFrame != 3 {
		t.Fatal("passage identity lost")
	}
	basis := cut.basis()
	checkReviewPayloads(t, s, cut, filepath.Join(s.path, id, cut.previewPath()))
	finding := url.Values{"basis": {basis}, "state": {"Open"}, "frame": {"12"}, "reviewer": {"Director"}, "note": {"Protect the wrist."}}
	p, e = s.saveCutNote(id, documentRevision(p), finding)
	check(e)
	if len(carryNotes(p, cut)) != 1 {
		t.Fatal("open finding lost")
	}
	finding.Set("note_id", shotText(list(p, "cut_notes")[0], "id"))
	finding.Set("state", "Fixed")
	p, e = s.saveCutNote(id, documentRevision(p), finding)
	check(e)
	if len(carryNotes(p, cut)) != 0 {
		t.Fatal("resolved finding resurfaced")
	}
	p, e = s.saveComparisonDecision(id, documentRevision(p), basis, "Approve revised cut", "Keep the timing")
	check(e)
	cloud, e := s.Cloud()
	check(e)
	check(cloud.Allowance(id, .50))
	calls := 0
	run := func(ctx context.Context, c *cutComparison, model, path string, limit float64) (ProjectDocument, error) {
		calls++
		if _, e := os.Stat(path); e != nil {
			t.Fatal(e)
		}
		if model == neonReviewModel {
			return finishReview(ProjectDocument{"actual_cost_usd": rawValue(.05), "remote_id": rawValue("N1")}, "", false)
		}
		return finishReview(ProjectDocument{"actual_cost_usd": rawValue(.12), "remote_id": rawValue("C1")}, "The wider pose reads.", true)
	}
	screens := func(model string, yes bool) error {
		return cloud.reviewPassage(id, model, reviewBasis(cut, model), yes, run)
	}
	if screens(claudeReviewModel, false) == nil || calls != 0 {
		t.Fatal("unconfirmed spend")
	}
	check(screens(claudeReviewModel, true))
	check(screens(claudeReviewModel, true))
	if calls != 1 {
		t.Fatal("duplicate review")
	}
	if screens(neonReviewModel, true) == nil {
		t.Fatal("empty verdict passed")
	}
	status, e := cloud.Status(id)
	check(e)
	if fmt.Sprintf("%.2f", number(status, "committed_usd")) != "0.17" {
		t.Fatalf("charge missing %s", jsonText(status))
	}
	check(cloud.Allowance(id, .17))
	if screens(neonReviewModel, true) == nil || calls != 2 {
		t.Fatal("excess spend")
	}
	receipt := url.Values{"provider": {"Grok"}, "model": {"manual"}, "kind": {"video"}, "request_id": {"outside-1"}, "cost": {"0.08"}}
	check(cloud.recordReceipt(id, sid, receipt))
	check(cloud.recordReceipt(id, sid, receipt))
	status, e = cloud.Status(id)
	check(e)
	if len(list(status, "jobs")) != 3 || fmt.Sprintf("%.2f", number(status, "committed_usd")) != "0.25" {
		t.Fatal("external actuals")
	}
	p, e = s.importReleaseFile(id, documentRevision(p), "Picture master", "v1.mp4", int64(len(other)), bytes.NewReader(other))
	check(e)
	srt := []byte("1\n00:00:00,000 --> 00:00:01,000\nThe line.\n")
	p, e = s.importReleaseFile(id, documentRevision(p), "Captions", "v1.srt", int64(len(srt)), bytes.NewReader(srt))
	check(e)
	files := list(p, "release_files")
	rv := url.Values{"version": {"Director v1"}, "basis": {basis}, "Picture master": {shotText(files[0], "id")}, "Captions": {shotText(files[1], "id")}}
	p, e = s.saveRelease(id, documentRevision(p), rv)
	check(e)
	release := shotText(list(p, "release_masters")[0], "id")
	p, e = s.linkRelease(id, documentRevision(p), release, "https://example.com/private")
	check(e)
	export, e := s.releasePackage(id, release)
	check(e)
	version, count, e := verifyReleaseArchive(filepath.Join(s.path, id, export))
	check(e)
	if version != "Director v1" || count != 2 {
		t.Fatal("portable check lost the release version")
	}
	zipfile, e := zip.OpenReader(filepath.Join(s.path, id, export))
	check(e)
	defer zipfile.Close()
	if len(zipfile.File) != 3 {
		t.Fatal("release dependency missing")
	}
	review, e := s.ExportReview(id)
	check(e)
	z, e := zip.OpenReader(filepath.Join(s.path, id, review))
	check(e)
	defer z.Close()
	if _, e = z.Open("comparisons/" + cut.PreviewSHA256 + ".mp4"); e != nil {
		t.Fatal(e)
	}
	check(os.WriteFile(filepath.Join(s.path, id, shotText(files[0], "path")), []byte("changed"), 0600))
	if _, e = s.releasePackage(id, release); e == nil {
		t.Fatal("changed master packaged")
	}
	// Changing the master invalidates approval even if the old A/B is still playable.
	wave[len(wave)-1] ^= 1
	p, e = s.ImportMedia(id, sid, "soundtrack", "new.wav", int64(len(wave)), bytes.NewReader(wave), documentRevision(p), "", "")
	check(e)
	if _, e = s.saveComparisonDecision(id, documentRevision(p), basis, "Approve revised cut", ""); e == nil || errors.Is(e, ErrRevision) {
		t.Fatalf("superseded master approved: %v", e)
	}
}

func checkReviewPayloads(t *testing.T, s *ProjectStore, c *cutComparison, media string) {
	t.Helper()
	handler := workspaceHandler{store: s}
	for _, model := range []string{claudeReviewModel, neonReviewModel} {
		var calls int
		transport := planningTransport(func(r *http.Request) (*http.Response, error) {
			var body ProjectDocument
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			content := list(list(body, "messages")[0], "content")
			calls++
			var response string
			switch r.URL.Path {
			case "/v1/messages/count_tokens":
				response = `{"input_tokens":3000}`
			case "/v1/messages":
				if len(content) != 5 || shotText(object(body, "output_config"), "effort") != "xhigh" || number(body, "max_tokens") < 1200 {
					t.Fatal("Claude packet lost evidence or effort")
				}
				response = `{"model":"claude-fable-5-2","stop_reason":"end_turn","usage":{"input_tokens":3000,"output_tokens":1600},"content":[{"type":"text","text":"Frame 12. Protect the hand."}]}`
			case "/api/v1/chat/completions":
				if len(content) != 7 || shotText(content[1], "type") != "video_url" || shotText(content[2], "type") != "input_audio" || shotText(object(body, "reasoning"), "effort") != "high" {
					t.Fatal("Neon sound-on evidence or effort missing")
				}
				response = `{"id":"N2","model":"google/gemini-4-neon","usage":{"cost":0.05123},"choices":[{"finish_reason":"stop","message":{"content":"The pause reads."}}]}`
			default:
				t.Fatalf("unexpected provider operation %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Request-Id": {"C2"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
		})
		claude := func(scope string) *claudePlanner {
			p := newClaudePlanner(scope)
			p.key = func(context.Context) (string, error) { return "test", nil }
			p.client.Transport = transport
			return p
		}
		neon := func() generationProvider {
			p := newOpenRouterProvider()
			p.key = func() (string, error) { return "test", nil }
			p.http.Transport = transport
			return p
		}
		_, _, cap := reviewConfig(model, c)
		rec, e := handler.screenWithProviders(context.Background(), c, model, media, cap, claude, neon)
		if e != nil {
			t.Fatal(e)
		}
		if len(object(rec, "evidence_details")) == 0 || shotText(rec, "verdict") == "" || number(rec, "actual_cost_usd") <= 0 || calls < 1 {
			t.Fatal("missing provider receipt")
		}
	}
}
