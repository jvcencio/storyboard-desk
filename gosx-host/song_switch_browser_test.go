//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSongSwitch(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "switch"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	nav := func(sel string) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || r == nil || r.Status != 200 {
			t.Fatal(sel, e, r)
		}
		run(browserReady())
	}
	top := chromedp.Evaluate(`document.querySelector("#song-switch").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "music", "", "")+"#recordings"), browserReady(),
		chromedp.Click("#recordings summary", chromedp.ByQuery))
	nav("#recordings a[href*='switch=']")
	run(chromedp.Poll(`document.querySelectorAll("#song-switch audio").length===2 && document.querySelector(".song-switch-cards article:last-child").textContent.includes("Picture and song end together")`, nil, chromedp.WithPollingTimeout(4*time.Second)), top)
	run(chromedp.Poll(`Array.from(document.querySelectorAll("#song-switch audio")).every(el=>el.readyState>=1)`, nil, chromedp.WithPollingTimeout(4*time.Second)))
	snap("switch-song")
	run(chromedp.Evaluate(`window.tracks=document.querySelectorAll("#song-switch audio"); tracks[0].muted=tracks[1].muted=true;tracks[0].play();void 0`, nil),
		chromedp.Poll(`!tracks[0].paused`, nil, chromedp.WithPollingTimeout(4*time.Second)),
		chromedp.Evaluate(`tracks[1].play();void 0`, nil),
		chromedp.Poll(`tracks[0].paused && !tracks[1].paused`, nil, chromedp.WithPollingTimeout(4*time.Second)),
		chromedp.Evaluate(`tracks[1].pause()`, nil))
	run(chromedp.EmulateViewport(390, 844), top)
	snap("switch-song-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview wrote to disk")
	}
	nav("#song-switch button")
	run(browserText("#music-editor h3", "Dawn first.wav"))
	nav("form[action='/undo-song'] button")
	run(browserText("#music-editor h3", "Dawn final.wav"))
	after, e := s.Load(id)
	if e != nil || documentRevision(after) != documentRevision(p)+2 {
		t.Fatal(e)
	}
}
