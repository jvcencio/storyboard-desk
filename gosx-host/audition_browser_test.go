//go:build browser

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientWaveform(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(a ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, a...); err != nil {
			var status string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`["wave-status","wave-clock","wave-left","wave-right"].map(k=>document.querySelector("[data-"+k+"]")?.textContent).join(" | ")`, &status))
			t.Fatal(err, status)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	top := js(`q("[data-wave]").scrollIntoView({block:"center"})`)
	run(chromedp.EmulateViewport(1410, 945), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.current=()=>q('#audition audio:not([hidden])');window.change=(s,n,e='change')=>{q(s).value=n;q(s).dispatchEvent(new Event(e))};window.pixel=(x,y)=>Array.from(q("[data-wave] canvas").getContext("2d").getImageData(x,y,1,1).data).join(',')`),
		click("[data-example-pair]"), poll(`current()?.duration===18 && !q('[data-track=B] [data-listen]').disabled`),
		click("[data-track=B] [data-listen]"), click("[data-wave] summary"),
		poll(`!q("[data-wave-controls]").hidden && q("[data-wave-status]").textContent.includes("River pulse")`),
		poll(`pixel(630,4)==="183,75,36,255" && pixel(787,215)==="35,89,145,255" && pixel(787,4)==="0,0,0,0"`),
		js(`change("[data-offset]",1.5)`), poll(`pixel(787,4)==="183,75,36,255"&&pixel(630,4)==="0,0,0,0"`),
		click("[data-cue-ms='7500']"), poll(`q('[data-wave-seek]').value==="7500"`), top)
	snap("waveform")
	run(js(`change("[data-wave-zoom]",2000)`), poll(`q("[data-wave-seek]").min==="6500" && q("[data-wave-seek]").max==="8499"`),
		click("[data-wave-nudge='+10']"), poll(`current().paused && current().currentTime===7.51`), click("[data-wave-move]"),
		poll(`q("[data-cue-ms='7510']") && !q("[data-cue-ms='7500']") && q("[data-timings]").value.includes("7.510 | Chorus") && !q("[data-wave-undo]").hidden`),
		click("[data-wave-undo]"), poll(`q("[data-cue-ms='7500']") && q("[data-timings]").value.includes("7.500 | Chorus") && current().currentTime===7.5`),
		click("[data-wave-nudge='+10']"), poll(`current().currentTime===7.51`), click("[data-wave-mark]"),
		poll(`q("[data-cue-ms='7510']") && q("[data-timings]").value.includes("7.510 | Marker")`),
		js(`change("[data-wave-seek]",6970,"input")`), poll(`current().currentTime===6.97&&q("[data-song-shot]").selectedIndex===1`),
		click("[data-wave-move]"), poll(`q('[data-wave-message]').textContent.includes("neighbors") && q("[data-cue-ms='7510']")`),
		click("[data-wave-nudge='-100']"), poll(`current().currentTime===6.87`),
		js(`current().muted=true`), click("[data-wave-play]"), poll(`!current().paused && Number(q('[data-wave-seek]').value)>7000`), click("[data-wave-play]"), poll(`current().paused`),
		chromedp.EmulateViewport(390, 844), top)
	snap("waveform-mobile")
	run(js(`change("[data-wave-seek]",7650,"input")`), click("[data-wave-move]"), poll(`!q("[data-wave-undo]").hidden`), click("[data-track=A] [data-listen]"), poll(`!q("[data-wave-controls]").hidden && q("[data-wave-status]").textContent.includes("First light") && q("[data-wave-undo]").hidden && q("[data-wave-move]").hidden`),
		click("[data-track=A] [data-clear-track]"), click("[data-track=B] [data-clear-track]"),
		poll(`q("[data-wave-controls]").hidden&&q("[data-wave-status]").textContent.includes("Select a take")`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("waveform changed the project")
	}
}

func TestWorkspaceGoClientAuditionTempo(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	var mu sync.Mutex
	var unexpected []string
	chromedp.ListenTarget(ctx, func(event any) {
		if r, ok := event.(*network.EventRequestWillBeSent); ok {
			u := r.Request.URL
			if r.Request.Method != "GET" || (!strings.HasPrefix(u, origin+"/") && !strings.HasPrefix(u, "blob:"+origin+"/") && !strings.HasPrefix(u, "data:")) || strings.Contains(u, "piano") {
				mu.Lock()
				unexpected = append(unexpected, r.Request.Method+" "+u)
				mu.Unlock()
			}
		}
	})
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
	snap := labScreens(t, ctx, false)
	top := js(`q("[data-tempo]").scrollIntoView()`)
	run(chromedp.EmulateViewport(1410, 960), network.Enable(), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.current=()=>q('#audition audio:not([hidden])');window.setBpm=n=>{q('[data-bpm]').value=n;q('[data-bpm]').dispatchEvent(new Event('input'))}`),
		click("[data-tempo] summary"), poll(`q('[data-bpm]').value==='80' && q('[data-tempo-fit]').textContent.includes('5 of 5')`),
		js(`setBpm(40.5)`), poll(`q('[data-tempo-track]').disabled && q('#tempo-brief').value==='' && q('[data-copy="tempo-brief"]').disabled`),
		click("[data-tempos] button"), chromedp.SendKeys("[data-tempo-style]", "Warm piano, brushed drums", chromedp.ByQuery),
		js(`const change=q('[data-tempo-accent]');change.selectedIndex=2;change.dispatchEvent(new Event('change'))`),
		poll(`['Warm piano','80 BPM','6.000 seconds','18.000 seconds'].every(v=>q('#tempo-brief').value.includes(v))&&!['First light','Crossing','glint','Ridge','/media/'].some(v=>q('#tempo-brief').value.includes(v))`),
		click("[data-tempo-track]"), poll(`current()?.duration===18 && current().src.startsWith('blob:') && q('[data-timings]').value.endsWith('15.000 | Bar 6')`),
		click("[data-cue-ms='6000']"), poll(`q('[data-song-shot]').selectedIndex===2 && !current().seeking`), top)
	snap("tempo-brief")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("tempo-brief-mobile")
	run(click("[data-wave] summary"), poll(`!q('[data-wave-controls]').hidden && q('[data-wave-status]').textContent.includes('80 BPM.wav')`), click("[data-wave] summary"))
	run(js(`current().muted=true;current().play()`), poll(`current().currentTime>6.1`),
		js(`current().pause();window.sourceA=current().src;setBpm(120)`), click("[data-tempo-track]"),
		poll(`!q('[data-track=B] [data-listen]').disabled`), click("[data-track=B] [data-listen]"),
		poll(`current().src!==sourceA && q('[data-current-cue]').textContent==='Bar 4'`),
		js(`window.sourceB=current().src`), click("[data-tempo-track]"), poll(`q('[data-tempo-status]').textContent.startsWith('Both takes') && current().src===sourceB`),
		click("[data-track=A] [data-listen]"), poll(`current().src===sourceA && q('[data-current-cue]').textContent==='Bar 3'`))
	mu.Lock()
	defer mu.Unlock()
	if len(unexpected) > 0 || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatalf("tempo left the tab or wrote data %v", unexpected)
	}
}

