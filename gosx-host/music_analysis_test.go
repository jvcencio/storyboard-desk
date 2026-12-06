package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	gosxwav "m31labs.dev/gosx/game/audio/wav"
)

func synthPCMWAV(sampleRate, channels, bitsPerSample int, frames int, fn func(frame, ch int) float64) []byte {
	bytesPerSample := bitsPerSample / 8
	blockAlign := channels * bytesPerSample
	dataSize := frames * blockAlign
	var b bytes.Buffer
	b.Grow(44 + dataSize)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+dataSize))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&b, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&b, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(sampleRate*blockAlign))
	_ = binary.Write(&b, binary.LittleEndian, uint16(blockAlign))
	_ = binary.Write(&b, binary.LittleEndian, uint16(bitsPerSample))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(dataSize))
	for f := 0; f < frames; f++ {
		for c := 0; c < channels; c++ {
			v := fn(f, c)
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			switch bitsPerSample {
			case 16:
				_ = binary.Write(&b, binary.LittleEndian, int16(math.Round(v*32767)))
			case 24:
				iv := int32(math.Round(v * 8388607))
				b.Write([]byte{byte(iv), byte(iv >> 8), byte(iv >> 16)})
			case 32:
				_ = binary.Write(&b, binary.LittleEndian, int32(math.Round(v*2147483647)))
			}
		}
	}
	return b.Bytes()
}

func TestDecodePCMWAVFormatsAndBounds(t *testing.T) {
	const rate = 44100
	const frames = rate / 2 // 0.5s
	for _, tc := range []struct {
		name     string
		channels int
		bits     int
	}{
		{"16bit-mono", 1, 16},
		{"16bit-stereo", 2, 16},
		{"24bit-stereo", 2, 24},
		{"32bit-mono", 1, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := synthPCMWAV(rate, tc.channels, tc.bits, frames, func(f, _ int) float64 {
				return 0.5 * math.Sin(2*math.Pi*440*float64(f)/float64(rate))
			})
			dec, err := decodePCMWAV(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatalf("decodePCMWAV(%s): %v", tc.name, err)
			}
			if dec.SampleRate != rate || dec.Channels != tc.channels || dec.BitsPerSample != tc.bits {
				t.Fatalf("unexpected header: %+v", dec)
			}
			if len(dec.Samples) != frames {
				t.Fatalf("got %d samples, want %d", len(dec.Samples), frames)
			}
			if math.Abs(dec.DurationSeconds-0.5) > 0.002 {
				t.Fatalf("duration = %.4f, want 0.5", dec.DurationSeconds)
			}
			var peak float64
			for _, s := range dec.Samples {
				if math.Abs(s) > peak {
					peak = math.Abs(s)
				}
			}
			if math.Abs(peak-0.5) > 0.01 {
				t.Fatalf("peak = %.4f, want ~0.5", peak)
			}
		})
	}

	// Verify GoSX wav.PCM16 compatibility as well.
	gosxBytes := gosxwav.PCM16(2, 48000, 4800, func(f, _ int) int16 {
		return int16(16000 * math.Sin(2*math.Pi*1000*float64(f)/48000))
	})
	dec, err := decodePCMWAV(bytes.NewReader(gosxBytes), int64(len(gosxBytes)))
	if err != nil || dec.SampleRate != 48000 || dec.Channels != 2 || len(dec.Samples) != 4800 {
		t.Fatalf("gosx wav.PCM16 decode failed: dec=%+v err=%v", dec, err)
	}

	// Reject truncated and oversized inputs cleanly.
	if _, err := decodePCMWAV(bytes.NewReader(gosxBytes[:20]), 20); err == nil {
		t.Fatal("accepted truncated WAV")
	}
	if _, err := decodePCMWAV(bytes.NewReader(gosxBytes), maxAnalysisWAVBytes+1); err == nil {
		t.Fatal("accepted oversized WAV")
	}
}

