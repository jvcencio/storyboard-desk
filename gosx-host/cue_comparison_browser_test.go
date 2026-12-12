//go:build browser

package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientCompareCueTiming(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`JSON.stringify({hint:q("[data-compare-help]").textContent,msg:q("[data-alignment-preview]").textContent,start:q("[data-offset]").value,edit:q("[data-listening]").textContent,anchor:q("[data-anchor-cue]").value})`, &state))
			t.Fatal(e, state)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	top := js(`q("[data-compare-cues]").scrollIntoView()`)
	dir := t.TempDir()
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.change=(s,v)=>{q(s).value=v;q(s).dispatchEvent(new Event("change"))};window.cues=t=>{q("[data-timings]").value=t;q("[data-timings]").dispatchEvent(new Event("input"))};window.start=()=>q("[data-offset]").value;window.msg=()=>q("[data-alignment-preview]").textContent`),
		click("[data-compare-cues] summary"), poll(`q("[data-compare-result]").hidden`),
		click("[data-example-pair]"), poll(`q("[data-anchor-cue]").options.length===4 && msg().includes("4 of 4")`),
		js(`change("[data-anchor-cue]","1");change("[data-adjust-take]","A")`),
		poll(`q("[data-align-takes]").disabled && msg().includes("outside take A")`),
		js(`change("[data-adjust-take]","B")`),
		poll(`!q("[data-align-takes]").disabled && msg().includes("1.500 s in B") && msg().includes("Shot 030")`),
		click("[data-align-takes]"), poll(`!q("[data-undo-alignment]").hidden && q("[data-track=A] [aria-pressed=true]") && start()==="0.000" && q("[data-song-shot]").selectedIndex===2`),
		click("[data-track=B] [data-listen]"), poll(`start()==="1.500" && msg().includes("4 of 4")`),
		click("[data-undo-alignment]"), poll(`start()==="0.000" && q("[data-undo-alignment]").hidden`),
		js(`cues(q("[data-timings]").value.replace("16.500","16.625"))`),
		poll(`msg().includes("3 of 4") && q("[data-align-rows]").textContent.includes("After · B 0.125 s later")`), top)
	snap("cue-comparison")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("cue-comparison-mobile")
	run(click("[data-align-takes]"), poll(`start()==="1.500" && msg().includes("3 of 4")`), click("[data-compare-download]"))
	var raw []byte
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		raw, e = os.ReadFile(filepath.Join(dir, "cue-comparison.csv"))
		if e == nil && len(raw) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	report, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if e != nil || err != nil || len(report) != 5 || report[2][1] != "Chorus" || report[2][10] != "0.000" || report[4][10] != "0.125" {
		t.Fatal(report, e, err)
	}
	run(js(`cues(q("[data-timings]").value+"\n18.700 | Chorus")`),
		poll(`q("[data-undo-alignment]").hidden && q("[data-anchor-cue]").options.length===3 && !q("[data-align-rows]").textContent.includes("Chorus")`),
		js(`cues("Invalid")`), poll(`q("[data-compare-result]").hidden && !q("[data-compare-download]").hasAttribute("href")`),
		click("[data-track=B] [data-clear-track]"), poll(`q("[data-compare-result]").hidden`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("compared takes wrote data")
	}
}

func TestWorkspaceGoClientManualCuePairs(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "pairs"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`[q("[data-compare-help]").textContent,q("[data-pair-status]").textContent,q("[data-alignment-preview]").textContent,q("[data-offset]").value].join(" / ")`, &state))
			t.Fatal(e, state)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(4*time.Second))
	}
	top := js(`q("[data-compare-cues]").scrollIntoView()`)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")), browserReady(),
		js(`window.q=s=>document.querySelector(s); window.write=raw=>{const el=q("[data-timings]");el.value=raw;el.dispatchEvent(new Event("input"))};window.choose=(a,b)=>{for(const [s,v] of [["[data-pair-a]",a],["[data-pair-b]",b]]){q(s).value=v;q(s).dispatchEvent(new Event("change"))}};window.links=()=>q("[data-anchor-cue]").options.length`),
		click("[data-example-pair]"), poll(`!q("[data-hear-both]").disabled`),
		js(`write("2 | Chorus\n6 | Chorus\n11 | Outro")`), click("[data-track=B] [data-listen]"),
		js(`write("3.5 | Hook\n7.5 | Hook\n13 | End")`),
		click("[data-compare-cues] summary"), poll(`links()===0 && q("[data-pair-a]").options.length===4 && q("[data-pair-add]").disabled`),
		js(`choose("6000","7500")`), click("[data-pair-add]"), poll(`links()===1 && q("[data-alignment-preview]").textContent.includes("1.500 s in B") && q("[data-offset]").value==="0.000" && q("[data-pair-a]").options.length===3`),
		js(`choose("2000","3500")`), click("[data-pair-add]"), poll(`links()===2 && q("[data-anchor-cue]").selectedIndex===0 && q("[data-pair-status]").textContent.includes("2.000 s")`), top)
	snap("pair-choruses")
	run(click("[data-wave] summary"), poll(`!q("[data-wave-controls]").hidden`), click("[data-cue-ms='7500']"),
		js(`window.scopeTo=v=>{const s=q("[data-wave-scope]");s.value=v;s.dispatchEvent(new Event("change"))};scopeTo('all')`),
		click("[data-wave-nudge='+100']"), poll(`q("[data-wave-preview]").textContent.includes("3 cues · 100 ms later") && q("[data-offset]").value==="0.000"`),
		js(`q("[data-wave]").scrollIntoView({block:"center"})`))
	snap("shift-lyrics")
	run(click("[data-wave-move]"), poll(`links()===2 && q("[data-pair-status]").textContent.includes("3.600 s") && q("[data-cue-ms='7600']") && q("[data-cue-ms='13100']")`),
		click("[data-wave-undo]"), poll(`links()===2 && q("[data-pair-status]").textContent.includes("3.500 s") && q("[data-cue-ms='7500']") && q("[data-wave-scope]").value==="one"`),
		js(`scopeTo("rest")`), click("[data-wave-nudge='-100']"), poll(`q("[data-wave-preview]").textContent.includes("2 cues · 100 ms earlier")`),
		click("[data-wave-move]"), poll(`links()===2 && q("[data-cue-ms='3500']") && q("[data-cue-ms='7400']") && q("[data-cue-ms='12900']")`),
		click("[data-wave-undo]"), poll(`links()===2 && q("[data-cue-ms='7500']")`),
		js(`scopeTo("all");const s=q("[data-wave-seek]");s.value=200;s.dispatchEvent(new Event("input"))`),
		poll(`q("[data-wave-move]").disabled && q("[data-wave-preview]").textContent.includes("before the recording") && q("[data-cue-ms='3500']")`),
		click("[data-wave] summary"), top)
	run(chromedp.EmulateViewport(390, 844), top)
	snap("pair-choruses-mobile")
	run(click("[data-align-takes]"), poll(`q("[data-offset]").value==="1.500" && links()===2 && !q("[data-undo-alignment]").hidden`),
		click("[data-compare-cues] summary"), poll(`links()===0`), click("[data-compare-cues] summary"), poll(`links()===2`),
		click("[data-pair-remove]"), poll(`links()===1 && q("[data-offset]").value==="1.500"`),
		click("[data-pair-remove]"), poll(`links()===0 && q("[data-compare-result]").hidden && !q("[data-undo-alignment]").hidden && !q("[data-compare-download]").hasAttribute("href")`),
		click("[data-undo-alignment]"), poll(`q("[data-offset]").value==="0.000" && q("[data-undo-alignment]").hidden`),
		js(`choose("6000","7500")`), click("[data-pair-add]"), poll(`links()===1`),
		js(`write("3.5 | Hook\n7.7 | Hook\n13 | End")`), poll(`links()===0 && q("[data-pair-remove]").hidden && q("[data-pair-b]").options[2].value==="7700"`),
		click("[data-track=A] [data-clear-track]"), poll(`q("[data-manual-pairs]").hidden && !q("[data-pair-b]").options.length`))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("pairing edited the board")
	}
}

func TestWorkspaceGoClientLongCueComparison(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "long"})
	var ms []float64
	if e = chromedp.Run(ctx, chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")), browserReady(),
		chromedp.Click("[data-example-pair]", chromedp.ByQuery),
		chromedp.Poll(`!document.querySelector("[data-hear-both]").disabled`, nil),
		chromedp.Evaluate(`(()=>{
		  const q=s=>document.querySelector(s),editor=q("[data-timings]"),data=Array.from({length:500},(_,i)=>(i*.03).toFixed(3)+" | Phrase "+i).join("\n")
		  const write=txt=>{editor.value=txt;editor.dispatchEvent(new Event("input"))}
		  write(data);q("[data-track=B] [data-listen]").click();write(data)
		  q("[data-compare-cues]").open=true
		})()`, nil), chromedp.Poll(`document.querySelector("[data-anchor-cue]").options.length===500`, nil),
		chromedp.Evaluate(`(()=>{
		   const q=s=>document.querySelector(s),editor=q("[data-timings]"),before=editor.value
		   const result=[]
		   for(let i=0;i<4;i++){
		     let t=performance.now()
		     editor.value=i%2===0?before+"A":before
		     editor.dispatchEvent(new Event("input"))
		     result.push(performance.now()-t)
		   }
		   return result
		})()`, &ms),
		chromedp.Poll(`document.querySelector("[data-anchor-cue]").options.length===500 && document.querySelector("[data-align-rows]").textContent.includes("Phrase 499") && document.querySelector("[data-compare-download]").hasAttribute("href")`, nil, chromedp.WithPollingTimeout(5*time.Second))); e != nil {
		t.Fatal(e)
	}
	t.Logf("500 cues per take, milliseconds in four input handlers: %.1f", ms)
}
