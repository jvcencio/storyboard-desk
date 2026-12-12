//go:build browser

package main

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientLab(t *testing.T) {
	store := testStore(t)
	store.lab = true
	store.settings = &AppSettings{DataDir: store.path}
	p, e := seedLab(store, true)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, store.path)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: store, csrf: "lab-test"})
	dir := "../build/verification/lab"
	if e = os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	snap := func(name string) {
		t.Helper()
		var screenshot []byte
		var overflow bool
		run(chromedp.Evaluate("document.documentElement.scrollWidth > innerWidth+1", &overflow), chromedp.CaptureScreenshot(&screenshot))
		if err := os.WriteFile(filepath.Join(dir, name+".png"), screenshot, 0644); err != nil {
			t.Fatal(err)
		}
		if overflow {
			t.Errorf("%s has horizontal overflow", name)
		}
	}
	nav := func(view, fragment string) chromedp.Action {
		return chromedp.Navigate(origin + pageURL(id, view, sid, "") + fragment)
	}
	run(chromedp.EmulateViewport(1400, 960), nav("readiness", ""), browserReady(), chromedp.WaitVisible(".readiness-counts", chromedp.ByQuery))
	snap("readiness")
	run(chromedp.Click("#file-checks summary", chromedp.ByQuery), chromedp.WaitVisible(".file-actions", chromedp.ByQuery))
	run(chromedp.Click("#file-checks a[href*='check=hashes']", chromedp.ByQuery), chromedp.WaitVisible("#file-checks[open] > p:not(.fine)", chromedp.ByQuery), browserReady())
	var report string
	run(chromedp.Text("#file-checks", &report, chromedp.ByQuery))
	if !strings.Contains(report, "0 issues") || !strings.Contains(report, "matched the saved SHA-256 checksums") {
		t.Fatalf("file report %s", report)
	}
	snap("verified-files")
	run(chromedp.Click(".readiness-counts a:nth-child(3)", chromedp.ByQuery), chromedp.WaitVisible(".readiness-count:nth-child(3)[aria-current]", chromedp.ByQuery), browserReady())
	var missing int
	run(chromedp.Evaluate("document.querySelectorAll('.readiness-shot:not(.readiness-legend)').length", &missing))
	if missing < 4 || missing > 6 {
		t.Fatalf("missing clip filter: %d", missing)
	}
	run(nav("library", "#takes"), browserReady(), chromedp.WaitVisible(".take-card", chromedp.ByQuery))
	snap("library")
	run(chromedp.Click(".library-count a[href*='layout=sheet']", chromedp.ByQuery), chromedp.WaitVisible(".open-take", chromedp.ByQuery), browserReady())
	snap("contact-sheet")
	run(chromedp.Click(".sheet-take:nth-child(2) .open-take", chromedp.ByQuery), chromedp.WaitVisible(".take-card:target", chromedp.ByQuery), browserReady())
	run(chromedp.Click(".take-card:first-child>a.button", chromedp.ByQuery), chromedp.WaitVisible("a[href*='pair=']", chromedp.ByQuery), browserReady(), chromedp.Click(".take-card:nth-child(2)>a.button", chromedp.ByQuery), chromedp.WaitVisible("figure.take-card", chromedp.ByQuery), browserReady())
	snap("comparison")
	shots := list(p, "shots")
	key := func(s ProjectDocument) string { return shotText(s, "id") + ":" + shotText(s, "selected_clip") }
	if selectedAsset(shots[0], "clip") != nil && selectedAsset(shots[1], "clip") != nil {
		run(nav("library", "#takes"), browserReady(), chromedp.Click(".take-usage summary", chromedp.ByQuery), chromedp.WaitVisible(".take-usage[open] .ready-link", chromedp.ByQuery))
		run(chromedp.Click(".take-usage[open] a", chromedp.ByQuery), chromedp.WaitVisible("article.take-card:target video", chromedp.ByQuery), browserReady())
		pair := url.Values{"pin": {key(shots[0])}, "pair": {key(shots[1])}}.Encode()
		run(nav("library", "&"+pair+"#takes"), browserReady(), chromedp.WaitVisible("[data-pair-play]:enabled", chromedp.ByQuery),
			chromedp.Click("[data-pair-play]", chromedp.ByQuery), chromedp.WaitVisible("[data-pair-play][aria-pressed=true]", chromedp.ByQuery),
			chromedp.Poll("document.querySelector('[data-pair-time]').valueAsNumber > .1", nil), chromedp.Click("[data-pair-play]", chromedp.ByQuery),
			chromedp.WaitVisible("[data-pair-play][aria-pressed=false]", chromedp.ByQuery), chromedp.Evaluate("(()=>{const s=document.querySelector('[data-pair-time]');s.value='1.2';s.dispatchEvent(new Event('input'))})()", nil),
			chromedp.Poll("Array.from(document.querySelectorAll('figure video')).every(v=>v.paused&&!v.seeking&&Math.abs(v.currentTime-1.2)<.04)", nil))
		snap("linked-playback")
		run(chromedp.Click("[data-pair-reset]", chromedp.ByQuery), chromedp.Poll("Array.from(document.querySelectorAll('figure video')).every(v=>v.currentTime<.02)", nil),
			chromedp.Click("[data-pair-play]", chromedp.ByQuery), chromedp.Poll("document.querySelector('[data-pair-play]').getAttribute('aria-pressed')==='false' && document.querySelector('[data-pair-time]').valueAsNumber>=1.98", nil))
		var clock string
		run(chromedp.Text("[data-pair-clock]", &clock, chromedp.ByQuery))
		if !strings.HasPrefix(clock, "2.00 / 2.00") {
			t.Fatalf("wrong common range %q", clock)
		}
	} else if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
		t.Fatal("lab comparison requires two generated clips")
	}
	run(chromedp.EmulateViewport(390, 844), nav("readiness", "#readiness"), browserReady(), chromedp.WaitVisible(".readiness-count", chromedp.ByQuery))
	snap("readiness-mobile")
	run(nav("library", "#takes"), browserReady(), chromedp.WaitVisible(".take-card", chromedp.ByQuery))
	snap("library-mobile")
	run(chromedp.EmulateViewport(1400, 960), nav("direction", ""), browserReady(), chromedp.SendKeys("textarea[name=look]", "Evening light", chromedp.ByQuery), chromedp.Click("button[formaction='/preview/project']", chromedp.ByQuery), chromedp.WaitVisible("section.impact", chromedp.ByQuery), browserReady(), browserText("#save-status", "Unsaved changes"))
	snap("preview")
	var look string
	run(chromedp.Value("textarea[name=look]", &look, chromedp.ByQuery))
	if look != "Evening light" {
		t.Fatalf("draft lost: %q", look)
	}
	if !reflect.DeepEqual(before, storeHashes(t, store.path)) {
		t.Fatal("preview or navigation modified the workspace")
	}
}
