//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientGapPlan(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := gapFixture(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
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
	nav := func(sel string) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, click(sel))
		if e != nil || r == nil || r.Status != 200 {
			t.Fatalf("navigate %s %v %v", sel, r, e)
		}
		run(browserReady(), js(`window.q=s=>document.querySelector(s);window.song=q("#gap-plan audio")`))
	}
	top := js(`q("#gap-plan").scrollIntoView()`)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "readiness", "", "")+"#song-coverage"), browserReady())
	nav("#song-coverage .song-interval a")
	run(browserText("#gap-plan h2", "Choose section starts"), click(".gap-options input[value='19125']"), top)
	snap("gap-cues")
	nav("#gap-plan form button")
	run(browserText("#gap-plan h2", "Preview 2 new sections"), poll(`q("[name=label1]").value==="Last chord 2"`), click("#gap-plan .cue-browser li:first-child button"),
		poll(`song.currentTime>=18 && !song.paused`), poll(`song.paused && Math.abs(song.currentTime-19.125)<.02`),
		chromedp.Clear("[name=label1]", chromedp.ByQuery), chromedp.SendKeys("[name=label1]", "The river fades", chromedp.ByQuery), top)
	run(poll(`q("#gap-plan li:last-child button span").textContent==="The river fades"`))
	snap("gap-plan")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("gap-plan-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview wrote to storage")
	}
	nav("#gap-plan form[action='/plan-sections'] button")
	run(browserText(".song-schedule>strong", "21.00 s of 21.00 s assigned to sections"))
	after, e := s.Load(id)
	if e != nil || documentRevision(after) != documentRevision(p)+1 || shotText(list(after, "music_sections")[6], "label") != "The river fades" {
		t.Fatal("preview was not honored", e)
	}
	nav("form[action='/section-undo'] button")
	run(browserText(".song-schedule>strong", "18.00 s of 21.00 s assigned to sections"))
	after, e = s.Load(id)
	if e != nil || !reflect.DeepEqual(list(p, "music_sections"), list(after, "music_sections")) {
		t.Fatal("failed to undo the section plan", e)
	}
}
