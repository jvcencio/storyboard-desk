//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestWorkspaceGoClientViewPicker(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ref, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Close()
	for _, store := range []*ProjectStore{s, ref} {
		h := &workspaceHandler{store: store, csrf: "menu"}
		ctx, origin := editorBrowser(t, h)
		run := func(steps ...chromedp.Action) {
			t.Helper()
			if e := chromedp.Run(ctx, steps...); e != nil {
				t.Fatal(e)
			}
		}
		snap := labScreens(t, ctx, store.inspect)
		js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
		wait := func(expr string) chromedp.Action {
			return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
		}
		const button = "[data-view-picker] button"
		const fromTop = `document.querySelector("[data-view-picker]").scrollIntoView()`
		const inView = `(()=>{let nav=document.querySelector("#workspace-views"),t=nav.querySelector("[aria-current=page]");return !!t && t.offsetLeft>=nav.scrollLeft-1 && t.offsetLeft+t.offsetWidth<=nav.scrollLeft+nav.clientWidth+1})()`
		count := "16"
		if store.inspect {
			count = "10"
		}
		url := origin + pageURL(shotText(p, "id"), "references", shotText(list(p, "shots")[2], "id"), "Valley")
		run(chromedp.EmulateViewport(390, 844), chromedp.Navigate(url), browserReady(), js(fromTop),
			wait(inView), chromedp.Click(button, chromedp.ByQuery), wait(`document.querySelectorAll(".view-picker.expanded a").length===`+count),
			wait(`Array.from(document.querySelectorAll(".view-picker a")).every(a=>new URL(a.href).searchParams.get("scene")==="Valley")`))
		if store.inspect {
			run(wait(`!document.querySelector(".view-picker a[href*='audition'],.view-picker a[href*='planning']")`))
		} else {
			snap("views-mobile")
		}
		run(chromedp.SendKeys(button, kb.Escape, chromedp.ByQuery), wait(inView),
			wait(`document.activeElement===document.querySelector(".view-picker button[aria-expanded=false]")`))
		if !store.inspect {
			snap("current-view-mobile")
		}
		run(chromedp.EmulateViewport(1410, 930), wait(`document.querySelector(".view-picker button").hidden`),
			chromedp.EmulateViewport(340, 710), wait(`!document.querySelector(".view-picker button").hidden`), wait(inView), chromedp.Click(button, chromedp.ByQuery))
		res, err := chromedp.RunResponse(ctx, chromedp.Click(".view-picker a[href*='view=readiness']", chromedp.ByQuery))
		if err != nil || res == nil || res.Status != 200 {
			t.Fatal("navigation failed", res, err)
		}
		run(browserReady(), browserText(".view-picker .active", "Readiness"), wait(inView))
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("picker wrote project data")
	}
}
