//go:build browser

package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSampleShortcuts(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "demo"}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, h)
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	board := func() { run(chromedp.Navigate(origin+pageURL(id, "board", "", "")), browserReady()) }
	open := func(pattern string) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, chromedp.Click(".sample-shortcuts a[href*='"+pattern+"']", chromedp.ByQuery))
		if e != nil || r == nil || r.Status != 200 {
			t.Fatal(pattern, e, r)
		}
		run(browserReady())
	}
	run(chromedp.EmulateViewport(1410, 930))
	board()
	run(poll(`document.querySelectorAll(".sample-shortcuts a").length===4 && Array.from(document.querySelectorAll(".shot-card img")).some(el=>el.naturalWidth>0)`))
	snap("sample-board")
	open("example=songs")
	run(poll(`document.querySelector("#cue-comparison").open && document.querySelector("[data-anchor-cue]").selectedIndex===1 && document.querySelector("[data-alignment-preview]").textContent.includes("1.500 s in B") && Array.from(document.querySelectorAll("audio")).every(el=>el.paused)`),
		chromedp.Evaluate(`document.querySelector("#cue-comparison").scrollIntoView()`, nil))
	snap("sample-songs")
	run(chromedp.Click("[data-align-takes]", chromedp.ByQuery), chromedp.Click(".sample-song-help a", chromedp.ByQuery),
		poll(`location.hash==="#example-player" && document.querySelector("[data-song-shot]").selectedIndex===2 && !document.querySelector("[data-hear-both]").disabled`))
	board()
	open("example=tempo")
	run(poll(`document.querySelector("#song-tempo").open && document.querySelector("#tempo-brief").value.includes("80 BPM") && !document.querySelector("[data-track=A] audio[src]")`))
	board()
	open("pair=")
	run(chromedp.WaitVisible("#compare-takes [data-still-mode=split]", chromedp.ByQuery))
	run(chromedp.EmulateViewport(390, 844))
	board()
	snap("sample-board-mobile")
	open("show=missing")
	run(poll(`location.hash==="#readiness" && document.querySelector(".readiness-counts [aria-current]")?.textContent.includes("Missing clips")`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("shortcuts saved changes")
	}
	other, e := s.Create("Crossing at Dawn", "Same name", "16:9")
	if e != nil {
		t.Fatal(e)
	}
	if body := labPage(t, h, pageURL(shotText(other, "id"), "audition", "", "")+"&example=songs", 200); strings.Contains(body, `data-example-start="songs"`) {
		t.Fatal("sample loaded on a different board")
	}
}
