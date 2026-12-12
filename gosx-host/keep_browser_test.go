//go:build browser

package main

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientKeepTrial(t *testing.T) {
	source := testStore(t)
	source.lab = true
	p, e := seedLab(source, false)
	if e != nil {
		t.Fatal(e)
	}
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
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
	p, e = trial.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Saved opening on the ridge")})
	if e != nil {
		t.Fatal(e)
	}
	saved := storeHashes(t, trial.path)
	dir := t.TempDir()
	ctx, origin := editorBrowser(t, &workspaceHandler{store: trial, csrf: "trial-only"})
	snap := labScreens(t, ctx, false)
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if e := chromedp.Run(ctx, actions...); e != nil {
			t.Fatal(e)
		}
	}
	run(chromedp.EmulateViewport(1410, 930), browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(dir),
		chromedp.Navigate(origin+pageURL(id, "board", sid, "")), browserReady(),
		chromedp.SendKeys("form[action='/save'] input[name=title]", " NEW DRAFT", chromedp.ByQuery), browserText("#save-status", "Unsaved changes"),
		chromedp.Click(".keep-project summary", chromedp.ByQuery), chromedp.Evaluate(`window.scrollTo(0,0)`, nil))
	snap("keep-project")
	run(chromedp.EmulateViewport(390, 844), chromedp.Evaluate(`window.scrollTo(0,0)`, nil))
	snap("keep-project-mobile")
	run(chromedp.Click(".keep-project button", chromedp.ByQuery))
	zip := filepath.Join(dir, "storyboard-"+id+"-r"+strconv.Itoa(documentRevision(p))+".zip")
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		if st, e := os.Stat(zip); e == nil && st.Size() > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	copy, e := prepareLab(t.TempDir(), zip)
	if e != nil {
		t.Fatal(e)
	}
	defer copy.Close()
	if !reflect.DeepEqual(saved, storeHashes(t, copy.path)) {
		t.Fatal("saved ZIP differs from saved trial")
	}
	run(browserText("#save-status", "Unsaved changes"), chromedp.Poll(`document.querySelector("form[action='/save'] input[name=title]").value.includes("NEW DRAFT")`, nil, chromedp.WithPollingTimeout(4*time.Second)))
	if _, e = copy.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"title": rawValue("Edited after download")}); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, storeHashes(t, source.path)) || !reflect.DeepEqual(saved, storeHashes(t, trial.path)) {
		t.Fatal("editing a downloaded copy changed its source")
	}
}
