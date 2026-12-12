//go:build browser

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func TestWorkspaceGoClientAuditionSession(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	original := storeHashes(t, s.path)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "session"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`[q("[data-session-info]").textContent,q("[data-session-status]").textContent,q("[data-pair-status]").textContent,q("[data-offset]").value].join(" / ")`, &state))
			t.Fatal(e, state)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	top := js(`q("[data-session]").scrollIntoView()`)
	dir := t.TempDir()
	open := func() {
		t.Helper()
		run(chromedp.Navigate(origin+pageURL(shotText(p, "id"), "audition", "", "")), browserReady(),
			js(`window.q=s=>document.querySelector(s);window.write=raw=>{let el=q("[data-timings]");el.value=raw;el.dispatchEvent(new Event("input"))};window.msg=()=>q("[data-session-status]").textContent`),
			click("[data-session] summary"))
	}
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir))
	open()
	run(click("[data-example-pair]"), poll(`!q("[data-session-download]").hidden`),
		click("[data-track=B] [data-listen]"), js(`write("1.5 | Verse\n7.5 | Hook\n13.5 | Return\n16.5 | Closing chord")`), click("[data-compare-cues] summary"),
		poll(`q("[data-pair-b]").options.length===2`), js(`for(const sel of ["[data-pair-a]","[data-pair-b]"]){q(sel).selectedIndex=1;q(sel).dispatchEvent(new Event("change"))}`),
		click("[data-pair-add]"), click("[data-align-takes]"), poll(`q("[data-offset]").value==="1.500" && !q("[data-session-download]").hidden`),
		click("[data-session-download]"))
	path := filepath.Join(dir, "song-comparison.json")
	var raw []byte
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		raw, e = os.ReadFile(path)
		if e == nil && len(raw) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, e := audition.DecodeSession(raw)
	if e != nil || len(data.Manual) != 1 || data.Manual[0].B.Label != "Hook" || data.B.Start != 1500 || strings.Contains(string(raw), "Crossing at Dawn") || strings.Contains(string(raw), "blob:") {
		t.Fatal("unexpected session", e)
	}
	bad := filepath.Join(dir, "mismatch.json")
	if e = os.WriteFile(bad, []byte(strings.Replace(string(raw), data.A.SHA256, strings.Repeat("f", 64), 1)), 0600); e != nil {
		t.Fatal(e)
	}
	pick := func(file string) chromedp.Action {
		return chromedp.SetUploadFiles("[data-session-file]", []string{file}, chromedp.ByQuery)
	}
	open()
	run(pick(path), poll(`msg().includes("First light.wav") && q("[data-session-apply]").hidden`),
		click("[data-example-pair]"), poll(`!q("[data-session-apply]").hidden`),
		pick(bad), poll(`msg().includes("differs") && q("[data-session-apply]").hidden`),
		pick(path), poll(`!q("[data-session-apply]").hidden`), click("[data-session-preview] summary"), top)
	snap("resume-audition")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("resume-audition-mobile")
	run(click("[data-track=B] [data-listen]"), poll(`q("[data-offset]").value==="0.000" && !q("[data-timings]").value.includes("Hook")`),
		click("[data-session-apply]"), poll(`q("[data-offset]").value==="1.500" && q("[data-timings]").value.includes("Hook") && !q("[data-session-undo]").hidden`),
		click("[data-compare-cues] summary"), poll(`q("[data-pair-status]").textContent.includes("7.500 s")`),
		click("[data-session-undo]"), poll(`q("[data-offset]").value==="0.000" && !q("[data-timings]").value.includes("Hook") && q("[data-pair-remove]").hidden`),
		pick(path), poll(`!q("[data-session-apply]").hidden`), click("[data-session-apply]"), js(`write("0 | A new idea")`),
		poll(`q("[data-session-undo]").hidden && q("[data-pair-remove]").hidden`),
		click("[data-track=A] [data-clear-track]"), poll(`q("[data-session-download]").hidden && !q("[data-session-download]").hasAttribute("href")`))
	if !reflect.DeepEqual(original, storeHashes(t, s.path)) {
		t.Fatal("resume changed files")
	}
}
