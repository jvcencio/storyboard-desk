//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientShotRehearsal(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, true)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`JSON.stringify({status:q("[data-rehearsal-status]").textContent,starts,at:player.currentTime,caption:q("[data-current-cue]").textContent,shot:q("[data-song-shot]").value})`, &state))
			t.Fatal(e, state)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(7*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.player=q("[data-rehearsal-player]");window.main=()=>q("[data-transport] audio:not([hidden])");
        window.starts=[];window.rejected=0;window.addEventListener("unhandledrejection",()=>window.rejected++);
        player.addEventListener("playing",()=>starts.push(player.currentTime));
        window.change=(s,v)=>{q(s).value=v;q(s).dispatchEvent(new Event("change",{bubbles:true}))}`),
		poll(`q("[data-hear-both]").disabled && q("[data-loop-shot]").disabled && !player.src`),
		click("[data-example-pair]"), poll(`!q("[data-hear-both]").disabled`),
		click("[data-track=B] [data-listen]"), js(`change("[data-offset]","1.5");main().currentTime=8.125`),
		poll(`!main().seeking && q("[data-song-shot]").selectedIndex===2`),
		click("[data-song-draft] summary"), click("[data-plan-shots]"),
		js(`window.draft=q("[data-song-draft] [name=template]").value;window.sheet=q("[data-cue-sheet]").href;window.raw=q("[data-timings]").value`),
		click("[data-song-draft] summary"), click("[data-hear-both]"),
		poll(`q("[data-running=A]") && q("[data-playing-take]").textContent==="Playing A" && player.currentTime>6 && player.currentTime<8 && q("[data-current-cue]").textContent==="Chorus" && main().paused && main().currentTime===8.125`),
		js(`q("#audition").scrollIntoView()`))
	snap("audition-repeat")
	run(poll(`q("[data-running=B]") && q("[data-playing-take]").textContent==="Playing B" && player.currentTime>7.5 && player.currentTime<10.5 && q("[data-current-cue]").textContent==="Chorus"`),
		poll(`!q("[data-running]") && q("[data-playing-take]").hidden && player.paused && !player.src && starts.length===2 && Math.abs(starts[0]-6)<.15 && Math.abs(starts[1]-7.5)<.15`),
		poll(`main().currentTime===8.125 && q("[data-track=B] [aria-pressed=true]") && draft && q("[data-song-draft] [name=template]").value===draft && sheet && q("[data-cue-sheet]").href===sheet && q("[data-timings]").value===raw`))
	run(chromedp.EmulateViewport(390, 844), js(`change("[data-song-shot]","0");if(q("[data-motion-toggle]"))q("[data-motion-toggle]").click()`),
		click("[data-loop-shot]"), poll(`q("[data-running=B]") && player.currentTime>=1.5 && (!q("[data-song-video]")||!q("[data-song-video]").paused)`),
		js(`q(".audition-screen").scrollIntoView()`))
	snap("audition-repeat-mobile")
	run(poll(`q("[data-rehearsal-status]").textContent.includes("Loop 2") && player.currentTime<3 && player.currentTime>1.5`),
		click("[data-loop-shot]"), poll(`!player.src && main().paused && main().currentTime===1.5`),
		js(`change("[data-offset]","2.5");change("[data-song-shot]","5")`),
		poll(`q("[data-hear-both]").disabled && q("[data-loop-shot]").disabled`),
		click("[data-track=A] [data-listen]"), poll(`q("[data-hear-both]").disabled && !q("[data-loop-shot]").disabled`),
		click("[data-loop-shot]"), click("[data-track=A] [data-clear-track]"),
		poll(`!player.src && player.paused && main().paused && q("[data-hear-both]").disabled && !rejected`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("audition changed saved files")
	}
}
