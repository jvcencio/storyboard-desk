//go:build browser

package main

import (
	"reflect"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientTrialSongChanges(t *testing.T) {
	s := testStore(t)
	trial, p := songTrialFixture(t, s)
	id := shotText(p, "id")
	a, b := storeHashes(t, s.path), storeHashes(t, trial.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: trial, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "trial", "", "")+"#trial"), browserReady(),
		chromedp.Poll(`document.querySelectorAll('#trial a[href$="#song-cues"]').length===4`, nil))
	snap("trial-song")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate(`document.querySelector('#trial a[href$="#song-cues"]').parentElement.scrollIntoView({block:"center"})`, nil))
	snap("trial-song-mobile")
	res, e := chromedp.RunResponse(ctx, chromedp.Click("#trial a[href$='#song-cues']", chromedp.ByQuery))
	if e != nil || res == nil || res.Status != 200 {
		t.Fatal("cue link", res, e)
	}
	run(browserReady(), chromedp.Poll(`document.querySelector('#song-cues [name=label]').value==='First refrain'`, nil))
	if !reflect.DeepEqual(a, storeHashes(t, s.path)) || !reflect.DeepEqual(b, storeHashes(t, trial.path)) {
		t.Fatal("song comparison changed a file")
	}
}
