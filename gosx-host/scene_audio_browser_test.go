//go:build browser

package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceSceneAudioBeforePicture(t *testing.T) {
	store := testStore(t)
	project := sceneAudioFixture(t, store)
	pid := shotText(project, "id")
	shots := list(project, "shots")
	sid := shotText(shots[0], "id")
	clip := fixtureWAV(4)
	path := filepath.Join(t.TempDir(), "scene rehearsal.wav")
	if err := os.WriteFile(path, clip, 0600); err != nil {
		t.Fatal(err)
	}
	h := &workspaceHandler{store: store, csrf: "browser-token"}
	ctx, origin := editorBrowser(t, h)
	var heard bool
	run := func(step string, actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	run("open scene", chromedp.Navigate(origin+pageURL(pid, "scene-audio", sid, "")), browserReady())
	run("import WAV", chromedp.SetUploadFiles(`form[action="/upload"] input[type="file"]`, []string{path}, chromedp.ByQuery),
		chromedp.Click(`form[action="/upload"] button`, chromedp.ByQuery),
		chromedp.WaitVisible(`form[action="/scene-audio-lock"] button`, chromedp.ByQuery), browserReady())
	run("lock and verify", chromedp.Click(`form[action="/scene-audio-lock"] button`, chromedp.ByQuery),
		browserText(`form[action="/scene-audio-lock"] button`, "Unlock performance"), browserReady())
	if preview := os.Getenv("STORYBOARD_SCENE_AUDIO_SCREENSHOT"); preview != "" {
		var image []byte
		run("inspect scene", chromedp.Screenshot(`form[action="/scene-audio-cuts"]`, &image, chromedp.ByQuery))
		if err := os.WriteFile(preview, image, 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("open review", chromedp.Click(`nav a[href*="view=review"]`, chromedp.ByQuery),
		chromedp.WaitVisible(`[data-review-play]`, chromedp.ByQuery), browserReady())
	run("hear both shots", chromedp.Click(`[data-review-play]`, chromedp.ByQuery),
		chromedp.Poll(`document.querySelector('[data-review-audio]').currentTime > 2.2 && !document.querySelectorAll('[data-review-shot]')[1].hidden`, &heard),
		chromedp.Click(`[data-review-play]`, chromedp.ByQuery), chromedp.Poll(`document.querySelector('[data-review-audio]').paused`, nil))
	if !heard {
		t.Fatal("no audio after first cut")
	}
	p, err := store.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	take := lockedPerformance(p, shots[0], timingForScene(p, shots[0]))
	f, err := store.OpenMedia(pid, shotText(take, "path"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	saved, err := os.ReadFile(f.Name())
	if err != nil || !bytes.Equal(saved, clip) {
		t.Fatal("source changed during audition")
	}
}

func TestSceneRecordCompareAndLock(t *testing.T) { testRecordCompareAndLock(t, false) }

func TestSceneRecordGenerateAndLock(t *testing.T) { testRecordCompareAndLock(t, true) }

func testRecordCompareAndLock(t *testing.T, viaFal bool) {
	store := testStore(t)
	p := sceneAudioFixture(t, store)
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	if viaFal {
		c, err := store.Cloud()
		if err != nil {
			t.Fatal(err)
		}
		api := useVoiceTestAPI(t, c)
		api.pendingChecks[falVoiceChange] = 1
	}
	h := &workspaceHandler{store: store, csrf: "recorder-test"}
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/upload" && uploads.Add(1) == 1 {
			http.Error(w, "Test interrupted save", 503)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	ctx := editorBrowserContext(t, chromedp.Flag("use-fake-device-for-media-stream", true), chromedp.Flag("use-fake-ui-for-media-stream", true))
	run := func(label string, actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	click := func(selector string) chromedp.Action { return chromedp.Click(selector, chromedp.ByQuery) }
	fixture := filepath.Join(t.TempDir(), "voice")
	run("open", chromedp.Navigate(server.URL+pageURL(pid, "scene-audio", sid, "")), browserReady())
	run("deny once", chromedp.Evaluate(`window.micCalls = 0; const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices); navigator.mediaDevices.getUserMedia = async constraints => {
		if (++window.micCalls === 1) throw new DOMException("Denied", "NotAllowedError");
		return window.micStream = await capture(constraints);
	}`, nil), click("[data-record-start]"), browserText("[data-record-status]", "Could not open the microphone. Check the input and microphone permission, then try again."))
	run("record", chromedp.SendKeys("[data-record-name]", "Quiet delivery", chromedp.ByQuery), click("[data-record-start]"), browserText("[data-record-status]", "Recording your delivery…"),
		browserText("[data-record-clock]", "0:05"), click("[data-record-stop]"),
		chromedp.WaitVisible("[data-record-preview]", chromedp.ByQuery), chromedp.Poll(`window.micStream.getTracks().every(t => t.readyState === 'ended')`, nil),
		chromedp.Evaluate(`document.querySelector('[data-record-preview]').play()`, nil),
		chromedp.Poll(`document.querySelector('[data-record-preview]').currentTime > 0.1`, nil))
	run("keep failed save playable", click("[data-record-save]"), browserText("[data-record-status]", "Could not save this take. Test interrupted save"),
		chromedp.Poll(`document.querySelector('[data-record-copy]').href.startsWith('blob:')`, nil))
	run("retry save", click("[data-record-save]"), chromedp.WaitVisible("[data-performance]", chromedp.ByQuery), browserReady())
	p, err := store.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	takes := list(p, "scene_audio_takes")
	if len(takes) != 1 || number(takes[0], "duration_seconds") < 4 || !strings.HasPrefix(shotText(takes[0], "original_name"), "Quiet delivery.") || len(shotText(takes[0], "capture_id")) != 36 {
		t.Fatalf("bad microphone take: %v", takes)
	}
	original := shotText(takes[0], "id")
	if viaFal {
		run("mark the comparison cue", chromedp.SetValue("[data-audition-cue]", "1.25", chromedp.ByQuery))
		run("price both performances", chromedp.SetValue(`[name="script"]`, "[whispers] Leaving?", chromedp.ByQuery), click(`form[action="/scene-voice-price"] button`), chromedp.WaitVisible(`[data-voice-estimate]`, chromedp.ByQuery), browserReady(), chromedp.Poll(`document.querySelectorAll('[data-voice-estimate]').length === 2`, nil))
		changeButton := fmt.Sprintf(`[data-voice-estimate="%s"] button`, falVoiceChange)
		ttsButton := fmt.Sprintf(`[data-voice-estimate="%s"] button`, falVoiceTTS)
		setBudget := func(amount string) {
			t.Helper()
			run("set allowance to "+amount, click("#scene-voice details summary"), chromedp.SetValue(`form[action="/cloud-allowance"] [name="allowance"]`, amount, chromedp.ByQuery), click(`form[action="/cloud-allowance"] button`), browserReady())
		}
		setBudget("0.04")
		run("only TTS fits four cents", chromedp.WaitVisible(ttsButton, chromedp.ByQuery), chromedp.WaitNotPresent(changeButton, chromedp.ByQuery),
			chromedp.Poll(`document.querySelector('#scene-voice').innerText.includes('The pair exceeds the available allowance by $0.2619')`, nil))
		setBudget("0.50")
		run("budget covers both estimates", chromedp.WaitVisible(changeButton, chromedp.ByQuery))
		for i, model := range []string{falVoiceChange, falVoiceTTS} {
			run("generate "+model, click(fmt.Sprintf(`[data-voice-estimate="%s"] button`, model)))
			if model == falVoiceChange {
				run("check the queued transformation", chromedp.WaitVisible(`form[action="/cloud-resume"] button`, chromedp.ByQuery), browserReady(), click(`form[action="/cloud-resume"] button`))
			}
			run("audition imported "+model, chromedp.WaitVisible(fmt.Sprintf("[data-performance]:nth-child(%d)", i+2), chromedp.ByQuery), browserReady())
		}
	} else {
		for i, source := range []string{"Transformed recording", "Text to speech"} {
			path := fixture + strconv.Itoa(i) + ".wav"
			if err := os.WriteFile(path, fixtureWAV(6+i), 0600); err != nil {
				t.Fatal(err)
			}
			run("choose source", chromedp.SetValue(`select[name="source"]`, source, chromedp.ByQuery))
			if i == 0 {
				run("link original", chromedp.SetValue(`select[name="parent"]`, original, chromedp.ByQuery))
			}
			run("import "+source, chromedp.SetUploadFiles(`form[action="/upload"] input[type="file"]`, []string{path}, chromedp.ByQuery), click(`form[action="/upload"] button`), chromedp.WaitVisible(fmt.Sprintf("[data-performance]:nth-child(%d)", i+2), chromedp.ByQuery), browserReady())
		}
	}
	if viaFal {
		run("retain cue across both generations", chromedp.Poll(`document.querySelector("[data-audition-cue]").value === "1.25"`, nil))
	} else {
		run("choose one line", chromedp.SetValue("[data-audition-cue]", "1.25", chromedp.ByQuery))
	}
	for i := 1; i <= 3; i++ {
		selector := fmt.Sprintf("[data-performance]:nth-child(%d)", i)
		run("match cue", click(selector+" [data-audition]"), chromedp.Poll(fmt.Sprintf(`(() => {
			const players = [...document.querySelectorAll('[data-performance] audio')], current = players[%d];
			return !current.paused && current.currentTime >= 1.25 && current.currentTime < 2.1 && players.filter(p => !p.paused).length === 1;
		})()`, i-1), nil))
	}
	run("lock transformed take", click(`[data-performance]:nth-child(2) form[action="/scene-audio-lock"] button`),
		browserText(`[data-performance]:nth-child(2) form button`, "Unlock performance"), browserReady())
	p, err = store.Load(pid)
	if err != nil {
		t.Fatal(err)
	}
	shot := list(p, "shots")[0]
	locked := lockedPerformance(p, shot, timingForScene(p, shot))
	if len(list(p, "scene_audio_takes")) != 3 || shotText(locked, "source") != "Transformed recording" || shotText(locked, "parent") != original {
		t.Fatalf("wrong master or lineage: %v", locked)
	}
	run("check master over picture", click(`nav a[href*="view=review"]`), browserReady(), chromedp.Poll(fmt.Sprintf(`document.querySelector('[data-review-audio]').currentSrc.endsWith(%q) || document.querySelector('[data-review-audio]').src.endsWith(%q)`, shotText(locked, "path"), shotText(locked, "path")), nil))
}
