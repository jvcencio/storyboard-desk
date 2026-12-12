//go:build browser

package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientTakeUndo(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	p, e = s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	take := shotText(list(shots[0], "assets")[1], "id")
	media := storeHashes(t, filepath.Join(s.path, id, "media"))
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "take"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	click := func(sel string) {
		t.Helper()
		res, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || res == nil || res.Status != 200 {
			t.Fatal(sel, res, e)
		}
		run(browserReady())
	}
	check := func(test string) {
		t.Helper()
		var ok bool
		run(chromedp.Evaluate("!!("+test+")", &ok))
		if !ok {
			t.Fatal(test)
		}
	}
	path := pageURL(id, "library", shotText(shots[2], "id"), "") + "&scope=Whole+project&q=%23010+take+2#takes"
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+path), browserReady())
	check(`document.querySelectorAll("[data-asset]").length===1 && !document.querySelector(".take-undo")`)
	click("[data-asset='" + take + "'] form[action='/select'] button:not([name])")
	expected := `new URL(location.href).searchParams.get("q")==="#010 take 2" && new URL(location.href).searchParams.get("shot")==="` + shotText(shots[2], "id") + `" && document.querySelectorAll("[data-asset]").length===1`
	check(expected)
	check(`document.querySelector(".take-undo").textContent.includes("010 · First light") && document.querySelector(".take-undo").textContent.includes("Take 1 · Approved → Take 2 · Needs review")`)
	snap("take-undo")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate(`document.querySelector(".take-undo").scrollIntoView({block:"center"})`, nil))
	snap("take-undo-mobile")
	click(".take-undo button")
	check(expected + ` && !document.querySelector(".take-undo")`)
	got, e := s.Load(id)
	if e != nil || documentRevision(got) != documentRevision(p)+2 || !reflect.DeepEqual(p["shots"], got["shots"]) || !reflect.DeepEqual(media, storeHashes(t, filepath.Join(s.path, id, "media"))) {
		t.Fatal("undo changed shots or media", e)
	}
}
