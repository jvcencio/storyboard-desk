//go:build browser

package main

import (
	"reflect"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientShotRecovery(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := createTestProject(t, s)
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			t.Fatal(err)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	check := func(expr string) {
		t.Helper()
		var ok bool
		run(chromedp.Evaluate(expr, &ok))
		if !ok {
			t.Fatalf("unexpected state for %s", expr)
		}
	}
	submit := func(status int64) {
		t.Helper()
		res, err := chromedp.RunResponse(ctx, click("form[action='/save'] button"))
		if err != nil || res == nil || res.Status != status {
			t.Fatalf("wanted %d, got %v %v", status, res, err)
		}
		run(browserReady())
	}
	const title = "form[action='/save'] input[name=title]"
	const draft = "First light <draft> 雪"
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "board", sid, "")), browserReady(), chromedp.Clear(title, chromedp.ByQuery), chromedp.SendKeys(title, draft, chromedp.ByQuery))
	update := func(rev int, patch ProjectDocument) {
		t.Helper()
		if _, err := s.UpdateShot(id, sid, rev, patch); err != nil {
			t.Fatal(err)
		}
	}
	update(1, ProjectDocument{"title": rawValue("Dawn over the river"), "duration": rawValue(4.75)})
	before := storeHashes(t, s.path)
	submit(409)
	check("document.querySelectorAll('#review-brief fieldset').length===2 && !document.querySelector('#review-brief :checked') && document.querySelector('#review-brief button').disabled && document.querySelector('form[action=\"/save\"] button').disabled")
	run(click("#revision-alert a"), click("[name=choice-duration][value=saved]"))
	check("document.querySelector('#review-brief button').disabled")
	run(click("[name=choice-title][value=draft]"), chromedp.Evaluate("document.querySelector('#review-brief').scrollIntoView()", nil))
	snap("brief-recovery")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#review-brief').scrollIntoView()", nil))
	snap("brief-recovery-mobile")
	run(click("#review-brief button"), browserText("#save-status", "Unsaved changes"))
	check("document.querySelector('form[action=\"/save\"] [name=revision]').value==='2' && document.querySelector('form[action=\"/save\"] [name=duration]').value==='4.75'")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preparing a reviewed brief changed the project")
	}
	update(2, ProjectDocument{"purpose": rawValue("First line\nSecond <line>")})
	submit(409)
	check("document.querySelectorAll('#review-brief fieldset').length===2 && !document.querySelector('#review-brief :checked')")
	run(click("[name=choice-title][value=draft]"), click("[name=choice-purpose][value=saved]"), click("#review-brief button"))
	submit(200)
	p, err := s.Load(id)
	if err != nil || documentRevision(p) != 4 {
		t.Fatal("save failed", err)
	}
	shot := list(p, "shots")[0]
	if shotText(shot, "title") != draft || number(shot, "duration") != 4.75 || shotText(shot, "purpose") != "First line\nSecond <line>" {
		t.Fatalf("lost a chosen field %s %v %q", shotText(shot, "title"), number(shot, "duration"), shotText(shot, "purpose"))
	}
}
