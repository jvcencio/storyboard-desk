//go:build browser

package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientProjectRecovery(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := createTestProject(t, s)
	id := shotText(p, "id")
	const initial = "\nOver the ridge\n  At first light"
	const latest = "\nOver the ridge\n  Through the mist <draft> 水"
	update := func(rev int, patch ProjectDocument) {
		t.Helper()
		if _, e := s.UpdateProject(id, rev, patch); e != nil {
			t.Fatal(e)
		}
	}
	update(1, ProjectDocument{"title": rawValue("Over the ridge"), "lyrics": rawValue(initial), "music_video": rawValue(true)})
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	nav := func(sel string, code int64) {
		t.Helper()
		resp, e := chromedp.RunResponse(ctx, click(sel))
		if e != nil || resp == nil || resp.Status != code {
			t.Fatal(sel, resp, e)
		}
		run(browserReady())
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(4*time.Second))
	}
	const form = `form[action="/project"] `
	const preview = form + ".preview-impact"
	const save = form + "button.primary"
	const draft = "The river below"
	var lyrics string
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "direction", "", "")), browserReady(),
		chromedp.Value(form+"textarea[name=lyrics]", &lyrics, chromedp.ByQuery),
		click(form+"[name=music_video]"), chromedp.Clear(form+"input[name=title]", chromedp.ByQuery), chromedp.SendKeys(form+"input[name=title]", draft, chromedp.ByQuery))
	if lyrics != initial {
		t.Fatalf("lost leading line: %q", lyrics)
	}
	update(2, ProjectDocument{"lyrics": rawValue(latest), "aspect": rawValue("9:16"), "runtime_limit_seconds": rawValue(22.875)})
	before := storeHashes(t, s.path)
	nav(preview, 409)
	run(poll(`document.querySelectorAll("#review-brief fieldset").length===5 && document.querySelector('form[action="/project"] button').disabled`),
		click("[name=choice-title][value=draft]"), click("[name=choice-lyrics][value=saved]"),
		click("[name=choice-music_video][value=saved]"), click("[name=choice-runtime_limit_seconds][value=saved]"),
		poll(`document.querySelector('#review-brief button').disabled`),
		chromedp.Evaluate(`document.querySelector('.project-recovery').scrollIntoView()`, nil))
	snap("project-recovery")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate(`document.querySelector('.project-recovery').scrollIntoView()`, nil))
	snap("project-recovery-mobile")
	run(click("[name=choice-aspect][value=saved]"), click("#review-brief button"),
		poll(`document.querySelector('form[action="/project"] [name=music_video]').checked`))
	nav(preview, 200)
	run(browserText(".draft-fields summary", "Compare 1 changed field"))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("conflict recovery saved early")
	}
	update(3, ProjectDocument{"continuity": rawValue("Follow the river.")})
	nav(save, 409)
	run(poll(`document.querySelectorAll("#review-brief fieldset").length===2`),
		click("[name=choice-title][value=draft]"), click("[name=choice-continuity][value=saved]"), click("#review-brief button"))
	nav(save, 200)
	saved, e := s.Load(id)
	if e != nil || documentRevision(saved) != 5 || shotText(saved, "title") != draft || shotText(saved, "lyrics") != latest || !boolean(saved, "music_video") || shotText(saved, "continuity") != "Follow the river." || shotText(saved, "aspect") != "9:16" || number(saved, "runtime_limit_seconds") != 22.875 {
		t.Fatalf("wrong conflict choices: %v title %q lyrics %q", e, shotText(saved, "title"), shotText(saved, "lyrics"))
	}
}
