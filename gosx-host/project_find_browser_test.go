//go:build browser

package main

import (
	"reflect"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestWorkspaceGoClientFindProject(t *testing.T) {
	s := testStore(t)
	id := overviewFixture(t, s)
	var latest string
	for _, title := range []string{"October", "River at dawn", "river at Dawn"} {
		p, e := s.Create(title, "Secret idea", "16:9")
		if e != nil {
			t.Fatal(e)
		}
		latest = shotText(p, "id")
	}
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: r})
	snap := labScreens(t, ctx, true)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	check := func(expr string) {
		t.Helper()
		var ok bool
		run(chromedp.Evaluate("!!("+expr+")", &ok))
		if !ok {
			t.Fatal(expr)
		}
	}
	const input = "[data-project-finder] input"
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+"/?view=overview"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.order=k=>{let s=q('[data-project-sort]');s.value=k;s.dispatchEvent(new Event('change'))};window.first=()=>q("article:not([hidden]) h2 a"); window.match=t=>{let s=q('[data-project-finder] input');s.value=t;s.dispatchEvent(new Event("input"))}`))
	check(`first().textContent.includes("` + latest + `") && q("article time").dateTime`)
	run(js(`order("title")`))
	check(`first().textContent==="A new refrain"`)
	for _, key := range []string{"gaps", "open"} {
		run(js(`order("` + key + `")`))
		check(`first().textContent==="River sequence"`)
	}
	run(js(`match("DAWN river")`), browserText("[data-project-count]", "2 of 6 projects"))
	check(`location.search==="?view=overview" && document.querySelectorAll("article:not([hidden])").length===2 && first().querySelector(".project-id").textContent.includes("ID")`)
	snap("find-project")
	run(js(`match("no results")`), browserText("[data-project-count]", "No matching titles"),
		chromedp.SendKeys(input, kb.Escape, chromedp.ByQuery), browserText("[data-project-count]", "6 of 6 projects"),
		js(`order("recent")`), chromedp.SendKeys(input, "dawn"+kb.Enter, chromedp.ByQuery))
	check(`document.activeElement===first() && first().textContent.includes("` + latest + `")`)
	run(chromedp.Navigate(origin+pageURL(id, "board", "", "")), browserReady(),
		chromedp.SendKeys(input, "dusk", chromedp.ByQuery), browserText("[data-project-count]", "1 of 6 projects"))
	check(`document.querySelectorAll(".sidebar nav a:not([hidden])").length===2 && !document.querySelector(".sidebar nav a[href*='overview']").hidden`)
	snap("find-sidebar")
	run(chromedp.EmulateViewport(390, 844), js(`window.scrollTo(0,0)`))
	snap("find-sidebar-mobile")
	run(chromedp.SendKeys(input, kb.Enter, chromedp.ByQuery))
	check(`document.activeElement.textContent==="The station at dusk"`)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("finding projects wrote to workspace")
	}
}
