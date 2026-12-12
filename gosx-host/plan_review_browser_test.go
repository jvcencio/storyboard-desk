//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientPlanReview(t *testing.T) {
	s := testStore(t)
	p, v := labPlanFixture(t, s)
	initial := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "plan"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	nav := func(sel string) {
		t.Helper()
		r, err := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if err != nil || r == nil || r.Status != 200 {
			t.Fatal(sel, r, err)
		}
		run(browserReady())
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(4*time.Second))
	}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(v.Get("project"), "handoff", v.Get("shot"), "")), browserReady(),
		chromedp.SetValue("textarea[name=plan]", v.Get("plan"), chromedp.ByQuery))
	nav("button[formaction='/preview/plan']")
	top := chromedp.Evaluate("document.querySelector('.plan-preview').scrollIntoView()", nil)
	run(poll(`document.querySelectorAll("#plan-review .plan-option").length===4 && !document.querySelector("#plan-review .primary").disabled`),
		chromedp.Click("[name=shot-0]+details summary", chromedp.ByQuery), top)
	snap("review-plan")
	run(chromedp.Click("[data-choose-plan=none]", chromedp.ByQuery), poll(`document.querySelector('#plan-review .primary').disabled&&document.querySelector('[name=scope][value=checked]').disabled`),
		chromedp.Click("[data-choose-plan=all]", chromedp.ByQuery), poll(`!document.querySelector('#plan-review .primary').disabled`),
		chromedp.Click("[name=project-title]", chromedp.ByQuery), chromedp.Click("[name=shot-1]", chromedp.ByQuery),
		poll(`document.querySelector('#plan-review .primary').disabled`))
	nav("#plan-review [name=scope]")
	run(chromedp.EmulateViewport(390, 844), top, poll(`document.querySelectorAll(".plan-option input:checked").length===2 && document.querySelector("#plan-review .impact").textContent.includes("1 project field and 1 shot")`))
	snap("review-plan-mobile")
	if !reflect.DeepEqual(initial, storeHashes(t, s.path)) {
		t.Fatal("preview changed files")
	}
	run(chromedp.Click(".plan-source summary", chromedp.ByQuery),
		chromedp.Evaluate(`(()=>{const field=document.querySelector("textarea[name=plan]"); field.value+=" ";field.dispatchEvent(new Event("input",{bubbles:true}))})()`, nil), poll(`document.querySelector('#plan-review .primary').disabled`),
		chromedp.Evaluate(`(()=>{const field=document.querySelector("textarea[name=plan]"); field.value=field.defaultValue;field.dispatchEvent(new Event("input",{bubbles:true}))})()`, nil), poll(`!document.querySelector('#plan-review .primary').disabled`))
	nav("#plan-review .primary")
	saved, err := s.Load(v.Get("project"))
	if err != nil || documentRevision(saved) != documentRevision(p)+1 || shotText(saved, "title") != shotText(p, "title") || shotText(saved, "brief") == shotText(p, "brief") || number(list(saved, "shots")[0], "duration") != 4 || number(list(saved, "shots")[1], "duration") != 3 {
		t.Fatal("wrong plan applied", err)
	}
}
