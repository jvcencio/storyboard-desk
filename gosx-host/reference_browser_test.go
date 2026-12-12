//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientReferences(t *testing.T) {
	s := testStore(t)
	p := referenceFixture(t, s)
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: r})
	snap := labScreens(t, ctx, true)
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
		res, e := chromedp.RunResponse(ctx, click(sel))
		if e != nil || res == nil || res.Status != 200 {
			t.Fatalf("navigate %s %v %v", sel, res, e)
		}
		run(browserReady())
	}
	path := pageURL(shotText(p, "id"), "references", shotText(list(p, "shots")[0], "id"), "") + "#references"
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+path), browserReady(),
		poll(`Array.from(document.querySelectorAll(".reference-thumb img")).filter(i=>i.naturalWidth>0).length===3 && performance.getEntriesByType("resource").filter(r=>r.initiatorType==="img").every(r=>r.name.startsWith(location.origin+"/media/")&&r.name.endsWith("?preview=grid"))`))
	snap("references")
	run(chromedp.EmulateViewport(390, 844), js(`document.querySelector("#references").scrollIntoView()`))
	snap("references-mobile")
	run(chromedp.SendKeys(".reference-search [name=q]", "silver 02", chromedp.ByQuery))
	nav(".reference-search button")
	run(browserText(".reference-gallery h3", "Cool river light"))
	nav(".reference-gallery .ready-link")
	run(poll(`document.querySelector("#reference-match select").options.length===4`), js(`document.querySelector("#reference-match select").selectedIndex=2`))
	nav("#reference-match button[type=submit]")
	run(poll(`document.querySelector(".still-labels").innerText.includes("030 · A glint of water")&&document.querySelectorAll(".still-frame img").length===2&&Array.from(document.querySelectorAll(".still-frame img")).every(i=>i.naturalWidth===640&&!i.src.includes("preview"))`),
		click("[data-still-mode=split]"), js(`document.querySelector("#reference-match").scrollIntoView()`))
	snap("reference-pair-mobile")
	run(chromedp.EmulateViewport(1410, 930), js(`document.querySelector("#reference-match").scrollIntoView()`))
	snap("reference-pair")
	nav("#reference-match .library-count .ready-link")
	run(poll(`!document.querySelector("#reference-match")&&document.querySelector(".reference-search [name=q]").value==="silver 02"&&document.querySelectorAll(".reference-gallery article").length===1`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("reference inspection changed files")
	}
}