func TestWorkspaceGoClientCueReview(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	before := storeHashes(t, s.path)
	run := func(a ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, a...); e != nil {
			t.Fatal(e)
		}
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	run(chromedp.EmulateViewport(1410, 960), chromedp.Navigate(origin+pageURL(id, "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.batch=()=>q('[data-review-cues]')`),
		click(".audition-recordings summary"), click("[data-use-recording=A]"),
		poll(`!batch().hidden&&q('[data-timings]').value.includes("Crossing")`),
		js(`q('[data-saved-song]').selectedIndex=1`), click("[data-use-recording=B]"),
		poll(`!q('[data-track=B] [data-listen]').disabled`), click("[data-track=B] [data-listen]"),
		poll(`batch().hidden&&batch().elements.timings.value===""`),
		click("[data-track=A] [data-listen]"),
		js(`q('[data-timings]').value='bad';q('[data-timings]').dispatchEvent(new Event('input'))`), poll(`batch().hidden`),
		js(`q('[data-timings]').value="0 | Intro\n3.125 | Verse\n4.500 | Crossing\n6.375 | Chorus\n9.000 | Reprise\n13.250 | Bridge\n20 | Last breath";q('[data-timings]').dispatchEvent(new Event('input'))`),
		js(`q('[data-offset]').value=1.5;q('[data-offset]').dispatchEvent(new Event('change'))`),
		poll(`!batch().hidden&&batch().target==="_blank"&&batch().elements.timings.value.includes("Chorus")`),
		click("[data-review-cues] button"))
	var found bool
	for limit := time.Now().Add(5 * time.Second); time.Now().Before(limit) && !found; {
		targets, e := chromedp.Targets(ctx)
		if e != nil {
			t.Fatal(e)
		}
		for _, target := range targets {
			if !strings.HasPrefix(target.URL, origin+"/review-cues") {
				continue
			}
			found = true
			page, closePage := chromedp.NewContext(ctx, chromedp.WithTargetID(target.TargetID))
			defer closePage()
			review := func(a ...chromedp.Action) {
				t.Helper()
				if err := chromedp.Run(page, a...); err != nil {
					t.Fatal(err)
				}
			}
			top := js(`document.querySelector("#cue-review").scrollIntoView()`)
			review(browserReady(), chromedp.EmulateViewport(1410, 930), browserText("#cue-review h3", "Dawn final.wav · 3 new cues · 4 skipped"),
				poll(`document.querySelector('.cue-new span:nth-child(3)').textContent.includes('020 · At the crossing +3.250 s')`), top)
			review(click("[data-choose-cues=none]"), poll(`document.querySelector('#cue-review button[type=submit]').disabled`),
				click("[data-choose-cues=all]"), click(".cue-new input[value='20000']"), browserText("#cue-review button[type=submit]", "Add 2 cues to this lab board"), top)
			snap := labScreens(t, page, false)
			snap("cue-review")
			review(chromedp.EmulateViewport(390, 844), top)
			snap("cue-review-mobile")
			if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
				t.Fatal("preview changed stored data")
			}
			review(click("#cue-review form button"), chromedp.WaitVisible("#episode", chromedp.ByQuery), browserReady(), poll(`document.querySelector('#episode').textContent.includes("Chorus")`))
			break
		}
		if !found {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if !found {
		t.Fatal("no preview tab")
	}
	run(poll(`q('[data-timings]').value.includes("Chorus") && Number(q('[data-offset]').value)===1.5`))
	after, e := s.Load(id)
	if e != nil || documentRevision(after) != documentRevision(p)+1 || len(list(after, "music_cues")) != len(list(p, "music_cues"))+2 || strings.Contains(string(after["music_cues"]), "Last breath") {
		t.Fatal("cue batch", e)
	}
}

func TestWorkspaceGoClientSavedSongs(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	p = versionFixture(t, s, p)
	before := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	id := shotText(p, "id")
	inspect, inspectorURL := editorBrowser(t, &workspaceHandler{store: reader, csrf: "test"})
	if e = chromedp.Run(inspect, chromedp.Navigate(inspectorURL+pageURL(id, "music", "", "")+"#recordings"), browserReady(), chromedp.Click("#recordings details:last-of-type summary", chromedp.ByQuery), chromedp.Evaluate("document.querySelector('#recordings').scrollIntoView()", nil)); e != nil {
		t.Fatal(e)
	}
	labScreens(t, inspect, true)("song-history")
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	ready := func(e string) chromedp.Action {
		return chromedp.Poll(e, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	top := chromedp.Evaluate("document.querySelector('#audition').scrollIntoView()", nil)
	run(chromedp.EmulateViewport(1410, 1050), chromedp.Navigate(origin+pageURL(id, "audition", "", "")+"#audition"), browserReady(),
		chromedp.Evaluate(`window.q=s=>document.querySelector(s);window.current=()=>q('#audition audio:not([hidden])')`, nil),
		ready(`!document.querySelector('#audition audio[src]') && !performance.getEntriesByType("resource").some(r=>r.name.endsWith(".wav"))`),
		click(".audition-recordings summary"), click("[data-use-recording=A]"),
		ready(`current()?.duration===21 && q("[data-timings]").value==="4.500 | Crossing"`),
		chromedp.Evaluate(`q("[data-saved-song]").selectedIndex=1`, nil), click("[data-use-recording=B]"),
		ready(`!q("[data-track=B] [data-listen]").disabled && current()?.duration===21`),
		click("[data-track=B] [data-listen]"), ready(`current()?.duration===18&&q("[data-cue-ms='6000']")?.textContent.includes("Verse 02 / Over the ridge")&&!q("[data-timings]").value.includes("Crossing")`),
		click("[data-cue-ms='6000']"), ready(`q("[data-song-shot]").selectedIndex===2 && !current().seeking`), top)
	snap := labScreens(t, ctx, false)
	snap("saved-songs")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("saved-songs-mobile")
	run(click("[data-track=A] [data-listen]"), ready(`current()?.duration===21&&current().currentTime===6&&q("[data-current-cue]").textContent==="Crossing"`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("versions changed project files")
	}
}

func TestWorkspaceGoClientAuditionMaster(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, true)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	wav := labScores["/lab-audio/first-light.wav"]()
	p, e = s.ImportMedia(id, "", "soundtrack", "First light.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.MusicCue(id, documentRevision(p), "Crossing", 6, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	hasClip := selectedAsset(list(p, "shots")[0], "clip") != nil
	if !hasClip && os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
		t.Fatal("missing sample clip")
	}
	tmp := t.TempDir()
	same, other := filepath.Join(tmp, "Also first light.wav"), filepath.Join(tmp, "River pulse.wav")
	for name, data := range map[string][]byte{same: wav, other: labScores["/lab-audio/river-pulse.wav"]()} {
		if e = os.WriteFile(name, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	snap := labScreens(t, ctx, false)
	wait := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(6*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	run(chromedp.EmulateViewport(1410, 1000), chromedp.Navigate(origin+pageURL(id, "readiness", "", "")+"#readiness"), browserReady(),
		chromedp.Evaluate(`document.querySelector("#readiness").scrollIntoView()`, nil))
	snap("master-coverage")
	resp, e := chromedp.RunResponse(ctx, click("#song-coverage a[href*='listen=master']"))
	if e != nil || resp == nil || resp.Status != 200 {
		t.Fatalf("open current recording: %v %v", resp, e)
	}
	top := chromedp.Evaluate(`document.querySelector("#audition").scrollIntoView()`, nil)
	run(browserReady(), chromedp.Evaluate(`window.q=s=>document.querySelector(s);window.a=q("[data-transport] audio")`, nil),
		wait(`a.paused && a.duration===18 && q("[data-timings]").value==="6.000 | Crossing" && q("[data-track=B] [data-listen]").disabled`))
	if hasClip {
		if err := chromedp.Run(ctx, wait(`q("[data-motion-toggle]").checked && !q("[data-song-video]").hidden && q("[data-song-video]").paused`)); err != nil {
			var details string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const v=q("[data-song-video]");return JSON.stringify([q("[data-motion-toggle]").checked,q("[data-motion-status]").textContent,v.readyState,v.hidden,v.paused,v.duration,v.currentTime,v.networkState,v.error?.message])})()`, &details))
			t.Fatal(err, details)
		}
	}
	run(top)
	snap("master-audition")
	pickB := func(name string) chromedp.Action {
		return chromedp.SetUploadFiles("[data-track=B] input", []string{name}, chromedp.ByQuery)
	}
	run(pickB(same), wait(`!q("[data-same-recording]").hidden`), chromedp.EmulateViewport(390, 844),
		chromedp.Evaluate(`q(".audition-pair").scrollIntoView()`, nil))
	snap("master-duplicate-mobile")
	run(click("[data-track=B] [data-clear-track]"), wait(`q("[data-same-recording]").hidden`),
		pickB(other), click("[data-session] summary"), wait(`!q("[data-track=B] [data-listen]").disabled && !q("[data-session-download]").hidden && q("[data-same-recording]").hidden`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("audition changed saved files")
	}
}

func TestWorkspaceGoClientAuditionDraft(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	snap := labScreens(t, ctx, false)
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
	top := js(`q('[data-song-draft]').scrollIntoView()`)
	dir := t.TempDir()
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.draft=()=>q('[data-draft-form] [name=template]').value`),
		click("[data-example-pair]"), poll(`!q("[data-timings]").disabled`), click("[data-song-draft] summary"), click("[data-plan-shots]"),
		poll(`JSON.parse(draft()).shots.length===4 && !draft().includes("Chorus") && !draft().includes("First light") && !draft().includes("Crossing at Dawn")`),
		browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir), click("[data-draft-download]"))
	var raw []byte
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		raw, e = os.ReadFile(filepath.Join(dir, "song-timing-template.json"))
		if e == nil && len(raw) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	empty, err := decodeDocument(string(raw))
	if e != nil || err != nil || shotText(empty, "template_kind") != "storyboard-project-v1" || len(list(empty, "shots")) != 4 || strings.Contains(string(raw), "Chorus") {
		t.Fatal("invalid download", err, e)
	}
	run(click(".draft-guides>summary"), poll(`q("[data-guide-csv]").href && q("[data-guide-srt]").href`),
		click("[data-with-labels]"), poll(`q('[data-plan-result]').hidden && !draft() && !q('[data-draft-download]').hasAttribute('href') && !q("[data-guide-csv]").hasAttribute("href") && !q("[data-guide-srt]").hasAttribute("href")`),
		js(`q('[data-timings]').value="0 | Opening\n1 | The road\n3.125 | Chorus\n9 | Return\n15 | Closing chord";q('[data-timings]').dispatchEvent(new Event('input'))`),
		click("[data-plan-shots]"), poll(`JSON.parse(draft()).shots[0].duration===3.125 && draft().includes("Chorus")`), top)
	snap("audition-draft")
	for _, guide := range []struct{ key, name, contains string }{
		{"csv", "shot-list.csv", "3.125 s · Chorus"}, {"srt", "shot-numbers.srt", "00:00:03,125 --> 00:00:09,000\r\nShot 020"},
	} {
		run(click("[data-guide-" + guide.key + "]"))
		var contents []byte
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			contents, e = os.ReadFile(filepath.Join(dir, guide.name))
			if e == nil && len(contents) > 0 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !strings.Contains(string(contents), guide.contains) || strings.Contains(string(contents), "Crossing at Dawn") || guide.key == "srt" && strings.Contains(string(contents), "Chorus") {
			t.Fatal(guide.name, string(contents), e)
		}
	}
	run(chromedp.EmulateViewport(390, 844), top)
	snap("audition-draft-mobile")
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview or download changed storage")
	}
	run(click("[data-song-draft] [data-draft-form] button"), poll(`q('[data-song-draft]').open && draft().includes('Chorus')`))
	var created ProjectDocument
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		projects, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, project := range projects {
			if shotText(project, "id") != id {
				created = project
			}
		}
		if created != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	shots := list(created, "shots")
	if len(shots) != 4 || documentRevision(created) != 1 || !boolean(created, "music_video") || object(created, "soundtrack") != nil || shotText(shots[1], "title") != "Chorus" || number(shots[0], "duration") != 3.125 || !strings.Contains(shotText(shots[0], "sound"), "The road") || shotText(shots[0], "id") == shotText(list(p, "shots")[0], "id") {
		t.Fatal("could not create an independent timed board")
	}
	after := storeHashes(t, s.path)
	if len(after) != len(before)+1 {
		t.Fatalf("expected exactly one new file. Before %d, after %d", len(before), len(after))
	}
	for path, sum := range before {
		if after[path] != sum {
			t.Fatalf("changed %s", path)
		}
	}
}

func TestWorkspaceGoClientAuditionMotion(t *testing.T) {
	s := testStore(t)
	s.lab = true
	s.settings = &AppSettings{DataDir: s.path}
	p, e := seedLab(s, true)
	if e != nil {
		t.Fatal(e)
	}
	shots := list(p, "shots")
	id := shotText(p, "id")
	first, second := selectedAsset(shots[0], "clip"), selectedAsset(shots[1], "clip")
	if first == nil || second == nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal("motion preview needs both clips")
		}
		t.Skip("needs FFmpeg")
	}
	if _, e = s.TrimClip(id, shotText(shots[0], "id"), shotText(first, "id"), documentRevision(p), .375, 1.625, 2); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	snap := labScreens(t, ctx, false)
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
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.audio=()=>q('#audition audio:not([hidden])');window.clip=q('[data-song-video]')`),
		click("[data-example-pair]"), poll(`audio()?.duration===18 && !clip.src && !q('[data-track=B] [data-listen]').disabled`),
		click("[data-motion-toggle]"), poll(`clip.muted && !clip.hidden && clip.paused && Math.abs(clip.currentTime-.375)<.01`),
		js(`window.first=clip.src; audio().play()`),
		poll(`audio().currentTime>.3 && !clip.paused && Math.abs(clip.currentTime-audio().currentTime-.375)<.15`),
		poll(`audio().currentTime>1.25 && clip.hidden && clip.paused && q('[data-motion-status]').textContent.includes('ended before cut')`),
		js(`audio().currentTime=2.9`),
		poll(`audio().currentTime>3.2 && !clip.hidden && !clip.paused && clip.src!==window.first && Math.abs(clip.currentTime-audio().currentTime+3)<.18`),
		js(`audio().pause();audio().currentTime=3.5`), poll(`clip.paused && Math.abs(clip.currentTime-.5)<.01`),
		click("[data-track=B] [data-listen]"), poll(`audio().duration===19.5 && clip.paused && !clip.hidden && audio().currentTime===3.5`),
		js(`q('#audition').scrollIntoView()`))
	snap("audition-motion")
	run(js(`audio().currentTime=6.5`), poll(`clip.hidden && !clip.src && q("[data-motion-status]").textContent==="No timed clip"`),
		js(`audio().currentTime=.1`), poll(`!clip.hidden && clip.src===window.first`),
		click("[data-motion-toggle]"), poll(`clip.hidden && clip.paused && !clip.src && !q("[data-song-art]").hidden`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("motion preview changed the board")
	}
}

func TestWorkspaceGoClientSongAuditions(t *testing.T) {
	s := testStore(t)
	s.lab = true
	s.settings = &AppSettings{DataDir: s.path}
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	wave, mp3, bad := filepath.Join(dir, "Valley.wav"), filepath.Join(dir, "Ridge.mp3"), filepath.Join(dir, "Broken.mp3")
	data, e := runMedia(10*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "anullsrc=sample_rate=44100:channel_layout=mono", "-t", "10", "-f", "mp3", "pipe:1")
	if e != nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal(e)
		}
		t.Skip("needs FFmpeg MP3 encoder")
	}
	for file, content := range map[string][]byte{wave: fixtureWAV(20), mp3: data, bad: []byte("broken media")} {
		if e = os.WriteFile(file, content, 0600); e != nil {
			t.Fatal(e)
		}
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "lab"})
	var mu sync.Mutex
	var unexpected []string
	chromedp.ListenTarget(ctx, func(event any) {
		if r, ok := event.(*network.EventRequestWillBeSent); ok {
			u := r.Request.URL
			if r.Request.Method != "GET" || (!strings.HasPrefix(u, origin+"/") && !strings.HasPrefix(u, "blob:"+origin+"/") && !strings.HasPrefix(u, "data:")) || strings.Contains(u, "Valley.wav") || strings.Contains(u, "Ridge.mp3") {
				mu.Lock()
				unexpected = append(unexpected, r.Request.Method+" "+u)
				mu.Unlock()
			}
		}
	})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	snap := labScreens(t, ctx, false)
	js := func(s string) chromedp.Action { return chromedp.Evaluate(s, nil) }
	until := func(s string) chromedp.Action {
		return chromedp.Poll(s, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	file := func(take, name string) chromedp.Action {
		return chromedp.SetUploadFiles("[data-track="+take+"] input", []string{name}, chromedp.ByQuery)
	}
	top := js("document.querySelector('#audition').scrollIntoView()")
	run(chromedp.EmulateViewport(1410, 920), network.Enable(), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s); window.change=(selector,v,type="change")=>{q(selector).value=v;q(selector).dispatchEvent(new Event(type,{bubbles:true}))};window.current=()=>q('#audition audio:not([hidden])')`),
		until(`q("[data-song-art]").naturalWidth>0`), top)
	snap("audition-empty")
	run(click("[data-example-pair]"),
		until(`current()?.duration===18 && !q("[data-track=B] [data-listen]").disabled && current().paused`),
		click("[data-track=B] [data-listen]"), until(`current()?.duration===19.5 && q("[data-cue-ms='7500'] span").textContent.includes("030 · A glint of water +1.500 s")`),
		click("[data-cue-ms='7500']"), click(".audition-match summary"),
		js(`change("[data-match-cut] select","2")`), click("[data-match-here]"),
		until(`q("[data-offset]").valueAsNumber===1.5&&q("[data-cue-ms='7500'] span").textContent.includes("030 · A glint of water +0.000 s")&&current().currentTime===7.5`),
		click(".audition-match summary"), top)
	snap("audition-example")
	for path, score := range labScores {
		if err := os.WriteFile(filepath.Join("../build/verification/lab", filepath.Base(path)), score(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run(click("[data-track=A] [data-listen]"), until(`current().currentTime===6&&q("[data-current-cue]").textContent==="Chorus" && q("[data-example-pair]").hidden`),
		click("[data-track=B] [data-clear-track]"), click("[data-track=A] [data-clear-track]"),
		until(`!current() && !q("[data-example-pair]").hidden`))
	run(file("A", wave), until(`current() && current().duration===20`), file("B", mp3), until(`!q("[data-track=B] [data-listen]").disabled`),
		js(`change("[data-offset]","0.250"); change("[data-timings]","0 | Intro\n3.250 | Chorus\n[00:06.000]Bridge","input")`),
		until(`q("[data-cue-ms='3250'] span")?.textContent.includes("020 · The pass +0.000 s")`), click("[data-cue-ms='3250']"),
		until(`q("[data-song-shot]").selectedIndex===1 && current().currentTime===3.25 && q("[data-current-cue]").textContent==="Chorus"`), top)
	run(browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir), until(`q('[data-audio-match]').textContent.includes("fingerprint")`), click("[data-cue-sheet]"))
	var csv []byte
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		csv, e = os.ReadFile(filepath.Join(dir, "cue-sheet-A.csv"))
		if e == nil && len(csv) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(string(csv), "Valley.wav,0.250,3.250,Chorus,3.000,20,The pass,0.000,In picture") || strings.Count(string(csv), fmt.Sprintf("%x", sha256.Sum256(fixtureWAV(20)))) != 3 {
		t.Fatalf("download mismatch %s %v", csv, e)
	}
	run(top)
	snap("audition")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("audition-mobile")
	run(click("[data-wave] summary"), until(`!q('[data-wave-controls]').hidden&&q('[data-wave-status]').textContent.includes('Valley.wav')`))
	run(chromedp.EmulateViewport(1410, 920), js(`window.sheet=q("[data-cue-sheet]").href;window.takeA=current();window.takeA.play()`),
		until(`current().currentTime>3.4 && !current().paused`),
		click("[data-track=B] [data-listen]"),
		until(`window.takeA.paused && current().paused && current()!==window.takeA && Math.abs(current().currentTime-window.takeA.currentTime+.25)<.03 && !q("[data-timings]").value && q("[data-cue-sheet]").hidden`))

	run(until(`!q('[data-wave-controls]').hidden&&q('[data-wave-status]').textContent.includes('Ridge.mp3')`), click("[data-wave] summary"), js(`change("[data-song-shot]","2")`), until(`Math.abs(current().currentTime-6)<.01`), click("[data-start-here]"),
		until(`q("[data-offset]").valueAsNumber===6 && q("[data-song-shot]").selectedIndex===0`),
		js(`change("[data-offset]","25")`), until(`q("[data-offset]").valueAsNumber===6 && q("[data-song-status]").textContent.includes("previous start")`),
		js(`change("[data-timings]","0 | Intro\n11 | Too late","input")`), until(`q("[data-cue-error]").textContent.includes("Line 2") && q("[data-cue-sheet]").hidden`),
		js(`change("[data-timings]","0 | Intro\n6.5 | <img src=broken>","input"); change("[data-song-shot]","5")`),
		until(`q("[data-song-status]").textContent.includes("does not cover") && !q("[data-cue-list] img") && q("[data-cue-ms='0'] span").textContent==="Before picture"`),
		click("[data-track=A] [data-listen]"), until(`current()===window.takeA && q("[data-offset]").valueAsNumber===.25 && q("[data-cue-ms='3250']") && !q("[data-cue-sheet]").hidden && q("[data-cue-sheet]").href!==window.sheet`),
		js(`current().currentTime=4.875`), until(`!current().seeking`), click("[data-mark-cue]"),
		until(`q("[data-timings]").value.includes("4.875 | Marker") && q("[data-cue-ms='4875']")`),
		click("[data-mark-cue]"), until(`q("[data-cue-error]").textContent.includes("already")`),
		click("[data-cue-ms='6000']"), click(".audition-match summary"),
		js(`change("[data-match-cut] select","3")`), click("[data-match-here]"),
		until(`q("[data-match-status]").textContent.includes("earlier shot") && q("[data-offset]").valueAsNumber===.25`),
		js(`change("[data-match-cut] select","1")`), click("[data-match-here]"),
		until(`q("[data-offset]").valueAsNumber===3 && current().currentTime===6 && q("[data-cue-ms='6000'] span").textContent.includes("020 · The pass +0.000 s")`), top)
	snap("audition-match")
	chooseSheet := func(name string) chromedp.Action {
		return chromedp.SetUploadFiles("[data-cue-file]", []string{filepath.Join(dir, name)}, chromedp.ByQuery)
	}
	if e = os.WriteFile(filepath.Join(dir, "lyrics.lrc"), []byte("[00:00.25]Opening\n[00:04.80]Chorus"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "phrases.srt"), []byte("1\n00:00:01,250 --> 00:00:02,130\nA path\nthrough snow\n\n2\n00:00:09,000 --> 00:00:10,100\nFirst light\n"), 0600); e != nil {
		t.Fatal(e)
	}
	run(js(`change("[data-song-shot]","4")`), until(`current().currentTime===15 && q("[data-song-art]").hidden && !q("[data-song-gap]").hidden`),
		click(".cue-import summary"), chooseSheet("cue-sheet-A.csv"),
		until(`!q("[data-apply-cues]").hidden && q("[data-import-status]").textContent.includes("Audio matches") && q("[data-import-status]").textContent.includes("3 cues") && q("[data-offset]").valueAsNumber===3 && q("[data-cue-ms='4875']")`),
		js(`q(".audition-cues").scrollIntoView()`))
	snap("cue-import")
	run(chooseSheet("phrases.srt"), until(`q("[data-import-lines]").textContent.includes("A path through snow") && q("[data-import-lines]").textContent.includes("Before picture") && q("[data-import-lines]").textContent.includes("030 · A glint of water +0.000 s") && q("[data-cue-ms='4875']")`), js(`q(".audition-cues").scrollIntoView()`))
	snap("import-phrases")
	run(click("[data-apply-cues]"), until(`q("[data-cue-ms='9000']") && !q("[data-undo-import]").hidden && q("[data-offset]").valueAsNumber===3`), click("[data-undo-import]"),
		until(`q("[data-cue-ms='4875']") && q("[data-undo-import]").hidden && q("[data-offset]").valueAsNumber===3`), chooseSheet("cue-sheet-A.csv"), until(`!q("[data-apply-cues]").hidden`))
	run(click("[data-apply-cues]"), until(`q("[data-offset]").valueAsNumber===.25 && !q("[data-cue-ms='4875']") && q("[data-cue-ms='3250'] span").textContent.includes("020 · The pass +0.000 s")`),
		click("[data-undo-import]"), until(`q("[data-offset]").valueAsNumber===3 && q("[data-cue-ms='4875']")`), chooseSheet("cue-sheet-A.csv"), until(`!q("[data-apply-cues]").hidden`), click("[data-apply-cues]"),
		chooseSheet("lyrics.lrc"), until(`!q("[data-apply-cues]").hidden`),
		click("[data-track=B] [data-listen]"), until(`q("[data-apply-cues]").hidden`),
		chooseSheet("cue-sheet-A.csv"), until(`q("[data-import-status]").textContent.includes("different filename") && q("[data-apply-cues]").hidden && q("[data-offset]").valueAsNumber===6`),
		chooseSheet("lyrics.lrc"), until(`!q("[data-apply-cues]").hidden`), click("[data-apply-cues]"),
		until(`q("[data-cue-ms='4800']") && q("[data-offset]").valueAsNumber===6`), click("[data-track=A] [data-listen]"),
		click("[data-track=B] [data-clear-track]"))
	alternate := filepath.Join(t.TempDir(), "Valley.wav")
	changed := fixtureWAV(20)
	changed[150] ^= 1
	if e = os.WriteFile(alternate, changed, 0600); e != nil {
		t.Fatal(e)
	}
	run(file("B", alternate), until(`!q("[data-track=B] [data-listen]").disabled`), click("[data-track=B] [data-listen]"),
		until(`current().duration===20 && !q('[data-cue-file]').disabled`), chooseSheet("cue-sheet-A.csv"),
		until(`q("[data-import-status]").textContent.includes("audio differs") && q("[data-apply-cues]").hidden && !q('[data-timings]').value`),
		click("[data-track=B] [data-clear-track]"), file("B", bad),
		until(`q("[data-track=B] [data-fit]").textContent.includes("Can’t play") && current()===window.takeA`),
		click("[data-track=A] [data-clear-track]"), until(`!current() && q("[data-timings]").disabled && !q("[data-cue-sheet]").hasAttribute("href") && !q("[data-current-cue]").textContent`))
	mu.Lock()
	defer mu.Unlock()
	if len(unexpected) > 0 {
		t.Errorf("unexpected request %s", unexpected[0])
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("song auditions changed the project")
	}
}
