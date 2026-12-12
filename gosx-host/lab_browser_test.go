//go:build browser

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
	"m31labs.dev/gosx/desktop"
)

func labScreens(t *testing.T, ctx context.Context, inspect bool) func(string) {
	t.Helper()
	dir := "../build/verification/lab"
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return func(name string) {
		t.Helper()
		var shot []byte
		var overflow, editing bool
		if err := chromedp.Run(ctx, chromedp.Evaluate("document.documentElement.scrollWidth>innerWidth+1", &overflow),
			chromedp.Evaluate("document.querySelector('form[method=post]')!==null", &editing), chromedp.CaptureScreenshot(&shot)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), shot, 0644); err != nil {
			t.Fatal(err)
		}
		if overflow || inspect && editing {
			t.Errorf("%s overflow=%t inspection=%t edits=%t", name, overflow, inspect, editing)
		}
	}
}

func TestWorkspaceGoClientRecoveredFiles(t *testing.T) {
	f := newRecoveryFixture(t)
	trial := f.trial(t, f.archive)
	dir := t.TempDir()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: trial, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	top := chromedp.Evaluate(`document.querySelector("#trial").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 960), chromedp.Navigate(origin+pageURL(f.id, "trial", "", "")+"#trial"), browserReady(),
		browserText("#trial h3", "Recovered media · 5"), top)
	snap("recovered-media")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("recovered-media-mobile")
	run(browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir), chromedp.Click(".recovered-file a[download]", chromedp.ByQuery))
	name := trial.labRecovered[0].item.Name
	path := filepath.Join(dir, filepath.Base(name))
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, e := os.ReadFile(path)
		if e == nil && bytes.Equal(data, f.original[name]) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("recovered download %s %v", name, e)
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !reflect.DeepEqual(f.before, storeHashes(t, f.root)) {
		t.Fatal("download touched the source workspace")
	}
}

func TestWorkspaceGoClientLibraryPages(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	studies := list(shots[0], "assets")
	for i, shot := range shots {
		var takes []ProjectDocument
		for j := 0; j < 20; j++ {
			take := ProjectDocument{}
			for k, v := range studies[(i+j)%len(studies)] {
				take[k] = v
			}
			take["id"], take["take"] = rawValue(fmt.Sprintf("%012x", 1+i*20+j)), rawValue(j+1)
			take["original_name"] = rawValue(fmt.Sprintf("Study %02d.png", j+1))
			takes = append(takes, take)
		}
		shot["assets"], shot["selected_keyframe"] = rawValue(takes), takes[0]["id"]
	}
	p["shots"] = rawValue(shots)
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		t.Fatal(err)
	}
	err = writeProjectDocument(dir, p)
	dir.Close()
	if err != nil {
		t.Fatal(err)
	}
	before := storeHashes(t, s.path)
	reader, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader, csrf: "test"})
	snap := labScreens(t, ctx, true)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	nav := func(selector, want string) {
		t.Helper()
		res, e := chromedp.RunResponse(ctx, chromedp.Click(selector, chromedp.ByQuery))
		if e != nil || res == nil || res.Status != 200 {
			t.Fatalf("%s %v %v", selector, res, e)
		}
		run(browserReady(), browserText("nav.library-count strong", want))
	}
	sid := shotText(shots[0], "id")
	query := url.Values{"scope": {"Whole project"}, "layout": {"sheet"}, "type": {"keyframe"}, "q": {"Study"}, "pin": {sid + ":000000000001"}}
	top := chromedp.Evaluate(`document.querySelector("#takes").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "library", sid, "Ridge")+"&"+query.Encode()+"#takes"), browserReady(), browserText("nav.library-count strong", "1–36 of 120 takes"), chromedp.SetValue(".library-page input[name=page]", "3", chromedp.ByQuery))
	nav(".library-page button", "73–108 of 120 takes")
	var ok bool
	run(chromedp.Evaluate(`(()=>{const q=new URL(location.href).searchParams;return q.get('pin')?.endsWith(':000000000001') && q.get('scene')==='Ridge' && q.get('type')==='keyframe' && q.get('q')==='Study' && document.querySelector(".open-take strong").textContent.startsWith("#040")})()`, &ok), top)
	if !ok {
		t.Fatal("lost page, scope or pin")
	}
	snap("library-pages")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("library-pages-mobile")
	run(chromedp.SetValue(".library-filters [name=scope]", "This shot", chromedp.ByQuery), chromedp.SetValue(".library-filters [name=q]", "#060 take 20", chromedp.ByQuery))
	nav(".library-filters button", "No matching takes")
	nav("nav.library-count a[href*='scope=Whole']", "1 take")
	nav("a.open-take", "1 take")
	run(browserText(".take-card h3", "#060 · keyframe · take 20 · The far shore"))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("browsing changed project files")
	}
}

