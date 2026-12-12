//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientDraftConflicts(t *testing.T) {
	s := testStore(t)
	p, v := labPlanFixture(t, s)
	id := shotText(p, "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "plan"})
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	nav := func(sel string, code int64) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || r == nil || r.Status != code {
			t.Fatal(sel, r, e)
		}
		run(browserReady())
	}
	update := func(patch ProjectDocument) {
		t.Helper()
		var e error
		p, e = s.UpdateProject(id, documentRevision(p), patch)
		if e != nil {
			t.Fatal(e)
		}
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(4*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "handoff", "", "")), browserReady(), chromedp.SetValue("textarea[name=plan]", v.Get("plan"), chromedp.ByQuery))
	nav("button[formaction='/preview/plan']", 200)
	update(ProjectDocument{"title": rawValue("A newer title")})
	nav("#plan-review .primary", 409)
	update(ProjectDocument{"brief": rawValue("Keep this new brief")})
	nav("#refine-plan [name=compare_revision]", 409)
	before := storeHashes(t, s.path)
	nav("#refine-plan [name=compare_revision]", 200)
	run(poll(`!document.querySelector("#plan-review :checked")&&!document.querySelector("#plan-review button.primary")&&document.querySelector("#plan-review").textContent.includes("Keep this new brief")`),
		click("[name=shot-0]"))
	nav("#plan-review [name=scope]", 200)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("rebuilt preview changed files")
	}
	nav("#plan-review button.primary", 200)
	p, e := s.Load(id)
	if e != nil || shotText(p, "title") != "A newer title" || shotText(p, "brief") != "Keep this new brief" || number(list(p, "shots")[0], "duration") != 4 || number(list(p, "shots")[1], "duration") != 3 {
		t.Fatal("stale plan overwrote newer work", e)
	}
	const lyrics = "Down by the river"
	run(chromedp.Navigate(origin+pageURL(id, "music", "", "")), browserReady(), chromedp.SendKeys(`form[action="/project"] textarea[name=lyrics]`, lyrics, chromedp.ByQuery))
	update(ProjectDocument{"lyrics": rawValue("Over the ridge"), "title": rawValue("An even newer title")})
	nav("form[action='/project'] button", 409)
	run(poll(`document.querySelectorAll("#review-brief fieldset").length===2`),
		click("[name=choice-music_video][value=saved]"), click("[name=choice-lyrics][value=draft]"), click("#review-brief button"))
	nav("form[action='/project'] button.primary", 200)
	saved, e := s.Load(id)
	if e != nil || shotText(saved, "title") != "An even newer title" || shotText(saved, "lyrics") != lyrics || boolean(saved, "music_video") {
		t.Fatal("lyric recovery failed", e)
	}
}
