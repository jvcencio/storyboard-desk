//go:build browser

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientPictureSheet(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, true)
	if e != nil {
		t.Fatal(e)
	}
	p = versionFixture(t, s, p)
	before := storeHashes(t, s.path)
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: r})
	snap := labScreens(t, ctx, true)
	dir := t.TempDir()
	run := func(steps ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, steps...); e != nil {
			t.Fatal(e)
		}
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(shotText(p, "id"), "readiness", "", "")), browserReady(),
		click(".picture-sheet summary"), click(".picture-sheet [name=purpose]"), click(".picture-sheet [name=cues]"),
		chromedp.Evaluate(`document.querySelector(".picture-sheet").parentElement.scrollIntoView()`, nil))
	snap("sheet-options")
	run(click(".picture-sheet button"))
	path := filepath.Join(dir, fmt.Sprintf("storyboard-r%d.html", documentRevision(p)))
	var data []byte
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		data, e = os.ReadFile(path)
		if e == nil && bytes.HasSuffix(data, []byte("</html>")) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e != nil || !bytes.Contains(data, []byte("4.500 s · Crossing")) || !bytes.Contains(data, []byte("Establish the route at sunrise.")) {
		t.Fatal("missing HTML or selected text", e)
	}
	var external atomic.Bool
	chromedp.ListenTarget(ctx, func(event any) {
		if req, ok := event.(*network.EventRequestWillBeSent); ok {
			u := req.Request.URL
			if !strings.HasPrefix(u, "data:") && !strings.HasPrefix(u, "file:") {
				external.Store(true)
			}
		}
	})
	u := url.URL{Scheme: "file", Path: path}
	run(page.BringToFront(), network.Enable(), chromedp.Navigate(u.String()), chromedp.Poll(`document.querySelectorAll("article").length===6 && document.images.length===4 && Array.from(document.images).every(img=>img.complete&&img.naturalWidth===480)`, nil, chromedp.WithPollingTimeout(5*time.Second)))
	snap("picture-sheet")
	var pdf []byte
	run(chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		pdf, _, err = page.PrintToPDF().WithPrintBackground(true).WithDisplayHeaderFooter(false).Do(ctx)
		return err
	}))
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("could not print offline")
	}
	out := "../build/verification/lab"
	for name, contents := range map[string][]byte{"picture-sheet.html": data, "picture-sheet.pdf": pdf} {
		if e = os.WriteFile(filepath.Join(out, name), contents, 0600); e != nil {
			t.Fatal(e)
		}
	}
	run(chromedp.EmulateViewport(390, 844))
	snap("picture-sheet-mobile")
	if external.Load() || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("offline file contacted a server or export changed source")
	}
	t.Logf("6 shots, 4 pictures, %d bytes HTML, %d bytes PDF", len(data), len(pdf))
}