func TestWorkspaceGoClientMovePreview(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	rows := list(p, "shots")
	sid := shotText(rows[2], "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			t.Fatal(err)
		}
	}
	navigate := func(sel string) {
		t.Helper()
		res, e := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if e != nil || res == nil || res.Status != 200 {
			t.Fatalf("%s %v %v", sel, res, e)
		}
		run(browserReady())
	}
	top := chromedp.Evaluate(`document.querySelector("#move-shot").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "board", sid, "Ridge")), browserReady())
	navigate("#active-shot a[href*='view=order']")
	run(chromedp.Evaluate(`document.querySelector(".order-picker [name=target]").selectedIndex=1`, nil))
	navigate(".order-picker button")
	run(top, browserText(".moved-shot strong", "010"))
	snap("move-preview")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("move-preview-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview wrote to workspace")
	}
	navigate(".move-confirm button")
	run(browserText("#active-shot h2", "The far shore"))
	updated, err := s.Load(id)
	if err != nil || documentRevision(updated) != documentRevision(p)+1 || shotText(list(updated, "shots")[0], "id") != sid {
		t.Fatal("wrong shot or revision", err)
	}
}

func TestWorkspaceGoClientEpisodeMap(t *testing.T) {
	writer := testStore(t)
	p := episodeFixture(t, writer)
	s, e := openInspection(writer.path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s})
	snap := labScreens(t, ctx, true)
	run := func(a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			t.Fatal(err)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	top := js(`q('#episode').scrollIntoView()`)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "episode", "", "Ridge")+"#episode"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.song=q("#episode audio")`),
		poll(`q("#episode-020 .episode-cues [data-play-at='3.125']") && !q("#episode-010 .episode-cues [data-play-at='3.125']") && !q("#episode-020 a").href.includes("scene=")`),
		click("#episode-020 .episode-cues [data-play-at='3.125']"),
		poll(`song.duration===21 && !song.paused && song.currentTime>=3.125 && song.currentTime<4.5 && q("#episode-020[aria-current]")`),
		js(`song.pause()`), poll(`song.paused && !song.seeking && q('[data-episode-status]').textContent===''`), top)
	snap("episode-map")
	run(chromedp.EmulateViewport(390, 844), click("[data-find-current]"), poll(`q("#episode-020").getBoundingClientRect().top>=q("[data-episode-track]").getBoundingClientRect().bottom`))
	snap("episode-map-mobile")
	run(click("[data-play-at='18.000']"), poll(`song.currentTime>=18 && !q('.episode-row[aria-current]') && q('[data-find-current]').disabled`),
		js(`song.pause();song.currentTime=9`), poll(`q("#episode-030[aria-current]") && q('[data-find-current]').textContent==='Find shot 030'`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("episode player changed the workspace")
	}
}

func TestWorkspaceGoClientOverview(t *testing.T) {
	s := testStore(t)
	overviewFixture(t, s)
	song := episodeFixture(t, s)
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: r})
	run := func(a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			t.Fatal(err)
		}
	}
	snap := labScreens(t, ctx, true)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+"/?view=overview"), browserReady())
	snap("overview")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#overview').scrollIntoView()", nil))
	snap("overview-mobile")
	run(chromedp.Navigate(origin+"/?view=overview&show=audio#overview"), browserReady())
	res, err := chromedp.RunResponse(ctx, chromedp.Click("#overview a[href*='"+shotText(song, "id")+"'][href$='#song-coverage']", chromedp.ByQuery))
	if err != nil || res == nil || res.Status != 200 {
		t.Fatalf("follow song issue: %v %v", res, err)
	}
	run(browserReady(), browserText("#song-coverage .song-interval strong", "18.00–21.00 s"), chromedp.Evaluate("document.querySelector('#song-coverage').scrollIntoView()", nil))
	snap("song-schedule-mobile")
	run(chromedp.EmulateViewport(1410, 930), chromedp.Evaluate("document.querySelector('#song-coverage').scrollIntoView()", nil))
	snap("song-schedule")
	run(chromedp.Navigate(origin+"/?view=overview"), browserReady())
	for _, sel := range []string{"#overview a[href*='show=activity']", ".overview-row a[href*='open=activity']"} {
		res, err := chromedp.RunResponse(ctx, chromedp.Click(sel, chromedp.ByQuery))
		if err != nil || res == nil || res.Status != 200 {
			t.Fatalf("following %s: %v %v", sel, res, err)
		}
		run(browserReady())
	}
	run(browserText("#open-items[open] summary", "Review 3 open items"), chromedp.WaitVisible("#open-items .activity-item", chromedp.ByQuery))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("overview wrote to workspace")
	}
}

