package main

import (
	"bytes"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestSongScheduleIntervals(t *testing.T) {
	p := ProjectDocument{"soundtrack": rawValue(map[string]any{"duration_seconds": 21, "sha256": "current"})}
	p["music_sections"] = rawValue([]songBounds{
		{"previous", 0, 21}, {"current", 10, 18}, {"current", 1, 9}, {"current", 5, 7},
		{"current", 6, 8}, {"current", 9, 10}, {"current", 18.001, 20},
		{"current", -1, 2}, {"current", 20, 21.002}, {"current", 3, 3},
	})
	v := measureSongSchedule(p)
	if v.invalid != 3 || v.earlier != 1 || v.valid != 6 || v.gap != 2.001 || v.overlap != 3 ||
		!reflect.DeepEqual(v.gaps, []songInterval{{0, 1}, {18, 18.001}, {20, 21}}) ||
		!reflect.DeepEqual(v.overlaps, []songInterval{{5, 8}}) {
		t.Fatalf("crossed or missing interval %+v", v)
	}
	// A millisecond-by-millisecond reference for random nested and touching cuts.
	p["soundtrack"] = rawValue(map[string]any{"duration_seconds": 0.125, "sha256": "current"})
	r := rand.New(rand.NewPCG(17, 41))
	for range 400 {
		var cells [125]int
		var bounds []songBounds
		for range r.IntN(18) {
			start := r.IntN(len(cells))
			end := start + 1 + r.IntN(len(cells)-start)
			bounds = append(bounds, songBounds{"current", float64(start) / 1000, float64(end) / 1000})
			for j := start; j < end; j++ {
				cells[j]++
			}
		}
		p["music_sections"] = rawValue(bounds)
		v := measureSongSchedule(p)
		gap, overlap := 0, 0
		for _, n := range cells {
			if n == 0 {
				gap++
			} else if n > 1 {
				overlap++
			}
		}
		if v.gap != float64(gap)/1000 || v.overlap != float64(overlap)/1000 {
			t.Fatalf("intervals %+v gave %+v, expected %d %d ms", bounds, v, gap, overlap)
		}
	}
}

func TestSongCoverageWithoutSectionPlan(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	id := shotText(p, "id")
	wav := fixtureWAV(18)
	p, e = s.ImportMedia(id, "", "soundtrack", "Master.wav", int64(len(wav)), bytes.NewReader(wav), documentRevision(p), "", "")
	if e != nil {
		t.Fatal(e)
	}
	schedule := measureSongSchedule(p)
	for _, tt := range []struct {
		picture float64
		want    string
	}{
		{18, ""}, {17.999, "0.001 s of song after picture"}, {18.001, "0.001 s of picture after song"},
	} {
		if got := schedule.boardIssues(tt.picture); got != tt.want {
			t.Errorf("board %v gave %q, want %q", tt.picture, got, tt.want)
		}
	}
	if songClock(59.9999) != "1:00.000" || songClock(252.76) != "4:12.760" {
		t.Error("rounded the clock incorrectly")
	}
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "test"}
	ready := pageURL(id, "readiness", "", "Valley")
	body := labPage(t, h, ready, 200)
	for _, want := range []string{"Full board 0:18.000 · Master 0:18.000", "Song and picture have the same length", "Plan sections", "Audition current master", "listen=master"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "outside sections") || strings.Contains(body, "No sections for current song") || !strings.Contains(labPage(t, h, "/?view=overview&show=audio", 200), "No projects match") {
		t.Fatal("optional sections became an issue")
	}
	plain := pageURL(id, "audition", "", "")
	if strings.Contains(labPage(t, h, plain, 200), "data-audition-master") || !strings.Contains(labPage(t, h, plain+"&listen=master", 200), "data-audition-master") {
		t.Fatal("loading the master must require an explicit choice")
	}
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	inspect := labPage(t, &workspaceHandler{store: reader}, ready, 200)
	if strings.Contains(inspect, "listen=master") || strings.Contains(inspect, "Plan sections") || !strings.Contains(inspect, "Full board 0:18.000") || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("inspection changed files or offered edits")
	}
	for _, s := range []songSchedule{{}, {duration: 18, earlier: 1}, {duration: 18, invalid: 1}, {duration: 18, valid: 1, gap: 1}, {duration: 18, valid: 2, overlap: 1}} {
		if s.boardIssues(18) == "" {
			t.Errorf("lost existing warning %+v", s)
		}
	}
}

func TestOverviewSongAndSceneAudio(t *testing.T) {
	s := testStore(t)
	song := episodeFixture(t, s)
	p := sceneAudioFixture(t, s)
	id := shotText(p, "id")
	sid := shotText(list(p, "shots")[0], "id")
	r, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	h := &workspaceHandler{store: r}
	before := storeHashes(t, s.path)
	const overview = "/?view=overview&show=audio"
	page := labPage(t, h, overview, 200)
	for _, v := range []string{"3.00 s outside sections", "#song-coverage", "1 scene without a current lock", "#performance-locks"} {
		if !strings.Contains(page, v) {
			t.Errorf("missing %q", v)
		}
	}
	page = labPage(t, h, pageURL(shotText(song, "id"), "readiness", "", ""), 200)
	for _, v := range []string{"18.00 s of 21.00 s assigned to sections", "18.00–21.00 s", "3 sections on earlier recordings"} {
		if !strings.Contains(page, v) {
			t.Errorf("missing %q", v)
		}
	}
	if strings.Contains(page, "in overlapping sections") || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("crossed recordings or modified saved files")
	}
	audio := fixtureWAV(5)
	p, e = s.importPerformance(id, sid, "Read.wav", int64(len(audio)), bytes.NewReader(audio), documentRevision(p), performanceImport{source: performanceSources[0]})
	if e != nil {
		t.Fatal(e)
	}
	p, e = s.lockSceneAudio(id, sid, shotText(list(p, "scene_audio_takes")[0], "id"), documentRevision(p))
	if e != nil {
		t.Fatal(e)
	}
	page = labPage(t, h, overview, 200)
	if strings.Count(page, "class=\"overview-row\"") != 1 || strings.Contains(page, "#performance-locks") {
		t.Fatal("kept locked scene in audio issues")
	}
	p, e = s.UpdateShot(id, sid, documentRevision(p), ProjectDocument{"dialogue": rawValue("An amended line")})
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(labPage(t, h, overview, 200), "1 scene without a current lock") {
		t.Fatal("missed stale scene lock")
	}
}
