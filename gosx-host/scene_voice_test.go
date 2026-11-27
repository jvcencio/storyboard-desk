package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type voiceTestAPI struct {
	rates         map[string]float64
	submissions   map[string][]ProjectDocument
	mp3           []byte
	pendingChecks map[string]int
}

// Exercise the real fal HTTP adapter, including its model-specific queue URLs
// and unauthenticated download. All input and output media is synthetic.
func useVoiceTestAPI(t *testing.T, c *CloudService) *voiceTestAPI {
	t.Helper()
	if _, err := exec.LookPath(videoTool("ffmpeg")); err != nil {
		t.Skip("requires FFmpeg for voice media conversion")
	}
	mp3, err := runMedia(15*time.Second, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-c:a", "libmp3lame", "-f", "mp3", "pipe:1")
	if err != nil {
		t.Fatal(err)
	}
	api := &voiceTestAPI{pendingChecks: map[string]int{}, rates: map[string]float64{falVoiceChange: 0.3, falVoiceTTS: 0.1}, submissions: map[string][]ProjectDocument{}, mp3: mp3}
	for model := range c.voices {
		p := newFalProvider()
		p.model = model
		p.key = func() (string, error) { return "test", nil }
		p.client.Transport = falTestTransport(func(r *http.Request) (*http.Response, error) {
			str := func(s string) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s))}, nil
			}
			if r.URL.Host == "v3.fal.media" {
				if r.Header.Get("Authorization") != "" {
					return nil, fmt.Errorf("credential sent to CDN")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(api.mp3))}, nil
			}
			if r.Header.Get("Authorization") != "Key test" {
				return nil, fmt.Errorf("incorrect fal authorization")
			}
			switch r.URL.Host + r.URL.Path {
			case "api.fal.ai/v1/models/pricing":
				if r.URL.Query().Get("endpoint_id") != model {
					return nil, fmt.Errorf("wrong price lookup")
				}
				unit := "minutes"
				if model == falVoiceTTS {
					unit = "1000 characters"
				}
				return str(fmt.Sprintf(`{"prices":[{"endpoint_id":%q,"unit":%q,"unit_price":%g,"currency":"USD"}]}`, model, unit, api.rates[model]))
			case "queue.fal.run/" + model:
				var data ProjectDocument
				if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
					return nil, err
				}
				if model == falVoiceTTS && (data["audio_url"] != nil || shotText(data, "text") == "") {
					return nil, fmt.Errorf("invalid TTS payload")
				}
				if model == falVoiceChange && (data["text"] != nil || !strings.HasPrefix(shotText(data, "audio_url"), "data:audio/wav;base64,")) {
					return nil, fmt.Errorf("invalid transformation payload")
				}
				api.submissions[model] = append(api.submissions[model], data)
				return str(`{"request_id":"` + strings.ReplaceAll(model, "/", "-") + `"}`)
			case "queue.fal.run/fal-ai/elevenlabs/requests/" + strings.ReplaceAll(model, "/", "-") + "/status":
				if api.pendingChecks[model] > 0 {
					api.pendingChecks[model]--
					return str(`{"status":"IN_QUEUE"}`)
				}
				return str(`{"status":"COMPLETED"}`)
			case "queue.fal.run/fal-ai/elevenlabs/requests/" + strings.ReplaceAll(model, "/", "-"):
				return str(`{"audio":{"url":"https://v3.fal.media/files/voice.mp3"}}`)
			case "api.fal.ai/v1/models/billing-events":
				return str(fmt.Sprintf(`{"billing_events":[{"endpoint_id":%q,"request_id":%q,"cost_total":0.007}],"has_more":false}`, model, strings.ReplaceAll(model, "/", "-")))
			default:
				return nil, fmt.Errorf("unexpected fal route: %s", r.URL)
			}
		})
		c.voices[model] = p
	}
	return api
}

