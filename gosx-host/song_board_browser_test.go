//go:build browser

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func TestWorkspaceGoClientCreateSong(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, err := seedLab(s, false)
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	before := storeHashes(t, s.path)
	submissions := make(chan []byte, 4)
	h := &workspaceHandler{store: s, csrf: "local"}
	ctx, origin := editorBrowser(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/create-song" {
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			submissions <- raw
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
	js := func(expr string) chromedp.Action { return chromedp.Evaluate(expr, nil) }
	poll := func(expr string) chromedp.Action {
		return chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(5*time.Second))
	}
	click := func(sel string) chromedp.Action { return chromedp.Click(sel, chromedp.ByQuery) }
	seen := map[string]bool{id: true}
	save := func() (ProjectDocument, []byte) {
		t.Helper()
		run(click("[data-song-copy] button"), page.BringToFront(), poll(`q("[data-song-draft]").open && !q("[data-plan-result]").hidden && q("[data-cue-sheet]").href`))
		var raw []byte
		select {
		case raw = <-submissions:
		case <-time.After(5 * time.Second):
			t.Fatal("no copy action")
		}
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			boards, e := s.List()
			if e != nil {
				t.Fatal(e)
			}
			for _, board := range boards {
				key := shotText(board, "id")
				if !seen[key] {
					seen[key] = true
					if documentRevision(board) != 1 || object(board, "soundtrack") == nil {
						t.Fatal("partial board")
					}
					run(page.BringToFront())
					return board, raw
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("missing song board")
		return nil, nil
	}
	preview := []chromedp.Action{click("[data-plan-shots]"), click("[data-song-copy] summary"), poll(`!q("[data-song-copy] button").disabled`)}
	run(chromedp.EmulateViewport(1410, 930), chromedp.Navigate(origin+pageURL(id, "audition", "", "")+"#audition"), browserReady(),
		js(`window.q=s=>document.querySelector(s);window.mark=text=>{q("[data-timings]").value=text;q("[data-timings]").dispatchEvent(new Event("input",{bubbles:true}))}`),
		click("[data-example-pair]"), poll(`!q("[data-timings]").disabled`), click("[data-song-draft] summary"))
	run(preview...)
	run(js(`q("[data-song-draft]").scrollIntoView()`))
	snap("song-board")
	if len(submissions) > 0 || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("premature copy")
	}
	example, raw := save()
	if bytes.Contains(raw, []byte("Verse")) || bytes.Contains(raw, []byte("Chorus")) || bytes.Contains(raw, []byte("Crossing at Dawn")) || bytes.Contains(raw, []byte(id)) || !bytes.Contains(raw, []byte("/lab-audio/first-light.wav")) || len(list(example, "music_cues")) != 4 || shotText(list(example, "music_cues")[0], "label") != "Cue 001" {
		t.Fatal("default labels or source project leaked")
	}
	wav := fixtureWAV(8)
	path := filepath.Join(t.TempDir(), "Café #2.wav")
	if e := os.WriteFile(path, wav, 0600); e != nil {
		t.Fatal(e)
	}
	run(click("[data-track=A] [data-clear-track]"), click("[data-track=B] [data-clear-track]"), poll(`q("[data-plan-result]").hidden`),
		chromedp.SetUploadFiles("[data-track=A] input", []string{path}, chromedp.ByQuery),
		poll(`!q("[data-timings]").disabled`), js(`mark("0 | Intro\n1.250 | Bridge\n3.125 | Landing")`), click("[data-with-labels]"))
	run(preview...)
	run(chromedp.EmulateViewport(390, 844), js(`q("[data-plan-result]").scrollIntoView()`))
	snap("song-board-mobile")
	picked, raw := save()
	if !bytes.Contains(raw, []byte("Bridge")) || shotText(object(picked, "soundtrack"), "sha256") != fmt.Sprintf("%x", sha256.Sum256(wav)) || shotText(list(picked, "shots")[1], "title") != "Landing" || number(list(picked, "music_cues")[1], "seconds") != 1.25 {
		t.Fatal("picked WAV or opted-in cue labels lost")
	}
	after := storeHashes(t, s.path)
	for k, v := range before {
		if after[k] != v {
			t.Fatal("changed source", k)
		}
	}
	mp3 := filepath.Join(t.TempDir(), "demo.mp3")
	if _, err := runMedia(10*time.Second, "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "sine=frequency=330:duration=4", mp3); err != nil {
		if os.Getenv("STORYBOARD_REQUIRE_FFMPEG") == "1" {
			t.Fatal(err)
		}
		return
	}
	run(chromedp.EmulateViewport(1410, 930), click("[data-track=A] [data-clear-track]"), chromedp.SetUploadFiles("[data-track=B] input", []string{mp3}, chromedp.ByQuery),
		poll(`!q("[data-working-audio]").hidden`), js(`mark("0 | Start\n2.125 | Change")`),
		click("[data-plan-shots]"), click("[data-song-copy] summary"), poll(`q("[data-song-copy] button").disabled && q("[data-copy-status]").textContent.includes("working WAV")`),
		click("[data-working-audio] summary"), click("[data-prepare-wav]"), poll(`!q("[data-working-wav]").hidden`))
	run(preview...)
	prepared, raw := save()
	track := object(prepared, "soundtrack")
	if bytes.Contains(raw, []byte("demo.mp3")) || !strings.HasSuffix(shotText(track, "original_name"), ".wav") || number(track, "sample_rate") != 44100 || number(list(prepared, "music_cues")[1], "seconds") != 2.125 {
		t.Fatal("wrong MP3 handoff")
	}
	final := storeHashes(t, s.path)
	for k, v := range after {
		if final[k] != v {
			t.Fatal("changed an earlier board", k)
		}
	}
}