func TestWorkspaceGoClientReadinessActivity(t *testing.T) {
	s := testStore(t)
	p := activityFixture(t, s)
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: r, csrf: "test"})
	top := chromedp.Evaluate("document.querySelector('#readiness').scrollIntoView()", nil)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	snap := labScreens(t, ctx, true)
	run(chromedp.EmulateViewport(1460, 935), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "readiness", "", "")+"#readiness"), browserReady(), chromedp.Click(".readiness-activity summary", chromedp.ByQuery), chromedp.WaitVisible(".activity-item", chromedp.ByQuery), top)
	snap("activity")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('.readiness-activity').scrollIntoView()", nil))
	snap("activity-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("activity wrote to source files")
	}
}

func TestWorkspaceGoClientReleaseCheck(t *testing.T) {
	s := testStore(t)
	p, rel := releaseFixture(t, s)
	id := shotText(p, "id")
	root := filepath.Join(s.path, id)
	changedRelease(t, filepath.Join(root, rel), filepath.Join(root, "exports", "release-repacked.zip"))
	before := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader, csrf: "test"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	verify := func(name, want string) {
		t.Helper()
		selector := "#exports a[href*='verify_release='][href*='" + name + "']"
		if res, e := chromedp.RunResponse(ctx, chromedp.Click(selector, chromedp.ByQuery)); e != nil || res == nil || res.Status != 200 {
			t.Fatalf("verification response %v %v", res, e)
		}
		run(browserReady(), browserText("#release-check", want))
	}
	snap := labScreens(t, ctx, true)
	run(chromedp.EmulateViewport(1400, 900), chromedp.Navigate(origin+pageURL(id, "exports", "", "")+"#exports"), browserReady())
	verify(filepath.Base(rel), "Verified River cut 2 · 4 files matched the release manifest")
	snap("release-check")
	run(chromedp.EmulateViewport(390, 844))
	verify("release-repacked.zip", "Could not verify · Captions fingerprint changed")
	snap("release-check-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("verification changed the project")
	}
}

