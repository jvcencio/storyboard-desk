//go:build browser

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientCaptionDraft(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	dir := t.TempDir()
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.change=(s,v)=>{q(s).value=v;q(s).dispatchEvent(new Event("change",{bubbles:true}))}`),
		click("[data-example-pair]"), poll(`!q("[data-track=B] [data-listen]").disabled`), click("[data-track=B] [data-listen]"),
		js(`change("[data-offset]","1.5")`), click("[data-caption-draft] summary"), click("[data-caption-preview]"),
		poll(`q("[data-caption-status]").textContent.includes("4 of 5 cues") && q("[data-caption-lines]").textContent.includes("00:00:06,000") && q("[data-caption-vtt]").hasAttribute("href")`),
		js(`q(".audition-cues").scrollIntoView()`))
	snap("caption-draft")
	run(click("[data-caption-srt]"), click("[data-caption-vtt]"),
		js(`change("[data-caption-source]","song")`), poll(`!q("[data-caption-srt]").hasAttribute("href") && q("[data-caption-lines]").hidden`),
		js(`change("[data-caption-hold]","2000")`), click("[data-caption-preview]"),
		poll(`q("[data-caption-status]").textContent.includes("5 of 5 cues") && q("[data-caption-lines]").textContent.includes("00:00:07,500 --> 00:00:09,500")`))
	run(chromedp.EmulateViewport(390, 844), js(`q("[data-caption-draft]").scrollIntoView({block:"center"})`))
	snap("caption-mobile")
	run(click("[data-track=A] [data-listen]"), poll(`!q("[data-caption-srt]").hasAttribute("href") && !q("[data-caption-vtt]").hasAttribute("href")`),
		click("[data-caption-preview]"), poll(`q("[data-caption-srt]").download.includes("-A-song.")`),
		js(`q("[data-timings]").value="invalid";q("[data-timings]").dispatchEvent(new Event("input"))`),
		poll(`q("[data-caption-preview]").disabled && !q("[data-caption-srt]").hasAttribute("href")`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("caption preview or download changed the board")
	}
	// Verify that both downloads can be used directly as release files on an independent test project.
	releases := testStore(t)
	delivery := createTestProject(t, releases)
	for _, ext := range []string{"srt", "vtt"} {
		name := "captions-B-picture." + ext
		var raw []byte
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			raw, e = os.ReadFile(filepath.Join(dir, name))
			if e == nil && len(raw) > 0 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if e != nil || strings.Count(string(raw), "-->") != 4 || strings.Contains(string(raw), "Intro") || !strings.Contains(string(raw), "Chorus") {
			t.Fatalf("%s %v %.160s", name, e, raw)
		}
		delivery, e = releases.importReleaseFile(shotText(delivery, "id"), documentRevision(delivery), "Captions", name, int64(len(raw)), bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
	}
}