func TestLoudnessBucketsBeatsAndSpectrumAnalysis(t *testing.T) {
	const rate = 48000
	const seconds = 3
	const frames = rate * seconds

	// Synthesize a 3s track:
	// - First 0.25s quiet, then percussive bursts at 0.50s, 1.00s, 1.50s, 2.00s, 2.50s
	// - Second 0..1s: low 100 Hz bed, 1..2s: mid 900 Hz bed, 2..3s: high 6000 Hz bed.
	expectedBeats := []float64{0.50, 1.00, 1.50, 2.00, 2.50}
	wavData := synthPCMWAV(rate, 2, 16, frames, func(f, _ int) float64 {
		t := float64(f) / float64(rate)
		var bed float64
		switch {
		case t < 1.0:
			bed = 0.20 * math.Sin(2*math.Pi*100*t)
		case t < 2.0:
			bed = 0.20 * math.Sin(2*math.Pi*900*t)
		default:
			bed = 0.20 * math.Sin(2*math.Pi*6000*t)
		}
		var impulse float64
		for _, bt := range expectedBeats {
			dt := t - bt
			if dt >= 0 && dt < 0.06 {
				env := math.Exp(-dt * 45)
				impulse += 0.72 * env * (math.Sin(2*math.Pi*180*dt) + 0.5*math.Sin(2*math.Pi*3200*dt))
			}
		}
		return bed + impulse
	})

	dec, err := decodePCMWAV(bytes.NewReader(wavData), int64(len(wavData)))
	if err != nil {
		t.Fatal(err)
	}
	analysis := analyzeDecodedWAV("proj-1", "sha-abc", "synth.wav", dec)

	// 1. ITU-R BS.1770-4 LUFS and True Peak checks
	if analysis.Loudness.Silent {
		t.Fatalf("non-silent track marked silent: %+v", analysis.Loudness)
	}
	if analysis.Loudness.LUFS < -35 || analysis.Loudness.LUFS > -3 {
		t.Fatalf("unexpected LUFS %.2f", analysis.Loudness.LUFS)
	}
	if analysis.Loudness.TruePeakDB < -10 || analysis.Loudness.TruePeakDB > 2 {
		t.Fatalf("unexpected TruePeakDB %.2f", analysis.Loudness.TruePeakDB)
	}
	if !strings.Contains(analysis.Loudness.Badge, "LUFS") || !strings.Contains(analysis.Loudness.Badge, "dBTP") {
		t.Fatalf("unexpected loudness badge: %q", analysis.Loudness.Badge)
	}

	// Louder signal must measure higher LUFS than quieter signal.
	quietWAV := synthPCMWAV(rate, 1, 16, rate, func(f, _ int) float64 {
		return 0.1 * math.Sin(2*math.Pi*1000*float64(f)/float64(rate))
	})
	loudWAV := synthPCMWAV(rate, 1, 16, rate, func(f, _ int) float64 {
		return 0.6 * math.Sin(2*math.Pi*1000*float64(f)/float64(rate))
	})
	qDec, _ := decodePCMWAV(bytes.NewReader(quietWAV), int64(len(quietWAV)))
	lDec, _ := decodePCMWAV(bytes.NewReader(loudWAV), int64(len(loudWAV)))
	qRes := analyzeDecodedWAV("p", "q", "q.wav", qDec)
	lRes := analyzeDecodedWAV("p", "l", "l.wav", lDec)
	if lRes.Loudness.LUFS <= qRes.Loudness.LUFS+10 {
		t.Fatalf("expected louder signal LUFS (%.2f) > quiet LUFS (%.2f) + 10", lRes.Loudness.LUFS, qRes.Loudness.LUFS)
	}

	// 2. Waveform buckets
	if len(analysis.Buckets) != waveformBucketCount {
		t.Fatalf("got %d buckets, want %d", len(analysis.Buckets), waveformBucketCount)
	}
	for i, b := range analysis.Buckets {
		if b.Peak < b.RMS-0.001 {
			t.Fatalf("bucket %d peak %.4f < rms %.4f", i, b.Peak, b.RMS)
		}
	}

	// 3. Beat onset detection accuracy
	if len(analysis.Beats) < len(expectedBeats) {
		t.Fatalf("detected %d beats (%v), expected at least %d", len(analysis.Beats), analysis.BeatTimes, len(expectedBeats))
	}
	for _, want := range expectedBeats {
		matched := false
		for _, got := range analysis.BeatTimes {
			if math.Abs(got-want) <= 0.06 {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("missed beat near %.2fs; detected %v", want, analysis.BeatTimes)
		}
	}

	// 4. 3-band spectrum separation (low in 0..1s, mid in 1..2s, high in 2..3s)
	if len(analysis.Spectrum) != spectrumBinCount {
		t.Fatalf("got %d spectrum frames, want %d", len(analysis.Spectrum), spectrumBinCount)
	}
	// Sample interior frames away from percussive impulses: 0.25s, 1.25s, 2.25s.
	lowFrame := analysis.Spectrum[int(0.25/3.0*float64(spectrumBinCount))]
	midFrame := analysis.Spectrum[int(1.25/3.0*float64(spectrumBinCount))]
	highFrame := analysis.Spectrum[int(2.25/3.0*float64(spectrumBinCount))]
	if !(lowFrame.Low > lowFrame.Mid && lowFrame.Low > lowFrame.High) {
		t.Fatalf("expected low band dominant at 0.25s, got %+v", lowFrame)
	}
	if !(midFrame.Mid > midFrame.Low && midFrame.Mid > midFrame.High) {
		t.Fatalf("expected mid band dominant at 1.25s, got %+v", midFrame)
	}
	if !(highFrame.High > highFrame.Low && highFrame.High > highFrame.Mid) {
		t.Fatalf("expected high band dominant at 2.25s, got %+v", highFrame)
	}

	// 5. Silent WAV handling
	silentBytes := fixtureWAV(2)
	sDec, err := decodePCMWAV(bytes.NewReader(silentBytes), int64(len(silentBytes)))
	if err != nil {
		t.Fatal(err)
	}
	sRes := analyzeDecodedWAV("p", "s", "silent.wav", sDec)
	if !sRes.Loudness.Silent || len(sRes.Beats) != 0 {
		t.Fatalf("silent WAV expected Silent=true and 0 beats, got %+v beats=%d", sRes.Loudness, len(sRes.Beats))
	}
}

func TestWaveformCachingEndpointAndSVGViews(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	h := &workspaceHandler{store: s, csrf: "token"}

	// Endpoint before soundtrack exists returns 404 JSON.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/music/waveform?project="+id, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 without soundtrack, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/music/waveform", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without project param, got %d", rec.Code)
	}

	// Attach soundtrack WAV, section, and cue.
	wav1 := synthPCMWAV(16000, 1, 16, 16000*4, func(f, _ int) float64 {
		t := float64(f) / 16000.0
		v := 0.25 * math.Sin(2*math.Pi*440*t)
		if math.Mod(t, 1.0) < 0.04 {
			v += 0.65 * math.Sin(2*math.Pi*1200*t)
		}
		return v
	})
	p, err := s.ImportMedia(id, "", "soundtrack", "anthem.wav", int64(len(wav1)), bytes.NewReader(wav1), 1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.SaveSection(id, 2, ProjectDocument{"label": rawValue("Chorus"), "kind": rawValue("chorus"), "start_seconds": rawValue(0.5), "end_seconds": rawValue(3.0)})
	if err != nil {
		t.Fatal(err)
	}
	end := 2.0
	p, err = s.MusicCue(id, 3, "Drop lyric", 1.0, &end, "", false)
	if err != nil {
		t.Fatal(err)
	}

	// Verify SHA-256 keyed cache hits and invalidation on soundtrack swap.
	cache := newWaveformCache()
	a1, err := analyzeProjectSoundtrackWithCache(s, p, cache)
	if err != nil {
		t.Fatal(err)
	}
	a2, err := analyzeProjectSoundtrackWithCache(s, p, cache)
	if err != nil {
		t.Fatal(err)
	}
	if a1 != a2 {
		t.Fatal("expected cached pointer on repeated analysis of same SHA-256")
	}
	hits, misses := cache.stats()
	if hits != 1 || misses != 1 {
		t.Fatalf("cache stats got hits=%d misses=%d, want 1, 1", hits, misses)
	}

	// GET /music/waveform returns valid JSON payload.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/music/waveform?project="+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /music/waveform status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload WaveformAnalysis
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid waveform JSON: %v", err)
	}
	if payload.ProjectID != id || payload.TrackName != "anthem.wav" || len(payload.Buckets) != waveformBucketCount || len(payload.Spectrum) != spectrumBinCount {
		t.Fatalf("unexpected waveform payload: id=%q name=%q buckets=%d spectrum=%d", payload.ProjectID, payload.TrackName, len(payload.Buckets), len(payload.Spectrum))
	}

	// Both view=music and view=sections render the SVG waveform & loudness HUD without inline style=.
	for _, view := range []string{"music", "sections"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, view, "", ""), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("view=%s status=%d", view, rec.Code)
		}
		html := rec.Body.String()
		for _, want := range []string{
			`data-waveform-svg="true"`,
			`data-loudness-badge="true"`,
			`LUFS`,
			`dBTP`,
			`data-waveform-section=`,
			`data-waveform-cue=`,
			`/music/waveform?project=` + id,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("view=%s missing %q", view, want)
			}
		}
		if strings.Contains(html, ` style="`) {
			t.Fatalf("view=%s emitted inline style attribute which violates CSP style-src 'self'", view)
		}
	}

	// Replacing soundtrack with a different WAV invalidates cache key (new SHA-256).
	wav2 := synthPCMWAV(16000, 1, 16, 16000*2, func(f, _ int) float64 {
		return 0.4 * math.Sin(2*math.Pi*660*float64(f)/16000.0)
	})
	p, err = s.ImportMedia(id, "", "soundtrack", "anthem-v2.wav", int64(len(wav2)), bytes.NewReader(wav2), 4, "", "")
	if err != nil {
		t.Fatal(err)
	}
	a3, err := analyzeProjectSoundtrackWithCache(s, p, cache)
	if err != nil {
		t.Fatal(err)
	}
	if a3.TrackSHA256 == a1.TrackSHA256 || a3.DurationSeconds == a1.DurationSeconds {
		t.Fatal("expected fresh analysis after soundtrack replacement")
	}
	hits, misses = cache.stats()
	if hits != 1 || misses != 2 {
		t.Fatalf("cache stats after swap got hits=%d misses=%d, want 1, 2", hits, misses)
	}
}

