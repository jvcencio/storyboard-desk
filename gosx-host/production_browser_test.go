//go:build browser

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestWorkspaceScoutingBeforeProject(t *testing.T) {
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	s := testStore(t)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "test"})
	asset := filepath.Join(t.TempDir(), "first.mp4")
	if err := os.WriteFile(asset, productionClip(t, "green"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(origin+"/?view=scouting"), browserReady(),
		click("#scouting > details:has(form[action='/upload']) > summary"), chromedp.SendKeys("#scouting input[name=title]", "Over the rail", chromedp.ByQuery),
		chromedp.SendKeys("#scouting input[name=source]", "Camera roll", chromedp.ByQuery),
		chromedp.SendKeys("#scouting input[name=notes]", "Pause of the palm", chromedp.ByQuery),
		chromedp.SetUploadFiles("#scouting input[type=file]", []string{asset}, chromedp.ByQuery), click("form[action='/upload'] button"),
		browserText("main article h3", "Over the rail")); err != nil {
		t.Fatal(err)
	}
	p := createTestProject(t, s)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	if err := chromedp.Run(ctx, chromedp.Navigate(origin+pageURL(id, "scouting", sid, "")), browserReady(),
		click("form[action='/scout-promote'] button"), browserText("article details summary", "Used in 1 shot placement"),
		chromedp.Navigate(origin+pageURL(id, "compare", sid, "")), browserReady(), chromedp.WaitVisible("form[action='/comparison-create'] select[name='before']", chromedp.ByQuery),
		chromedp.Navigate(origin+pageURL(id, "exports", sid, "")), browserReady(), browserText("main section h2", "Release masters")); err != nil {
		t.Fatal(err)
	}
}
