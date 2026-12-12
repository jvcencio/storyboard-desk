//go:build browser

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientVerifiedCopies(t *testing.T) {
	s := testStore(t)
	p := matchingFixture(t, s)
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: reader})
	snap := labScreens(t, ctx, true)
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click("#file-checks "+sel, chromedp.ByQuery) }
	dir := t.TempDir()
	top := chromedp.Evaluate(`document.querySelector("#file-checks").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(id, "readiness", "", "")+"#file-checks"), browserReady(), click("summary"), click("a[href*='check=hashes']"),
		browserText(".matching-sources summary", "Identical contents · 3 files in 1 group"), click(".matching-sources summary"),
		chromedp.Poll(`document.querySelectorAll(".matching-sources article a").length===3 && !document.querySelector(".file-problem")`, nil, chromedp.WithPollingTimeout(5*time.Second)), top)
	snap("verified-copies")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("verified-copies-mobile")
	run(click(".matching-sources a[download]"))
	var data []byte
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
		data, e = os.ReadFile(filepath.Join(dir, "matching-source-paths.csv"))
		if e == nil && len(data) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(string(data), "binned") || strings.Count(string(data), "media/") != 3 || strings.Contains(string(data), s.path) {
		t.Fatal("wrong export", e)
	}
	run(click("[data-dismiss-check]"), chromedp.Poll(`!document.querySelector(".matching-sources")`, nil))
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("read-only scan changed the store")
	}
}

func TestWorkspaceGoClientSourceChecks(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	// Same-size damage is deliberately invisible to the quick check.
	asset := list(list(p, "shots")[0], "assets")[0]
	path := filepath.Join(s.path, id, shotText(asset, "path"))
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	b[51] ^= 1
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	h := &workspaceHandler{store: r, csrf: "read"}
	var streams atomic.Int32
	canceled := make(chan struct{})
	ctx, origin := editorBrowser(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/file-events" {
			if streams.Add(1) == 1 {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte("event: checking\ndata: {\"Progress\":0.5,\"Label\":\"3 of 6 · First light\"}\n\n"))
				w.(http.Flusher).Flush()
				select {
				case <-req.Context().Done():
					close(canceled)
				case <-time.After(8 * time.Second):
				}
				return
			}
		}
		h.ServeHTTP(w, req)
	}))
	snap := labScreens(t, ctx, true)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			var state string
			_ = chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector("#file-checks")?.outerHTML`, &state))
			t.Fatalf("%v · %s", err, state)
		}
	}
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click("#file-checks "+sel, chromedp.ByQuery) }
	dir := t.TempDir()
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(id, "readiness", "", "")+"#file-checks"), browserReady(),
		js(`window.q=s=>document.querySelector("#file-checks "+s)`), click("summary"), click("a[href*='check=hashes']"),
		poll(`q('progress').value===.5 && q('.check-status').textContent.includes("3 of 6")`))
	run(click(".check-progress button"), poll(`q('.check-status').textContent.includes('Canceled')&&!q('[data-file-result]')`))
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("canceled stream still running")
	}
	run(click("a[href*='check=files']"), poll(`q('summary').textContent.includes("0 issues")`),
		click("a[href*='check=hashes']"), poll(`q('.file-problem strong')?.textContent==="Contents changed" && q("a[download]") && document.querySelector("[data-source-warning]").textContent==="Starter · Contents changed"`),
		js(`document.querySelector("#file-checks").scrollIntoView()`))
	snap("source-findings")
	run(click("a[download]"))
	var csv string
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
		b, e := os.ReadFile(filepath.Join(dir, "source-file-findings.csv"))
		if e == nil {
			csv = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(csv, "Contents changed") || !strings.Contains(csv, shotText(asset, "path")) || strings.Contains(csv, s.path) {
		t.Fatal("incorrect findings", csv)
	}
	if _, e = s.UpdateProject(id, documentRevision(p), ProjectDocument{"title": rawValue("New revision")}); e != nil {
		t.Fatal(e)
	}
	delete(before, filepath.Join(id, "project.json"))
	run(click("[data-dismiss-check]"), click("a[href*='check=files']"),
		poll(`q('.check-status').textContent.includes('Refresh')&&!q('[data-file-result]')&&!document.querySelector("[data-source-warning]").textContent`))
	after := storeHashes(t, s.path)
	delete(after, filepath.Join(id, "project.json"))
	if streams.Load() != 4 || !reflect.DeepEqual(before, after) {
		t.Fatal("unexpected request or media change", streams.Load())
	}
}