func TestAnimaticReviewBlockingPosterFallbackAndScrubberUI(t *testing.T) {
	s := testStore(t)
	p, err := s.CreateTemplate(ProjectDocument{
		"title":  rawValue("Animatic test"),
		"aspect": rawValue("16:9"),
		"shots": rawValue([]ProjectDocument{
			{"title": rawValue("Blocked shot"), "purpose": rawValue("3D blocked shot with current poster"), "duration": rawValue(4)},
			{"title": rawValue("Empty gap shot"), "purpose": rawValue("Shot with zero art"), "duration": rawValue(3)},
			{"title": rawValue("Stale poster shot"), "purpose": rawValue("Poster out of date"), "duration": rawValue(2)},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	id := shotText(p, "id")
	shots := list(p, "shots")

	// Shot 0: attach a valid blocking_scene + matching current blocking_poster.
	scene := defaultBlockingScene()
	shots[0]["blocking_scene"] = rawValue(scene)
	currentVer := blockingVersion(shots[0], "16:9")
	shots[0]["blocking_poster"] = rawValue(ProjectDocument{
		"path":          rawValue("media/" + shotText(shots[0], "id") + "/blocking/current.png"),
		"sha256":        rawValue("0123456789abcdef0123456789abcdef"),
		"scene_version": rawValue(currentVer),
	})

	// Shot 2: attach a stale blocking_poster (mismatched scene_version) -> must stay a gap!
	shots[2]["blocking_scene"] = rawValue(defaultBlockingScene())
	shots[2]["blocking_poster"] = rawValue(ProjectDocument{
		"path":          rawValue("media/" + shotText(shots[2], "id") + "/blocking/stale.png"),
		"sha256":        rawValue("fedcba9876543210fedcba9876543210"),
		"scene_version": rawValue("outdated-version-hash"),
	})

	p["shots"] = rawValue(shots)
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeProjectDocument(dir, p); err != nil {
		dir.Close()
		t.Fatal(err)
	}
	dir.Close()

	h := &workspaceHandler{store: s, csrf: "token"}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "review", "", ""), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=review status=%d body=%s", rec.Code, rec.Body.String())
	}
	html := rec.Body.String()

	// Verify blocking poster fallback renders honestly as blocking_poster with "Blocking study".
	for _, want := range []string{
		`data-kind="blocking_poster"`,
		`data-review-source="blocking_poster"`,
		`Blocking study`,
		`/blocking/current.png`,
		// True gap and stale poster still render as gap.
		`data-kind="gap"`,
		`No selected take`,
		// Upgraded scrubber, timecode, shot markers, speed controls, and preserved legacy hooks.
		`data-review="true"`,
		`data-review-play="true"`,
		`data-review-prev="true"`,
		`data-review-next="true"`,
		`data-review-status="true"`,
		`data-review-scrub="true"`,
		`data-review-timecode="true"`,
		`00:00.00 / 00:09.00`,
		`data-review-jump="0"`,
		`data-review-jump="1"`,
		`data-review-jump="2"`,
		`data-review-speed="0.5"`,
		`data-review-speed="1"`,
		`data-review-speed="1.5"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("review HTML missing %q", want)
		}
	}
	if strings.Contains(html, `/blocking/stale.png`) {
		t.Fatal("stale blocking poster should not be played in animatic")
	}
	if strings.Count(html, `data-kind="gap"`) != 2 {
		t.Fatalf("expected 2 gap shots (empty + stale), got %d", strings.Count(html, `data-kind="gap"`))
	}
	if strings.Contains(html, ` style="`) {
		t.Fatal("review HTML emitted inline style attribute which violates CSP style-src 'self'")
	}

	// Selected keyframe must take priority over a current blocking_poster.
	png, err := os.ReadFile("testdata/legacy/projects/664aadfb5b62/media/first/e2d9cf447f23.png")
	if err != nil {
		t.Fatal(err)
	}
	sid0 := shotText(shots[0], "id")
	p, err = s.ImportMedia(id, sid0, "keyframe", "chosen.png", int64(len(png)), bytes.NewReader(png), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	aid := shotText(list(list(p, "shots")[0], "assets")[0], "id")
	if _, err = s.Choose(id, sid0, "keyframe", aid, false, documentRevision(p)); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444"+pageURL(id, "review", "", ""), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view=review after select status=%d", rec.Code)
	}
	afterHTML := rec.Body.String()
	if !strings.Contains(afterHTML, `data-kind="keyframe"`) || strings.Contains(afterHTML, `data-kind="blocking_poster"`) {
		t.Fatal("selected keyframe did not supersede blocking_poster fallback")
	}
}

func TestWaveformEndpointConcurrentRaceSafe(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	wavData := synthPCMWAV(16000, 2, 16, 16000*2, func(f, _ int) float64 {
		t := float64(f) / 16000.0
		return 0.35 * math.Sin(2*math.Pi*440*t)
	})
	if _, err := s.ImportMedia(id, "", "soundtrack", "race.wav", int64(len(wavData)), bytes.NewReader(wavData), 1, "", ""); err != nil {
		t.Fatal(err)
	}
	h := &workspaceHandler{store: s, csrf: "token"}
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/music/waveform?project="+id, nil))
			if rec.Code != http.StatusOK {
				errs <- os.ErrInvalid
				return
			}
			var out WaveformAnalysis
			errs <- json.Unmarshal(rec.Body.Bytes(), &out)
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent /music/waveform failed: %v", err)
		}
	}
}

func TestFormatReviewTimecode(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "00:00.00"},
		{-5, "00:00.00"},
		{math.NaN(), "00:00.00"},
		{math.Inf(1), "00:00.00"},
		{1.5, "00:01.12"},
		{65.25, "01:05.06"},
	}
	for _, tc := range cases {
		if got := formatReviewTimecode(tc.in); got != tc.want {
			t.Fatalf("formatReviewTimecode(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