func TestWorkspaceGoClientLab(t *testing.T) {
	store := testStore(t)
	store.lab = true
	store.settings = &AppSettings{DataDir: store.path}
	p, e := seedLab(store, true)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, store.path)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	sheet := filepath.Join(t.TempDir(), "Valley.csv")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: store, csrf: "lab-test", saveFile: func(opt desktop.SaveFileOptions) (string, error) { return sheet, nil }})

	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	snap := labScreens(t, ctx, false)
	nav := func(view, fragment string) chromedp.Action {
		return chromedp.Navigate(origin + pageURL(id, view, sid, "") + fragment)
	}
	run(chromedp.EmulateViewport(1400, 960), nav("readiness", ""), browserReady(), chromedp.WaitVisible(".readiness-counts", chromedp.ByQuery))
	snap("readiness")
	run(chromedp.Click("#file-checks summary", chromedp.ByQuery), chromedp.WaitVisible(".file-actions", chromedp.ByQuery))
	run(chromedp.Click("#file-checks a[href*='check=hashes']", chromedp.ByQuery), chromedp.WaitVisible("#file-checks[open] > p:not(.fine)", chromedp.ByQuery), browserReady())
	var report string
	run(chromedp.Text("#file-checks", &report, chromedp.ByQuery))
	if !strings.Contains(report, "0 issues") || !strings.Contains(report, "matched the saved SHA-256 checksums") {
		t.Fatalf("file report %s", report)
	}
	snap("verified-files")
	run(chromedp.Click(".readiness-counts a:nth-child(3)", chromedp.ByQuery), chromedp.WaitVisible(".readiness-count:nth-child(3)[aria-current]", chromedp.ByQuery), browserReady())
	var missing int
	run(chromedp.Evaluate("document.querySelectorAll('.readiness-shot:not(.readiness-legend)').length", &missing))
	if missing < 4 || missing > 6 {
		t.Fatalf("missing clip filter: %d", missing)
	}
	run(chromedp.SetValue(".readiness-scope select", "Valley", chromedp.ByQuery), chromedp.Click(".readiness-scope button", chromedp.ByQuery), chromedp.WaitVisible("a[download][href*='scene=Valley']", chromedp.ByQuery), browserReady())
	run(chromedp.Evaluate("document.querySelectorAll('.readiness-shot:not(.readiness-legend)').length", &missing))
	if missing != 2 {
		t.Fatalf("scene filter got %d", missing)
	}
	snap("scene-filter")
	run(chromedp.Click("a[download][href*='/download/readiness']", chromedp.ByQuery), browserText("#download-status", "Saved Valley.csv"))
	csv, e := os.ReadFile(sheet)
	if e != nil || strings.Count(string(csv), "Valley") != 2 || strings.Contains(string(csv), "Ridge") {
		t.Fatalf("wrong filtered download %v", e)
	}
	run(nav("library", "#takes"), browserReady(), chromedp.WaitVisible(".take-card", chromedp.ByQuery))
	snap("library")
	run(chromedp.Click(".library-count a[href*='layout=sheet']", chromedp.ByQuery), chromedp.WaitVisible(".open-take", chromedp.ByQuery), browserReady())
	snap("contact-sheet")
	run(chromedp.Click(".sheet-take:nth-child(2) .open-take", chromedp.ByQuery), chromedp.WaitVisible(".take-card:target", chromedp.ByQuery), browserReady())
	run(chromedp.Click(".take-card:first-child>a.button", chromedp.ByQuery), chromedp.WaitVisible("a[href*='pair=']", chromedp.ByQuery), browserReady(), chromedp.Click(".take-card:nth-child(2)>a.button", chromedp.ByQuery), chromedp.WaitVisible("figure.take-card", chromedp.ByQuery), browserReady())
	snap("comparison")
	shots := list(p, "shots")
	studies := list(shots[0], "assets")
	stills := url.Values{"pin": {sid + ":" + shotText(studies[0], "id")}, "pair": {sid + ":" + shotText(studies[1], "id")}}.Encode()
	run(nav("library", "&"+stills+"#takes"), browserReady(), chromedp.WaitVisible("[data-still-mode=split]", chromedp.ByQuery),
		chromedp.Click("[data-still-mode=split]", chromedp.ByQuery),
		chromedp.Poll("Array.from(document.querySelectorAll('.still-frame img')).every(i=>i.naturalWidth>0)", nil),
		chromedp.Evaluate("(()=>{let s=document.querySelector('[data-still-slider]');s.value='42';s.dispatchEvent(new Event('input'));document.querySelector('.still-compare').scrollIntoView({block:'center'})})()", nil))
	var split bool
	run(chromedp.Evaluate("getComputedStyle(document.querySelector('.still-frame figure')).clipPath.includes('58%') && document.querySelector('[data-still-slider]').getAttribute('aria-valuetext')==='42% take A'", &split))
	if !split {
		t.Fatal("comparison divider did not move")
	}
	snap("split-view")
	run(chromedp.Click(".still-frame", chromedp.ByQuery),
		chromedp.Poll("document.querySelector('[data-still-slider]').valueAsNumber===50", nil))
	zoom := func(v string) chromedp.Action {
		return chromedp.Evaluate("(()=>{let z=document.querySelector('[data-still-zoom]');z.value='"+v+"';z.dispatchEvent(new Event('change'))})()", nil)
	}
	run(zoom("2"), chromedp.Poll("(()=>{let v=document.querySelector('.still-viewport');return v.scrollWidth>=v.clientWidth*1.99 && v.scrollLeft>0})()", nil),
		chromedp.Click("[data-still-mode=a]", chromedp.ByQuery), chromedp.Poll("getComputedStyle(document.querySelector('.still-frame figure:last-child')).visibility==='hidden'", nil),
		chromedp.Click("[data-still-mode=b]", chromedp.ByQuery), chromedp.Poll("getComputedStyle(document.querySelector('.still-frame figure:first-child')).visibility==='hidden'", nil),
		zoom("1"), chromedp.Click("[data-still-mode=split]", chromedp.ByQuery), chromedp.EmulateViewport(390, 844), chromedp.ScrollIntoView(".still-compare", chromedp.ByQuery))
	snap("split-mobile")
	run(chromedp.EmulateViewport(1400, 960))
	key := func(s ProjectDocument) string { return shotText(s, "id") + ":" + shotText(s, "selected_clip") }
	if selectedAsset(shots[0], "clip") != nil && selectedAsset(shots[1], "clip") != nil {
		run(nav("library", "#takes"), browserReady(), chromedp.Click(".take-usage summary", chromedp.ByQuery), chromedp.WaitVisible(".take-usage[open] .ready-link", chromedp.ByQuery))
		run(chromedp.Click(".take-usage[open] a", chromedp.ByQuery), chromedp.WaitVisible("article.take-card:target video", chromedp.ByQuery), browserReady())
		pair := url.Values{"pin": {key(shots[0])}, "pair": {key(shots[1])}}.Encode()
		run(nav("library", "&"+pair+"#takes"), browserReady(), chromedp.WaitVisible("[data-pair-play]:enabled", chromedp.ByQuery),
			chromedp.Click("[data-pair-play]", chromedp.ByQuery), chromedp.WaitVisible("[data-pair-play][aria-pressed=true]", chromedp.ByQuery),
			chromedp.Poll("document.querySelector('[data-pair-time]').valueAsNumber > .1", nil), chromedp.Click("[data-pair-play]", chromedp.ByQuery),
			chromedp.WaitVisible("[data-pair-play][aria-pressed=false]", chromedp.ByQuery), chromedp.Evaluate("(()=>{const s=document.querySelector('[data-pair-time]');s.value='1.2';s.dispatchEvent(new Event('input'))})()", nil),
			chromedp.Poll("Array.from(document.querySelectorAll('figure video')).every(v=>v.paused&&!v.seeking&&Math.abs(v.currentTime-1.2)<.04)", nil))
		snap("linked-playback")
		run(chromedp.Click("[data-pair-reset]", chromedp.ByQuery), chromedp.Poll("Array.from(document.querySelectorAll('figure video')).every(v=>v.currentTime<.02)", nil),
			chromedp.Click("[data-pair-play]", chromedp.ByQuery), chromedp.Poll("document.querySelector('[data-pair-play]').getAttribute('aria-pressed')==='false' && document.querySelector('[data-pair-time]').valueAsNumber>=1.98", nil))
		var clock string
		run(chromedp.Text("[data-pair-clock]", &clock, chromedp.ByQuery))
		if !strings.HasPrefix(clock, "2.00 / 2.00") {
			t.Fatalf("wrong common range %q", clock)
		}
		run(nav("readiness", "#readiness"), browserReady(),
			chromedp.Click(".review-from[href*='shot="+shotText(shots[1], "id")+"']", chromedp.ByQuery),
			chromedp.WaitVisible("[data-review-video]", chromedp.ByQuery), browserReady(), browserText("[data-review-status]", "Shot 2 of 6"),
			chromedp.Poll("document.querySelector('[data-review-video]').readyState >= 2", nil))
		var requested []string
		run(chromedp.Evaluate("performance.getEntriesByType('resource').map(r=>new URL(r.name).pathname).filter(p=>p.startsWith('/media/'))", &requested))
		want := selectedAsset(shots[1], "clip")
		for _, path := range requested {
			if path != mediaURL(id, shotText(want, "path")) && path != mediaURL(id, shotText(want, "poster_path")) {
				t.Fatalf("hidden shot fetched %s", path)
			}
		}
		if len(requested) == 0 {
			t.Fatal("no media request in review")
		}
		run(chromedp.Evaluate("(()=>{let s=document.querySelector('[data-review-slider]');s.value='1.25';s.dispatchEvent(new Event('input'))})()", nil),
			chromedp.Poll("!document.querySelector('video').seeking && Math.abs(document.querySelector('video').currentTime-1.25)<.03", nil),
			browserText("[data-review-clock]", "1.25 / 3.00 s"))
		snap("review-shot")
		run(chromedp.Click("[data-review-play]", chromedp.ByQuery),
			chromedp.Poll("document.querySelector('[data-review-video]').currentTime>1.35", nil),
			chromedp.Evaluate("(()=>{let s=document.querySelector('[data-review-select]');s.selectedIndex=2;s.dispatchEvent(new Event('change'))})()", nil),
			browserText("[data-review-status]", "Shot 3 of 6"),
			chromedp.Poll("document.querySelector('[data-review-image]').naturalWidth>0 && document.querySelector('video').paused && !document.querySelector('video').hasAttribute('src')", nil),
			chromedp.EmulateViewport(390, 844), chromedp.ScrollIntoView("#sequence", chromedp.ByQuery))
		snap("review-mobile")
		run(chromedp.Click("[data-review-next]", chromedp.ByQuery), browserText("[data-review-status]", "Shot 4 of 6"),
			chromedp.Click("[data-review-next]", chromedp.ByQuery), chromedp.WaitVisible(".review-gap", chromedp.ByQuery), browserText("[data-review-status]", "Shot 5 of 6"))
	} else if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
		t.Fatal("lab comparison requires two generated clips")
	}
	run(chromedp.EmulateViewport(390, 844), nav("readiness", "#readiness"), browserReady(), chromedp.WaitVisible(".readiness-count", chromedp.ByQuery))
	snap("readiness-mobile")
	run(nav("library", "#takes"), browserReady(), chromedp.WaitVisible(".take-card", chromedp.ByQuery))
	snap("library-mobile")
	run(chromedp.EmulateViewport(1400, 960), nav("direction", ""), browserReady(), chromedp.SendKeys("textarea[name=look]", "Evening light", chromedp.ByQuery), chromedp.Click("button[formaction='/preview/project']", chromedp.ByQuery), chromedp.WaitVisible("section.impact", chromedp.ByQuery), browserReady(), browserText("#save-status", "Unsaved changes"))
	snap("preview")
	var look string
	run(chromedp.Value("textarea[name=look]", &look, chromedp.ByQuery))
	if look != "Evening light" {
		t.Fatalf("draft lost: %q", look)
	}
	if !reflect.DeepEqual(before, storeHashes(t, store.path)) {
		t.Fatal("preview or navigation modified the workspace")
	}
}

