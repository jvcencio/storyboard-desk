//go:build browser

package main

import (
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSpace(t *testing.T) {
	s := testStore(t)
	s.lab = true
	id := spaceFixture(t, s)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader})
	snap := labScreens(t, ctx, true)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+"/?view=overview&show=audio"), browserReady(),
		chromedp.Click(".space-link a", chromedp.ByQuery), chromedp.WaitVisible("#workspace-space", chromedp.ByQuery), browserReady(),
		chromedp.Poll(`document.querySelectorAll(".space-row").length===2 && document.querySelector(".space-row").id==="space-`+id+`" && document.querySelector(".space-totals").textContent.includes("4.0 MiB")`, nil),
		chromedp.Evaluate("document.querySelector('#workspace-space').scrollIntoView()", nil))
	snap("workspace-space")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#workspace-space').scrollIntoView()", nil))
	snap("workspace-space-mobile")
	run(chromedp.Click("#workspace-space .readiness-head a:last-child", chromedp.ByQuery), chromedp.WaitVisible(".space-link", chromedp.ByQuery), browserReady(),
		chromedp.Poll(`new URL(location.href).searchParams.get("show")==="audio"&&!document.querySelector(".space-row")`, nil))
}
