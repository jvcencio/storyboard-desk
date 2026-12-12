//go:build browser

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func TestWorkspaceGoClientWorkingWAV(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	dir := t.TempDir()
	song := filepath.Join(dir, "Crossing.mp3")
	if _, e = runMedia(10*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "aevalsrc=0.4*sin(440*2*PI*t)|0.2*sin(880*2*PI*t):s=48000:d=4", "-b:a", "128k", song); e != nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal(e)
		}
		t.Skip("needs FFmpeg MP3 encoder")
	}
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	var unexpected atomic.Bool
	chromedp.ListenTarget(ctx, func(event any) {
		if r, ok := event.(*network.EventRequestWillBeSent); ok {
			u := r.Request.URL
			if r.Request.Method != "GET" || (!strings.HasPrefix(u, origin+"/") && !strings.HasPrefix(u, "blob:"+origin+"/") && !strings.HasPrefix(u, "data:")) || strings.Contains(u, "Crossing.mp3") {
				unexpected.Store(true)
			}
		}
	})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	var wavName, csvName string
	run(chromedp.EmulateViewport(1410, 930), network.Enable(), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.mark=t=>{q("[data-timings]").value=t;q("[data-timings]").dispatchEvent(new Event("input",{bubbles:true}))}`),
		poll(`q("[data-working-audio]").hidden`), chromedp.SetUploadFiles("[data-track=A] input", []string{song}, chromedp.ByQuery),
		poll(`!q("[data-working-audio]").hidden`), click("[data-working-audio] summary"),
		js(`mark("0 | First light\n2 | The pass")`), click("[data-prepare-wav]"),
		poll(`!q("[data-working-wav]").hidden && !q("[data-working-csv]").hidden`),
		js(`window.wav=q("[data-working-wav]").href;window.sheet=q("[data-working-csv]").href;mark("0 | First light\n1.125 | Chorus\n3 | The pass")`),
		poll(`q("[data-working-wav]").href===window.wav && q("[data-working-csv]").href!==window.sheet && q("[data-working-cues]").textContent.includes("3 cues")`),
		chromedp.Evaluate(`q("[data-working-wav]").download`, &wavName), chromedp.Evaluate(`q("[data-working-csv]").download`, &csvName),
		js(`q(".audition-cues").scrollIntoView()`))
	snap("working-wav")
	run(click("[data-working-wav]"), click("[data-working-csv]"))
	read := func(name string) []byte {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			content, e := os.ReadFile(filepath.Join(dir, name))
			if e == nil && len(content) > 0 {
				return content
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("missing download", name)
		return nil
	}
	wav, csv := read(wavName), read(csvName)
	meta, e := probePCM(filepath.Join(dir, wavName))
	if e != nil || number(meta, "sample_rate") != 44100 || number(meta, "channels") != 2 || math.Abs(math.Round(44100*number(meta, "duration_seconds"))-4*44100) > 1 {
		t.Fatal(meta, e)
	}
	// Count rising crossings in the middle second. This checks real audio,
	// channel order and the 48 kHz to 44.1 kHz conversion.
	for ch, want := range []int{440, 880} {
		count := 0
		last := int16(0)
		for i := 44100; i < 88200; i++ {
			x := int16(binary.LittleEndian.Uint16(wav[44+4*i+ch*2:]))
			if x > 0 && last <= 0 {
				count++
			}
			last = x
		}
		if count < want-1 || count > want+1 {
			t.Fatalf("channel %d: %d crossings", ch, count)
		}
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(wav))
	sheet, e := audition.ReadSheet(string(csv), csvName, wavName, audition.Millis(number(meta, "duration_seconds")), 0, hash)
	if e != nil || !sheet.MatchedAudio || sheet.Count != 3 || !strings.Contains(sheet.Text, "1.125 | Chorus") {
		t.Fatal(sheet, e)
	}
	run(js(`mark("8 | Late")`), poll(`q("[data-working-csv]").hidden && q("[data-working-wav]").href===window.wav`),
		click("[data-track=A] [data-clear-track]"), poll(`q("[data-working-audio]").hidden&&!q("[data-working-wav]").hasAttribute("href")`))
	if unexpected.Load() || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("conversion changed a project or transferred audio")
	}
	other := testStore(t)
	other.lab = true
	board := createTestProject(t, other)
	saved, e := other.ImportMedia(shotText(board, "id"), "", "soundtrack", wavName, int64(len(wav)), bytes.NewReader(wav), documentRevision(board), "", "")
	if e != nil || shotText(object(saved, "soundtrack"), "sha256") != hash {
		t.Fatal("soundtrack import", e)
	}
	updated := storeHashes(t, other.path)
	resume, base := editorBrowser(t, &workspaceHandler{store: other, csrf: "trial"})
	if e = chromedp.Run(resume,
		chromedp.Navigate(base+pageURL(shotText(saved, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s)`), click(".audition-recordings summary"), click("[data-use-recording=A]"),
		poll(`!q("[data-cue-file]").disabled`), click(".cue-import summary"),
		chromedp.SetUploadFiles("[data-cue-file]", []string{filepath.Join(dir, csvName)}, chromedp.ByQuery),
		poll(`q("[data-import-status]").textContent.includes("Audio matches")`), click("[data-apply-cues]"),
		poll(`q("[data-cue-ms='1125']") && !q("[data-review-cues]").hidden`)); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(updated, storeHashes(t, other.path)) {
		t.Fatal("opening the sheet changed the saved WAV project")
	}
}
