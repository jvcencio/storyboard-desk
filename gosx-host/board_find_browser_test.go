//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestWorkspaceGoClientBoardFinder(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	snap := labScreens(t, ctx, false)
	js := func(s string) chromedp.Action { return chromedp.Evaluate(s, nil) }
	wait := func(s string) chromedp.Action {
		return chromedp.Poll(s, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	find := func(q string) chromedp.Action { return chromedp.SendKeys("[data-find-shot]", q, chromedp.ByQuery) }
	top := js("document.querySelector('#storyboard').scrollIntoView()")
	run(chromedp.EmulateViewport(1420, 980), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "board", "", "")+"#storyboard"), browserReady(), click("[data-board-list]"), top)
	snap("compact-board")
	run(find("Valley glint"), wait(`document.querySelectorAll(".shot-card:not([hidden])").length===1 && !document.querySelector(".shot-card:not([hidden]) .card-footer button").offsetWidth`),
		find(kb.Escape+"#030"+kb.Enter),
		wait(`document.activeElement.matches(".shot-card .card-footer a") && document.activeElement.closest(".shot-card").textContent.includes("A glint of water")`))
	if res, e := chromedp.RunResponse(ctx, chromedp.KeyEvent(kb.Enter)); e != nil || res == nil || res.Status != 200 {
		t.Fatalf("edit shot navigation %v %v", res, e)
	}
	run(browserReady(), wait(`location.hash==="#shot-editor" && document.querySelector(".brief-nav").textContent.includes("Shot 030 · 6.00 s")`), click("[data-board-list]"),
		chromedp.SendKeys("#shot-editor input[name=title]", kb.End+" draft", chromedp.ByQuery), browserText("#save-status", "Unsaved changes"),
		find("ridge"), wait(`document.querySelector("#active-shot").hidden && document.querySelector("[data-outside-search]").offsetHeight>0`), top)
	snap("board-find")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("board-find-mobile")
	run(click(".brief-nav a[href='#active-shot']"), wait(`!document.querySelector("#active-shot").hidden && document.querySelector("#active-shot").getBoundingClientRect().top<innerHeight && document.querySelector("#shot-editor input[name=title]").value.includes(" draft") && document.querySelector("#save-status").textContent==="Unsaved changes"`),
		find("zzzz"), browserText("[data-find-count]", "No matching shots"), find(kb.Escape), wait(`document.querySelectorAll(".shot-card:not([hidden])").length===6`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("search changed project")
	}
}

func TestWorkspaceGoClientFindLastShot(t *testing.T) {
	s, id := workspaceBoardFixture(t)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	if e := chromedp.Run(ctx, chromedp.Navigate(origin+pageURL(id, "board", "", "")), browserReady(),
		chromedp.SendKeys("[data-find-shot]", "#2400"+kb.Enter, chromedp.ByQuery),
		chromedp.Poll(`document.querySelectorAll(".shot-card:not([hidden])").length===1 && document.activeElement.closest(".shot-card")?.textContent.includes("Storyboard shot 240")`, nil, chromedp.WithPollingTimeout(6*time.Second)),
		browserText("#save-status", "Saved locally")); e != nil {
		t.Fatal(e)
	}
}
