//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientCueEditor(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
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
		if _, e := chromedp.RunResponse(ctx, click(sel)); e != nil {
			t.Fatal(e)
		}
		run(browserReady(), js(`window.q=s=>document.querySelector(s); window.song=q("#song-cues").parentElement.querySelector('audio')`))
	}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "music", "", "")+"#song-cues"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.song=q("#song-cues").parentElement.querySelector('audio')`),
		chromedp.SendKeys("#song-cues input[type=search]", "REFRAIN 3.125", chromedp.ByQuery),
		poll(`q("#song-cues [data-cue-browser] [role=status]").textContent==="1 of 3 cues"`),
		js(`(()=>{const b=q("#song-cues li:not([hidden]) button");b.click();b.click()})()`),
		poll(`song.paused && !q("#song-cues [data-playing]")`),
		click("#song-cues li:not([hidden]) button"), poll(`!song.paused && song.currentTime>=3.125 && song.currentTime<4.5`),
		click("#song-cues li:not([hidden]) button"), poll(`song.paused`))
	nav("#song-cues li:not([hidden]) a")
	run(poll(`q("#song-cues [name=label]").value==="First refrain" && song.duration===21`),
		js(`song.currentTime=4.625`), click("[data-use-time=start_seconds]"), js(`song.currentTime=5.125`), click("[data-use-time=end_seconds]"),
		poll(`q("#song-cues [name=start_seconds]").value==="4.625" && q("#song-cues [name=end_seconds]").value==="5.125"`),
		js(`q("#song-cues").scrollIntoView()`))
	snap("cue-editor")
	run(js(`window.draftStarts=[];window.rejected=0;
        window.addEventListener("unhandledrejection",()=>window.rejected++);
        song.addEventListener('playing',()=>draftStarts.push(song.currentTime));
		(()=>{const b=q('[data-listen-draft]');b.click();b.click();q('#song-cues li button').click();b.click()})()`),
		poll(`draftStarts.some(t=>t>=4.62 && t<5.125)`),
		poll(`song.paused && Math.abs(song.currentTime-5.125)<.01 && !rejected && !q("#song-cues [data-playing]")`))
	run(chromedp.EmulateViewport(390, 844), js(`q("#song-cues").scrollIntoView()`))
	snap("cue-editor-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("previewed cue wrote changes")
	}
	run(chromedp.EmulateViewport(1410, 930))
	nav("form[action='/edit-cue'] button[type=submit]")
	run(click("#song-cues li[data-at='4.625'] button"), poll(`!song.paused && song.currentTime>=4.625`), poll(`song.paused && Math.abs(song.currentTime-5.125)<.01`))
	got, e := s.Load(id)
	if e != nil || documentRevision(got) != documentRevision(p)+1 {
		t.Fatal("save cue", e)
	}
	nav("#song-cues li[data-at='4.625'] a")
	run(click("#song-cues details summary"))
	nav("#song-cues details button[type=submit]")
	run(poll(`!q("#song-cues li[data-at='4.625']")`))
	got, e = s.Load(id)
	if e != nil || len(list(got, "music_cues")) != 3 || documentRevision(got) != documentRevision(p)+2 {
		t.Fatal("remove cue", e)
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	before = storeHashes(t, s.path)
	readCtx, base := editorBrowser(t, &workspaceHandler{store: reader, csrf: "read"})
	if e := chromedp.Run(readCtx, chromedp.Navigate(base+pageURL(id, "music", "", "")), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.old=q(".recording-history details:nth-of-type(2)")`),
		poll(`old&&!q("form")&&!q("[data-cue-browser] a")`), click(".recording-history details:nth-of-type(2) summary"),
		click(".recording-history details:nth-of-type(2) li button"), poll(`old.querySelector("audio").currentTime>=6 && !old.querySelector("audio").paused`)); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("inspection wrote changes")
	}
}
