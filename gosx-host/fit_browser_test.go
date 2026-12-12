//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSongFit(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(script string) chromedp.Action { return chromedp.Evaluate(script, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(6*time.Second))
	}
	url := origin + pageURL(shotText(p, "id"), "audition", "", "")
	run(chromedp.EmulateViewport(1410, 940), chromedp.Navigate(url), browserReady(),
		click("#song-fit > summary"), js(`document.getElementById("song-fit").scrollIntoView()`))
	snap("fit-panel")
	run(chromedp.EmulateViewport(390, 844), js(`document.getElementById("song-fit").scrollIntoView()`))
	snap("fit-panel-mobile")
	submit := func(selector string) {
		t.Helper()
		resp, err := chromedp.RunResponse(ctx, click(selector))
		if err != nil || resp == nil || resp.Status != 200 {
			t.Fatalf("report response %v %v", resp, err)
		}
		run(poll(`location.pathname==='/song-fit'&&document.querySelector('#best .score')?.innerText.includes('4 / 4') && !document.querySelector('#fixed').offsetWidth`))
	}
	run(chromedp.EmulateViewport(1410, 940), js(`document.querySelector('#song-fit [name=demo]').form.target='_self'`))
	submit("#song-fit form:has([name=demo]) button")
	snap("fit-report")
	run(click("label[for=lock]"), click("#fixed details summary"),
		poll(`document.querySelector('#fixed details[open] tbody').rows.length===4 && !document.querySelector('#best').offsetWidth`),
		chromedp.EmulateViewport(390, 844))
	snap("fit-mobile")
	run(chromedp.EmulateViewport(1410, 940), chromedp.Navigate(url), browserReady(),
		click("[data-example-pair]"), click("[data-session] > summary"),
		poll(`document.querySelector('[data-live-fit] [name=timings]').value.includes('storyboard-audition-v1')`),
		js(`document.querySelector('[data-live-fit] form').target='_self'`))
	submit("[data-live-fit] button.primary")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("timing report changed project files")
	}
}