func TestWorkspaceGoClientSongSectionsLab(t *testing.T) {
	store := testStore(t)
	store.lab = true
	store.settings = &AppSettings{DataDir: store.path}
	p, err := seedLab(store, true)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	wav := fixtureWAV(8)
	p, err = store.ImportMedia(id, "", "soundtrack", "track.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err = store.SplitSections(id, documentRevision(p), 0, 8, 4, "Part", "none")
	if err != nil {
		t.Fatal(err)
	}
	parts := list(p, "music_sections")
	first, second := shotText(parts[0], "id"), shotText(parts[1], "id")
	for _, i := range []int{1, 0} {
		clip := selectedAsset(shots[i], "clip")
		if clip == nil {
			if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
				t.Fatal("lab needs both clips")
			}
			t.Skip("FFmpeg required for section preview")
		}
		entry := ProjectDocument{"operation": rawValue("add"), "source_shot": shots[i]["id"], "source_asset": clip["id"], "in_seconds": rawValue(0), "out_seconds": rawValue(1 + i)}
		p, err = store.SectionEdit(id, second, documentRevision(p), entry, i == 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	before := storeHashes(t, store.path)
	reader, err := openInspection(store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader, csrf: "inspect-test"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	snap := labScreens(t, ctx, true)
	run(chromedp.EmulateViewport(1400, 960), chromedp.Navigate(origin+pageURL(id, "readiness", "", "")), browserReady(), chromedp.WaitVisible(".coverage-line", chromedp.ByQuery), chromedp.Evaluate("document.querySelector('.coverage-line').parentNode.scrollIntoView({block:'center'})", nil))
	var summary string
	run(chromedp.Text("section:has(>.coverage-line)", &summary, chromedp.ByQuery))
	if !strings.Contains(summary, "1.00 s extra") || !strings.Contains(summary, "2.00 s in cut · 2.00 s gap") {
		t.Fatalf("wrong section coverage %s", summary)
	}
	snap("music-coverage")
	run(chromedp.Click(".coverage-line a[href*='section="+second+"']", chromedp.ByQuery), chromedp.WaitVisible("#section-"+second+":target", chromedp.ByQuery), browserReady())
	snap("section-detail")
	var unopened bool
	run(chromedp.Evaluate("document.querySelectorAll('[data-review] [src]').length===0", &unopened))
	if !unopened {
		t.Fatal("closed preview loaded media")
	}
	run(chromedp.Click("details:has([data-review])>summary", chromedp.ByQuery), chromedp.WaitVisible("[data-review-play]", chromedp.ByQuery),
		chromedp.Click("[data-review-play]", chromedp.ByQuery), chromedp.Poll("document.querySelector('[data-review-audio]').currentTime>4.1 && !document.querySelector('[data-review-video]').paused", nil),
		chromedp.Poll("!document.querySelector('[data-kind=gap]').hidden && document.querySelector('[data-review-audio]').paused", nil))
	var stop float64
	run(chromedp.Evaluate("document.querySelector('[data-review-audio]').currentTime", &stop))
	if stop < 5.95 || stop > 6.05 {
		t.Fatalf("song stopped at %v", stop)
	}
	run(browserText("[data-review-status]", "Playback stopped at a gap in the assembly."),
		chromedp.Click("[data-review-prev]", chromedp.ByQuery),
		chromedp.Evaluate("(()=>{let s=document.querySelector('[data-review-slider]');s.value='1.2';s.dispatchEvent(new Event('input'))})()", nil),
		chromedp.Poll("Math.abs(document.querySelector('[data-review-video]').currentTime-1.2)<.03 && Math.abs(document.querySelector('[data-review-audio]').currentTime-5.2)<.03", nil),
		browserText("[data-review-clock]", "1.20 / 2.00 s"), chromedp.ScrollIntoView("[data-review]", chromedp.ByQuery))
	snap("section-scrub")
	run(chromedp.Click("[data-review-play]", chromedp.ByQuery), chromedp.Poll("document.querySelector('[data-review-audio]').currentTime>5.3", nil),
		chromedp.Click("details:has([data-review])>summary", chromedp.ByQuery),
		chromedp.Poll("document.querySelector('[data-review-audio]').paused && document.querySelector('[data-review-video]').paused", nil))
	run(chromedp.Click(".section-picker a:first-child", chromedp.ByQuery), chromedp.WaitVisible("#section-"+first+":target", chromedp.ByQuery), browserReady(),
		chromedp.EmulateViewport(390, 844), chromedp.Click(".section-picker a:nth-child(2)", chromedp.ByQuery), chromedp.WaitVisible("#section-"+second+":target", chromedp.ByQuery), browserReady())
	snap("section-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, store.path)) {
		t.Fatal("inspection changed a saved file")
	}
}

func TestWorkspaceGoClientTrialBrief(t *testing.T) {
	source := testStore(t)
	source.lab = true
	p, e := seedLab(source, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	opening, e := source.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	rows := list(opening, "shots")
	sid := shotText(rows[0], "id")
	old := shotText(rows[0], "purpose")
	before := storeHashes(t, source.path)
	reader, e := openInspection(source.path)
	if e != nil {
		t.Fatal(e)
	}
	trial, e := projectLab(reader, id, t.TempDir(), io.Discard)
	reader.Close()
	if e != nil {
		t.Fatal(e)
	}
	defer trial.Close()
	p, e = trial.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Across the ridge"), "duration": rawValue(4.125), "purpose": rawValue("Wait for the stronger light."), "sound": rawValue("Morning wind")})
	if e != nil {
		t.Fatal(e)
	}
	saved := storeHashes(t, trial.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: trial, csrf: "lab"})
	run := func(a ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, a...); e != nil {
			t.Fatal(e)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	next := func(sel string, want int64) {
		t.Helper()
		res, e := chromedp.RunResponse(ctx, click(sel))
		if e != nil || res == nil || res.Status != want {
			t.Fatalf("%s %v %v", sel, res, e)
		}
		run(browserReady())
	}
	snap := labScreens(t, ctx, false)
	top := chromedp.Evaluate(`document.querySelector('.trial-brief').scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 960), chromedp.Navigate(origin+pageURL(id, "board", sid, "")+"#shot-editor"), browserReady(),
		click(".trial-brief summary"), click(".trial-brief [name=purpose]"), click(".trial-brief [name=sound]"), click(".trial-brief [name=duration]"), top)
	snap("trial-brief")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("trial-brief-mobile")
	next(".trial-brief button", 200)
	var ok bool
	run(chromedp.Evaluate(`(()=>{const f=document.querySelector('#shot-editor form[action="/save"]');return !document.querySelector('.trial-brief') && document.querySelector('.impact').textContent.includes('-1.125') && f.elements.duration.value==='3' && f.elements.title.value==='Across the ridge' && f.elements.sound.value==='' && f.elements.purpose.value==='Establish the route at sunrise.'})()`, &ok))
	if !ok || !reflect.DeepEqual(saved, storeHashes(t, trial.path)) {
		t.Fatal("preview lost a field or wrote the draft")
	}
	next("#shot-editor form[action='/save'] button", 200)
	updated, e := trial.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	got := list(updated, "shots")[0]
	if documentRevision(updated) != documentRevision(p)+1 || shotText(got, "title") != "Across the ridge" || number(got, "duration") != 3 || shotText(got, "sound") != "" || shotText(got, "purpose") != old || !bytes.Equal(got["assets"], rows[0]["assets"]) {
		t.Fatal("trial revision, shot values or saved asset records differ")
	}
	after := storeHashes(t, trial.path)
	delete(after, filepath.Join(id, "project.json"))
	delete(saved, filepath.Join(id, "project.json"))
	if !reflect.DeepEqual(saved, after) {
		t.Fatal("saving a brief changed trial media bytes")
	}
	if !reflect.DeepEqual(before, storeHashes(t, source.path)) {
		t.Fatal("trial changed its source")
	}
}

func TestWorkspaceGoClientLabTrial(t *testing.T) {
	source := testStore(t)
	source.lab = true
	p, e := seedLab(source, true)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")
	sid := shotText(shots[1], "id")
	before := storeHashes(t, source.path)
	reader, e := openInspection(source.path)
	if e != nil {
		t.Fatal(e)
	}
	trial, e := projectLab(reader, id, t.TempDir(), io.Discard)
	reader.Close()
	if e != nil {
		t.Fatal(e)
	}
	defer trial.Close()
	if _, e = trial.Choose(id, shotText(shots[0], "id"), "keyframe", shotText(list(shots[0], "assets")[1], "id"), false, documentRevision(p)); e != nil {
		t.Fatal(e)
	}
	ctx, origin := editorBrowser(t, &workspaceHandler{store: trial, csrf: "trial-only"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	run(chromedp.EmulateViewport(1400, 960), chromedp.Navigate(origin+pageURL(id, "board", sid, "")+"#shot-editor"), browserReady(),
		chromedp.SetValue("form[action='/save'] input[name=duration]", "5", chromedp.ByQuery))
	if _, err := chromedp.RunResponse(ctx, chromedp.Click("form[action='/save'] button", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	run(browserReady(), chromedp.Click(".lab-notice a", chromedp.ByQuery), chromedp.WaitVisible("#trial", chromedp.ByQuery), browserReady())
	var result string
	run(chromedp.Text("#trial", &result, chromedp.ByQuery))
	if !strings.Contains(result, "starter approval lost") || !strings.Contains(result, "3.00 → 5.00 s") {
		t.Fatal(result)
	}
	snap("trial-changes")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate("document.querySelector('#trial').scrollIntoView()", nil))
	snap("trial-mobile")
	run(chromedp.Click(".trial-line a[href*='shot="+sid+"'][href*='view=library']", chromedp.ByQuery), chromedp.WaitVisible("#takes", chromedp.ByQuery), browserReady())
	var selected string
	run(chromedp.Value(".library-filters select[name=shot]", &selected, chromedp.ByQuery))
	if selected != sid || !reflect.DeepEqual(before, storeHashes(t, source.path)) {
		t.Fatal("trial used the wrong shot or modified the source")
	}
}

func TestWorkspaceGoClientGridPreview(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	data := gridSample(t, 3840, 2160, false)
	p, e := s.ImportMedia(id, sid, "keyframe", "grid.jpg", int64(len(data)), bytes.NewReader(data), documentRevision(p), "", "")
	if e != nil {
		t.Fatal(e)
	}
	aid := shotText(list(list(p, "shots")[0], "assets")[0], "id")
	if _, e = s.Choose(id, sid, "keyframe", aid, false, documentRevision(p)); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	check := func(selector string, width int) {
		t.Helper()
		var actual int
		run(chromedp.WaitVisible(selector, chromedp.ByQuery), browserReady(),
			chromedp.Poll("document.querySelector('"+selector+"').naturalWidth>0", nil),
			chromedp.Evaluate("document.querySelector('"+selector+"').naturalWidth", &actual))
		if actual != width {
			t.Fatalf("%s width %d, want %d", selector, actual, width)
		}
	}
	run(chromedp.EmulateViewport(1400, 960), chromedp.Navigate(origin+pageURL(id, "board", sid, "")))
	check(".card-art img", 768)
	run(chromedp.Navigate(origin + pageURL(id, "library", sid, "") + "&layout=sheet#takes"))
	check(".open-take img", 768)
	run(chromedp.Click(".open-take", chromedp.ByQuery))
	check(".take-card:target img", 3840)
	run(chromedp.Navigate(origin + pageURL(id, "review", sid, "")))
	check("[data-review-image]", 3840)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("browsing left grid files on disk")
	}
}

func TestWorkspaceGoClientRangeTools(t *testing.T) {
	s := testStore(t)
	s.lab = true
	s.settings = &AppSettings{DataDir: s.path}
	p, e := seedLab(s, true)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	if selectedAsset(shots[1], "clip") == nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal("missing fixture")
		}
		t.Skip("needs clip fixture")
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	snap := labScreens(t, ctx, false)
	const trim = "form[action='/clip-range'] "
	run(chromedp.EmulateViewport(1400, 960), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "library", shotText(shots[1], "id"), "")+"#takes"), browserReady(),
		chromedp.WaitVisible(trim+"[data-range-action=play]:enabled", chromedp.ByQuery),
		chromedp.Evaluate("(()=>{let v=document.querySelector('[data-asset] video');v.preload='auto';v.load()})()", nil),
		chromedp.WaitVisible(trim+"[data-range-action=in]:enabled", chromedp.ByQuery))
	mark := func(value, button string) {
		t.Helper()
		run(chromedp.Evaluate("document.querySelector('[data-asset] video').currentTime="+value, nil),
			chromedp.Poll("!document.querySelector('[data-asset] video').seeking", nil),
			chromedp.Click(trim+"[data-range-action="+button+"]", chromedp.ByQuery))
	}
	mark(".375", "in")
	mark("1.125", "out")
	run(browserText("#save-status", "Unsaved changes"),
		chromedp.Poll("document.querySelector('[data-range-impact]').textContent.includes('2.250 s short') && document.querySelector('[name=start]').form.checkValidity()", nil),
		chromedp.Click(trim+"[data-range-action=play]", chromedp.ByQuery),
		chromedp.Poll("!document.querySelector('video').paused && document.querySelector('video').currentTime>.4", nil),
		chromedp.Poll("document.querySelector('video').paused && Math.abs(document.querySelector('video').currentTime-1.125)<.04", nil),
		chromedp.Evaluate("document.querySelector('.clip-tools').closest('article').scrollIntoView()", nil))
	snap("range-tools")
	run(chromedp.Click(trim+"[data-range-action=fit]", chromedp.ByQuery),
		chromedp.Poll("document.querySelector('[data-range-impact]').textContent.includes('On target') && document.querySelector('[name=end]').value==='3.375' && document.querySelector('[data-range-action=fit]').disabled", nil),
		chromedp.Click(trim+"[data-range-action=full]", chromedp.ByQuery),
		chromedp.Poll("document.querySelector('[data-range-impact]').textContent.includes('1.000 s extra')", nil),
		chromedp.Click("details:has(form[action='/place'])>summary", chromedp.ByQuery),
		chromedp.Evaluate("(()=>{let d=document.querySelector('select[name=target]');d.selectedIndex=0;d.dispatchEvent(new Event('change',{bubbles:true}))})()", nil),
		chromedp.Poll("document.querySelector('form[action=\\\"/place\\\"] [data-range-impact]').textContent.includes('replaces')", nil))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview changed a take")
	}
}
