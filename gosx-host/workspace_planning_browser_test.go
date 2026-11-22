//go:build browser

package main

import (
	"testing"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientSongPlanning(t *testing.T) {
	s := testStore(t)
	project, err := s.Create("Winter in town", "Small moments glimpsed through windows.", "16:9")
	planningMust(t, err)
	id := shotText(project, "id")
	fake := &fixturePlanner{release: make(chan struct{})}
	testPlanner(t, s, fake)
	ctx, origin := editorBrowser(t, &workspaceHandler{store: s, csrf: "planning-test"})
	run := func(actions ...chromedp.Action) {
		t.Helper()
		planningMust(t, chromedp.Run(ctx, actions...))
	}
	click := func(selector string) chromedp.Action { return chromedp.Click(selector, chromedp.ByQuery) }
	visible := func(selector string) chromedp.Action { return chromedp.WaitVisible(selector, chromedp.ByQuery) }
	run(chromedp.Navigate(origin+pageURL(id, "planning", "", "")), browserReady(),
		chromedp.SendKeys(`#planning-notes textarea[name="note"]`, "The old town\nSmall gestures in soft winter light.", chromedp.ByQuery),
		click(`#planning-notes form[action="/planning-note"] button`),
		visible(`#planning-notes form[action="/planning-decide"] button`),
		click(`#planning-notes form[action="/planning-decide"] button`),
		browserText("#planning-direction h3", "The old town"),
		click(`form[action="/planning-check"] button`),
		browserText("#planning-settings .plan-state", "Connection verified"),
		click(`form[action="/planning-budget"] button`),
		browserText("#planning-settings .plan-balance", "$0.0000 of $5.0000"),
		chromedp.SendKeys(`form[action="/planning-send"] textarea[name="prompt"]`, "Develop two vignettes.", chromedp.ByQuery),
		click(`form[action="/planning-send"] input[name="confirm"]`),
		click(`form[action="/planning-send"] button`), browserReady(), visible("[data-planning-events]"))
	close(fake.release)
	run(visible(`form[action="/planning-apply"] input[value="option-0"]`),
		click(`form[action="/planning-apply"] input[value="option-0"]`),
		click(`form[action="/planning-apply"] input[value="shot-1"]`),
		click(`form[action="/planning-apply"] button`), browserText("#planning-direction h3", "The night train"))
	p, l := planningRecord(t, s, id)
	if len(list(p, "shots")) != 2 || len(l.Jobs) != 1 || fake.calls.Load() != 1 {
		t.Fatal("selective review changed unexpected shots or resent the paid task")
	}
	run(click(`.plan-providers a[href*="planner=OpenAI"]`),
		browserText("#planning-compose h2", "Ask OpenAI"),
		browserText("#planning-settings .plan-state", "Connection unchecked"),
		click(`form[action="/planning-check"] button`),
		browserText("#planning-settings .plan-state", "Connection verified"),
		browserText("#planning-settings h2", "OpenAI & allowance"))
	var fits bool
	run(emulation.SetDeviceMetricsOverride(390, 844, 1, true),
		chromedp.Reload(), browserReady(),
		chromedp.Evaluate("window.innerWidth === 390 && document.documentElement.scrollWidth <= window.innerWidth", &fits))
	if !fits {
		t.Fatal("song planning overflows the mobile viewport")
	}
}
