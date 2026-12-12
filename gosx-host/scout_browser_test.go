//go:build browser

package main

import (
	"reflect"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientScoutShelf(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	pid := shotText(p, "id")
	p, e = s.Load(pid)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	sid := shotText(shots[2], "id")
	moments := addScoutStills(t, s)
	chosen := shotText(moments[2], "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "token"})
	snap := labScreens(t, ctx, false)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	nav := func(sel string) {
		t.Helper()
		r, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || r == nil || r.Status != 200 {
			t.Fatal(sel, r, e)
		}
		run(browserReady())
	}
	path := pageURL(pid, "scouting", shotText(shots[0], "id"), "") + "&type=Images&state=No+active+placements&q=valley#scouting"
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+path), browserReady(), chromedp.Poll("Array.from(document.querySelectorAll('.scout-card img')).filter(i=>i.naturalWidth>0).length>=3", nil), chromedp.SetValue("select[name=target_shot]", sid, chromedp.ByQuery))
	snap("scouting")
	nav(".library-count a[href*='check=hashes']")
	run(chromedp.Poll(`document.querySelectorAll(".scout-card .status").length===4 && document.querySelector("select[name=target_shot]").value==="`+sid+`"`, nil))
	snap("scout-verified")
	nav(".scout-card button[value='" + chosen + "']")
	run(chromedp.Poll(`document.querySelector('.scout-result a')?.textContent.includes("030") && document.querySelectorAll('.scout-card').length===3 && document.querySelector('.scout-filters [name=state]').value==="No active placements" && document.querySelector('.scout-filters [name=q]').value==="valley" && document.querySelector('select[name=target_shot]').value==="`+sid+`"`, nil))
	saved, e := s.Load(pid)
	if e != nil {
		t.Fatal(e)
	}
	got := list(saved, "shots")
	media := list(got[2], "assets")
	if len(media) != len(list(shots[2], "assets"))+1 || shotText(object(media[len(media)-1], "scouted_moment"), "id") != chosen || shotText(got[2], "selected_keyframe") != shotText(shots[2], "selected_keyframe") || !reflect.DeepEqual(got[:2], shots[:2]) || !reflect.DeepEqual(got[3:], shots[3:]) {
		t.Fatal("changed unrelated shots or selection")
	}
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#scouting').scrollIntoView()", nil))
	snap("scouting-mobile")
	nav(".scout-result a")
	run(chromedp.WaitVisible("article.take-card:target", chromedp.ByQuery), chromedp.Poll(`document.querySelector("article.take-card:target").getAttribute("data-asset")==="`+shotText(media[len(media)-1], "id")+`"`, nil))
}
