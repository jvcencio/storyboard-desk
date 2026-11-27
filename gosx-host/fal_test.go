package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFalDialoguePreviewBeforeStarter(t *testing.T) {
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	wav := fixtureWAV(4)
	wav[44], wav[44+32000-1] = 9, 17
	p, err := store.importPerformance(pid, sid, "delivery.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), performanceImport{source: "Recorded performance"})
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.lockSceneAudio(pid, sid, shotText(list(p, "scene_audio_takes")[0], "id"), documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	c, err := store.Cloud()
	if err != nil {
		t.Fatal(err)
	}
	q, err := c.Prepare(pid, sid, documentRevision(p), ProjectDocument{"model": rawValue(falModel), "kind": rawValue("video"), "prompt": rawValue("Follow the locked delivery."), "duration": rawValue(4), "resolution": rawValue("720p"), "use_dialogue": rawValue(true)})
	if err != nil || !boolean(q, "needs_starter") || number(q, "reserved_usd") <= 0 {
		t.Fatalf("missing preview quote: %v", err)
	}
	qid := shotText(q, "id")
	h := &workspaceHandler{store: store}
	fetch := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4444/fal-dialogue.wav?project="+pid+"&quote="+qid, nil))
		return w
	}
	res := fetch()
	audio := res.Body.Bytes()
	if res.Code != 200 || len(audio) != len(wav) || !bytes.Equal(audio[44:44+32000], wav[44:44+32000]) || !bytes.Equal(audio[44+32000:], make([]byte, 32000)) || fmt.Sprintf("%x", sha256.Sum256(audio)) != shotText(list(q, "refs")[0], "sha256") {
		t.Fatal("preview differs from the quoted reference", res.Code)
	}
	c.falConnected = true
	if _, err = c.Submit(qid, true); err == nil || !strings.Contains(err.Error(), "starter") || len(c.jobs) != 0 {
		t.Fatal("preview without a starter must never queue a job", err)
	}
	if _, err = store.lockSceneAudio(pid, sid, "", documentRevision(p)); err != nil || fetch().Code != http.StatusConflict {
		t.Fatal("stale audio preview", err)
	}
}

type falTestTransport func(*http.Request) (*http.Response, error)

func TestFalTokenReservationIncludesClosingFrame(t *testing.T) {
	model := falEntry()
	model["rate"] = rawValue(ProjectDocument{"unit": rawValue("1000 tokens"), "unit_price": rawValue(.0214)})
	for seconds, want := range map[float64]float64{8: 3.7172, 12: 5.5662} {
		if got := falReserve(model, seconds); got != want {
			t.Errorf("%.0f seconds: reserved %.4f, want %.4f", seconds, got, want)
		}
	}
}

func (f falTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFalDialogueSubmissionAndRecovery(t *testing.T) {
	store, cloud, other, id, sid, aid := cloudFixture(t)
	wav := fixtureWAV(4)
	p, err := store.ImportMedia(id, sid, "soundtrack", "dialogue.wav", int64(len(wav)), bytes.NewReader(wav), 2, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.Choose(id, sid, "keyframe", aid, true, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	provider := newFalProvider()
	provider.key = func() (string, error) { return "test", nil }
	submits := 0
	provider.client.Transport = falTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Key test" {
			t.Fatal("missing auth")
		}
		var result string
		switch r.URL.Host + r.URL.Path {
		case "api.fal.ai/v1/models/pricing":
			result = `{"prices":[{"endpoint_id":"` + falModel + `","unit":"second","currency":"USD","unit_price":0.55}]}`
		case "queue.fal.run/" + falModel:
			submits++
			data, _ := io.ReadAll(r.Body)
			body, err := decodeDocument(string(data))
			if err != nil {
				t.Fatal(err)
			}
			audio := stringsList(body, "audio_urls")
			if len(audio) != 1 || audio[0] != "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(wav) || len(stringsList(body, "image_urls")) != 1 || !boolean(body, "generate_audio") || shotText(body, "duration") != "4" {
				t.Fatal("wrong fal reference payload")
			}
			result = `{"request_id":"req1"}`
		case "queue.fal.run/bytedance/seedance-2.5/requests/req1/status":
			result = `{"status":"IN_PROGRESS"}`
		case "api.fal.ai/v1/models/billing-events":
			if r.URL.Query().Get("request_id") != "req1" {
				t.Fatal("unscoped billing")
			}
			result = `{"billing_events":[{"request_id":"req1","endpoint_id":"` + falModel + `","cost_total":1.27}],"has_more":false}`
		default:
			t.Fatalf("unexpected request %v", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	cloud.fal = provider
	if err = cloud.ConnectFal(id); err != nil {
		t.Fatal(err)
	}
	cloud.connected = false
	raw := ProjectDocument{"kind": rawValue("video"), "model": rawValue(falModel), "resolution": rawValue("720p"), "prompt": rawValue("Follow the recorded line."), "duration": rawValue(12), "use_dialogue": rawValue(true)}
	if _, err = cloud.Prepare(id, sid, documentRevision(p), raw); err == nil {
		t.Fatal("accepted the wrong dialogue length")
	}
	raw["duration"] = rawValue(4)
	q, err := cloud.Prepare(id, sid, documentRevision(p), raw)
	if err != nil || number(q, "reserved_usd") != 2.2 {
		t.Fatalf("quote %v %v", q["reserved_usd"], err)
	}
	jid := shotText(q, "id")
	if _, err = cloud.Submit(jid, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		j, err := cloud.Process(jid)
		if err != nil || shotText(j, "status") != "in_progress" {
			t.Fatalf("poll %v %v", j, err)
		}
	}
	if submits != 1 || other.videos != 0 {
		t.Fatal("wrong provider or duplicate generation")
	}
	if err = cloud.update(cloud.jobs[jid], ProjectDocument{"usage_cost_usd": rawValue(2.3)}); err != nil || cloud.spent(id) != 2.3 {
		t.Fatal("unit charge above the reservation must count toward the allowance")
	}
	if err = cloud.falBill(cloud.jobs[jid]); err != nil || cloud.spent(id) != 1.27 {
		t.Fatalf("receipt reconciliation: %v", err)
	}
}
func TestFalResultDownloadDoesNotForwardCredentials(t *testing.T) {
	p := newFalProvider()
	p.key = func() (string, error) { return "test", nil }
	host := "v3.fal.media"
	p.client.Transport = falTestTransport(func(r *http.Request) (*http.Response, error) {
		body := "video"
		if r.URL.Host == "queue.fal.run" {
			body = `{"video":{"url":"https://` + host + `/file"}}`
		} else if r.URL.Host != "v3.fal.media" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected authenticated CDN request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if b, err := p.Download("req1"); err != nil || string(b) != "video" {
		t.Fatal(err)
	}
	host = "other.invalid"
	if _, err := p.Download("req1"); err == nil {
		t.Fatal("accepted unknown download host")
	}
}
