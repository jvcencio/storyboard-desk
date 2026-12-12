//go:build browser

package main

import (
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientFootageOptions(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	movie, e := labMovies[1]()
	if e != nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal(e)
		}
		t.Skip(e)
	}
	for i, title := range []string{"Ridge close.mp4", "Valley reveal.mp4", "Valley wide.mp4"} {
		index := min(i, 1)
		sid := shotText(shots[index], "id")
		p, e = s.ImportMedia(id, sid, "clip", title, int64(len(movie)), bytes.NewReader(movie), documentRevision(p), "", "")
		if e != nil {
			t.Fatal(e)
		}
		assets := list(list(p, "shots")[index], "assets")
		aid := shotText(assets[len(assets)-1], "id")
		if i == 1 {
			p, e = s.Choose(id, sid, "clip", aid, false, documentRevision(p))
			if e == nil {
				p, e = s.TrimClip(id, sid, aid, documentRevision(p), 2, 3.5, 4)
			}
		} else if i == 2 {
			p, e = s.ReviewClip(id, sid, aid, documentRevision(p), "candidate", "", "", "")
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "test"}
	ctx, origin := editorBrowser(t, h)
	snap := labScreens(t, ctx, false)
	run := func(tasks ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, tasks...); e != nil {
			t.Fatal(e)
		}
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	navigate := func(selector string) {
		t.Helper()
		response, e := chromedp.RunResponse(ctx, chromedp.Click(selector, chromedp.ByQuery))
		if e != nil || response == nil || response.Status != 200 {
			t.Fatal(e, response)
		}
		run(browserReady())
	}
	path := origin + pageURL(id, "readiness", "", "Ridge")
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(path), browserReady())
	navigate("#readiness a[href*='check=options']")
	run(poll(`document.querySelectorAll('.footage-option').length==3 && document.querySelector('#footage-options').textContent.includes("2 of 2") && document.querySelector(".footage-option a").textContent==="Review take"`))
	snap("footage-options")
	navigate(".footage-option a[href*='pair=']")
	run(poll(`location.hash==="#compare-takes" && document.querySelectorAll('#compare-takes video').length===2`))
	run(chromedp.EmulateViewport(390, 844), chromedp.Navigate(path+"&show=short&check=options#footage-options"), browserReady(), poll(`document.querySelectorAll('.footage-option').length==2 && document.querySelector('.footage-option').textContent.includes('1.000–4.000 s')`))
	snap("footage-options-mobile")
	navigate(".footage-option a")
	run(poll(`location.hash.startsWith("#take-") && document.querySelector(':target [data-range-action=fit]:enabled')!=null`),
		chromedp.Click(":target [data-range-action=fit]", chromedp.ByQuery),
		poll(`document.querySelector(':target [name=start]').value==='1' && document.querySelector(':target [name=end]').value==='4'`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("suggestions wrote to the store")
	}
}