func TestFalVoiceQuoteThroughLock(t *testing.T) {
	s := testStore(t)
	p := sceneAudioFixture(t, s)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	wav := fixtureWAV(5)
	p, err := s.importPerformance(pid, sid, "Quiet.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), performanceImport{source: "Recorded performance"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Cloud()
	if err != nil {
		t.Fatal(err)
	}
	original := shotText(list(p, "scene_audio_takes")[0], "id")
	api := useVoiceTestAPI(t, c)
	script := "[whispers] Sí."
	q, err := c.prepareVoices(pid, sid, documentRevision(p), original, "George", script)
	if err != nil || len(q) != 2 {
		t.Fatal(err)
	}
	if len(api.submissions) != 0 || number(q[0], "reserved_usd") != .30 || number(q[1], "reserved_usd") != .0014 {
		t.Fatal("incorrect price or paid quote", number(q[0], "reserved_usd"), number(q[1], "reserved_usd"))
	}
	submit := func(i int) error { _, err := c.Submit(shotText(q[i], "id"), true); return err }
	if err = c.Allowance(pid, .04); err != nil {
		t.Fatal(err)
	}
	if err = submit(0); err == nil || !strings.Contains(err.Error(), "allowance") || len(c.jobs) != 0 {
		t.Fatal("underfunded recording reserved", err)
	}
	if err = c.Allowance(pid, 1); err != nil {
		t.Fatal(err)
	}
	api.rates[falVoiceChange] = .4
	if err = submit(0); err == nil {
		t.Fatal("used stale rate")
	}
	api.rates[falVoiceChange] = .3
	// An open tab can submit an old fractional-minute quote after an upgrade.
	qpath := "cloud/quotes/" + shotText(q[0], "id") + ".json"
	legacy := cloneDocument(q[0])
	legacy["reserved_usd"] = rawValue(.025)
	if err = s.writeAuxJSON("", qpath, legacy); err != nil {
		t.Fatal(err)
	}
	if err = submit(0); err == nil || !strings.Contains(err.Error(), "fresh fal estimates") || len(c.jobs) != 0 || len(api.submissions) != 0 {
		t.Fatal("accepted a legacy underquote", err)
	}
	if err = s.writeAuxJSON("", qpath, q[0]); err != nil {
		t.Fatal(err)
	}
	for i, model := range []string{falVoiceChange, falVoiceTTS} {
		if err = submit(i); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			api.pendingChecks[model] = 1
			first, err := c.Process(shotText(q[i], "id"))
			if err != nil || shotText(first, "status") != "pending" {
				t.Fatal("queue status", err)
			}
			reopened, err := newCloudService(s, c.provider)
			if err != nil {
				t.Fatal(err)
			}
			reopened.voices = c.voices
			c = reopened
		}
		for range 2 {
			j, err := c.Process(shotText(q[i], "id"))
			if err != nil || shotText(j, "status") != "done" || number(j, "actual_cost_usd") != .007 {
				t.Fatal("process", err, shotText(j, "message"))
			}
		}
		if len(api.submissions[model]) != 1 {
			t.Fatal("duplicate submission")
		}
		body := api.submissions[model][0]
		if shotText(body, "voice") != "George" || model == falVoiceChange && shotText(body, "audio_url") != "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(wav) || model == falVoiceTTS && shotText(body, "text") != script {
			t.Fatal("wrong source")
		}
	}
	p, err = s.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	shot := list(p, "shots")[0]
	takes := list(p, "scene_audio_takes")
	if len(takes) != 3 || lockedPerformance(p, shot, timingForScene(p, shot)) != nil || shotText(takes[1], "parent") != original || shotText(takes[2], "source") != "Text to speech" || c.spent(pid) != .014 {
		t.Fatal("wrong voice imports or budget")
	}
	p, err = s.lockSceneAudio(pid, sid, shotText(takes[2], "id"), documentRevision(p))
	if err != nil || shotText(lockedPerformance(p, shot, timingForScene(p, shot)), "id") != shotText(takes[2], "id") {
		t.Fatal("lock", err)
	}
}

