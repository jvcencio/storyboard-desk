//go:build browser

package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientCheckImport(t *testing.T) {
	s := testStore(t)
	p := matchingFixture(t, s)
	id := shotText(p, "id")
	initial := storeHashes(t, s.path)
	dir := t.TempDir()
	name := filepath.Join(dir, "Different name.png")
	data, e := labArtwork(0)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(name, data, 0600); e != nil {
		t.Fatal(e)
	}
	large := filepath.Join(dir, "Private name.mov")
	payload := make([]byte, (3<<20)+19)
	payload[len(payload)-1] = 7
	if e = os.WriteFile(large, payload, 0600); e != nil {
		t.Fatal(e)
	}
	expected := fmt.Sprintf("%x", sha256.Sum256(payload))
	h := &workspaceHandler{store: s, csrf: "check"}
	var posts atomic.Int32
	ctx, origin := editorBrowser(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			n := posts.Add(1)
			if r.URL.Path != "/match-import" || r.ContentLength > 400 || r.ParseForm() != nil || len(r.PostForm) != 4 || n == 2 && r.PostForm.Get("sha256") != expected {
				t.Errorf("unexpected body to %s (%d)", r.URL.Path, r.ContentLength)
			}
		}
		h.ServeHTTP(w, r)
	}))
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	click := chromedp.Click("[data-check-file]", chromedp.ByQuery)
	pick := func(file string) chromedp.Action {
		return chromedp.SetUploadFiles(".library-import input[type=file]", []string{file}, chromedp.ByQuery)
	}
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	top := chromedp.Evaluate(`document.querySelector(".library-import").scrollIntoView()`, nil)
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "library", "", "")), browserReady(), pick(name), top)
	if posts.Load() != 0 {
		t.Fatal("checked before request")
	}
	run(poll(`document.querySelector(".library-import button[type=submit]").disabled && !document.querySelector("[data-use-kind=keyframe]").hidden`),
		chromedp.Click("[data-use-kind=keyframe]", chromedp.ByQuery),
		poll(`document.querySelector(".library-import select").value==="keyframe" && !document.querySelector(".library-import button[type=submit]").disabled`))
	run(click, poll(`document.querySelectorAll(".import-check a[target=_blank]").length===3 && document.querySelector(".import-check").textContent.includes("Verified identical file")`), top)
	snap("check-import")
	run(chromedp.EmulateViewport(390, 844), top)
	snap("check-import-mobile")
	run(pick(large), poll(`!document.querySelector(".import-check a") && !document.querySelector("[data-use-kind=clip]").hidden`), chromedp.Click("[data-use-kind=clip]", chromedp.ByQuery), click, poll(`document.querySelector(".import-check").textContent.includes("No matching fingerprint")`))
	if posts.Load() != 2 || !reflect.DeepEqual(initial, storeHashes(t, s.path)) {
		t.Fatal("file check wrote data", posts.Load())
	}
}
