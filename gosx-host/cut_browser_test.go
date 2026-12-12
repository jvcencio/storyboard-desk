//go:build browser

package main

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestWorkspaceGoClientAdjustCut(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	p = versionFixture(t, s, p)
	p, e = s.MusicCue(id, documentRevision(p), "End of verse", 3, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	sid := shotText(list(p, "shots")[0], "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "cut"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	nav := func(sel string) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || r == nil || r.Status != 200 {
			t.Fatal(sel, r, e)
		}
		run(browserReady())
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "episode", sid, "")), browserReady())
	nav("#episode-010 a[href*='view=cut']")
	run(poll(`document.querySelector("#adjust-cut select").value==="4.500" && [...document.querySelectorAll(".cut-shot img")].every(i=>i.naturalWidth>0)`))
	snap("cut-picker")
	nav("#adjust-cut .cut-controls form:has(select) button")
	run(poll(`document.querySelector(".cut-preview").textContent.includes("End of verse")&& !document.querySelector("#adjust-cut input[type=number]")`))
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	run(chromedp.Evaluate(`window.q=s=>document.querySelector(s);window.player=q("[data-cut-player] audio");window.left=()=>q(".cut-shot").hasAttribute("aria-current");window.scrub=(time)=>{let s=q("[data-cut-player] input");s.value=time;s.dispatchEvent(new Event("input"))};q("#adjust-cut").scrollIntoView()`, nil),
		click("[data-cut-time='3.000']"), poll(`!player.paused && player.currentTime>1.5 && player.currentTime<3 && left()`),
		chromedp.Evaluate(`player.currentTime=3.250`, nil), poll(`!left()`),
		click("[data-cut-time='4.500']"), poll(`!player.paused && player.currentTime<3 && left()`),
		chromedp.Evaluate(`player.currentTime=3.250`, nil), poll(`q("[data-cut-player] input").valueAsNumber>3.2 && left()`),
		chromedp.Evaluate(`player.currentTime=5.940`, nil), poll(`player.paused && q("[data-cut-stop]").disabled && !left() && player.currentTime<6.4`),
		chromedp.Evaluate(`scrub(4.499)`, nil), poll(`left() && player.paused`),
		chromedp.Evaluate(`scrub(4.500)`, nil), poll(`!left() && player.paused`))
	snap("cut-preview")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#adjust-cut').scrollIntoView()", nil))
	snap("cut-preview-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview wrote data")
	}
	nav("form[action='/adjust-cut'] button")
	run(poll(`document.querySelector(".take-undo").textContent.includes("Cut saved at 4.50 s")`))
	nav("form[action='/undo-cut'] button")
	got, e := s.Load(id)
	if e != nil || !reflect.DeepEqual(p["shots"], got["shots"]) || documentRevision(got) != documentRevision(p)+2 {
		t.Fatal("failed to restore cut", e)
	}
}

func TestWorkspaceGoClientAdjustCutSilent(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	pid, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	start := origin + pageURL(pid, "cut", sid, "") + "&revision=" + strconv.Itoa(documentRevision(p)) + "&at=4#adjust-cut"
	if e = chromedp.Run(ctx, chromedp.Navigate(start), browserReady(), chromedp.Click("[data-cut-time='3.000']", chromedp.ByQuery),
		chromedp.Poll(`!document.querySelector("[data-cut-player] audio")&&document.querySelector(".cut-shot:last-child").hasAttribute("aria-current")`, nil, chromedp.WithPollingTimeout(5*time.Second)),
		chromedp.KeyEvent(kb.Escape), chromedp.Poll(`document.querySelector("[data-cut-stop]").disabled`, nil)); e != nil {
		t.Fatal(e)
	}
}