func TestFalVoiceMinuteReservations(t *testing.T) {
	for _, tc := range []struct{ seconds, want float64 }{
		{.01, .30}, {6.20, .30}, {59.999, .30}, {60, .30}, {60.001, .60}, {300, 1.50},
	} {
		q := ProjectDocument{"model": rawValue(falVoiceChange), "duration": rawValue(tc.seconds), "rate": rawValue(ProjectDocument{"unit_price": rawValue(.30)})}
		if got := voiceReservation(q); got != tc.want {
			t.Errorf("%g seconds: got $%g, want $%g", tc.seconds, got, tc.want)
		}
	}
}

func TestFalVoiceAllowanceBeforeDispatch(t *testing.T) {
	s := testStore(t)
	p := sceneAudioFixture(t, s)
	pid, shot := shotText(p, "id"), list(p, "shots")[0]
	c, err := s.Cloud()
	if err != nil {
		t.Fatal(err)
	}
	api := useVoiceTestAPI(t, c)
	// A legacy request is in flight with a prorated reservation and no receipt.
	if err := c.load(); err != nil {
		t.Fatal(err)
	}
	legacy := ProjectDocument{"model": rawValue(falVoiceChange), "project_id": p["id"], "status": rawValue("pending"), "duration": rawValue(6.2), "reserved_usd": rawValue(.031), "rate": rawValue(ProjectDocument{"unit_price": rawValue(.3)})}
	c.jobs["legacy"] = legacy
	q, err := c.prepareVoices(pid, shotText(shot, "id"), documentRevision(p), "", "George", "What did I get done? [dryly] I can be late for coffee now.")
	if err != nil || len(q) != 1 || number(q[0], "reserved_usd") != .0058 || c.spent(pid) != .30 {
		t.Fatal("mismatched TTS estimate or legacy reservation", err)
	}
	if err := c.Allowance(pid, .305799); err != nil {
		t.Fatal(err)
	}
	qid := shotText(q[0], "id")
	if _, err := c.Submit(qid, true); err == nil || !strings.Contains(err.Error(), "allowance") {
		t.Fatal("accepted a request one microdollar over budget", err)
	}
	if err := c.Allowance(pid, .3058); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Submit(qid, true); err != nil {
		t.Fatal("exactly funded pair", err)
	}
	legacy["actual_cost_usd"] = rawValue(.31) // Receipt arrives before the queued take goes to fal.
	job, err := c.Process(qid)
	if err == nil || shotText(job, "status") != "blocked" || len(api.submissions) != 0 || c.spent(pid) != .31 {
		t.Fatal("dispatch after allowance was exhausted", err, shotText(job, "status"), c.spent(pid))
	}
}

func TestFalVoiceLongRecordingTransfer(t *testing.T) {
	if _, err := exec.LookPath(videoTool("ffmpeg")); err != nil {
		t.Skip("requires FFmpeg")
	}
	s := testStore(t)
	c, err := s.Cloud()
	if err != nil {
		t.Fatal(err)
	}
	original := fixtureWAV(150)
	snapshot := "inputs/0123456789ab/0.wav"
	if err = s.writeAux("", "cloud/"+snapshot, original); err != nil {
		t.Fatal(err)
	}
	job := ProjectDocument{"model": rawValue(falVoiceChange), "voice": rawValue("George"), "refs": rawValue([]ProjectDocument{{"snapshot": rawValue(snapshot), "role": rawValue("dialogue"), "sha256": rawValue(fmt.Sprintf("%x", sha256.Sum256(original)))}})}
	body, err := c.body(job)
	if err != nil {
		t.Fatal(err)
	}
	encoded, ok := strings.CutPrefix(shotText(body, "audio_url"), "data:audio/mpeg;base64,")
	mp3, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(mp3) < 32 || !mediaSignature(".mp3", mp3[:32]) {
		t.Fatal("missing MP3 transfer copy", err)
	}
	saved, err := s.readAux("", "cloud/"+snapshot)
	if err != nil || !bytes.Equal(original, saved) {
		t.Fatal("original PCM changed during transfer")
	}
}
