package main

import (
	"fmt"
	"math"
	"net/url"
	"strings"

	"m31labs.dev/gosx"
)

func sectionBandColor(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "intro":
		return "#6c8ea4"
	case "verse":
		return "#58734a"
	case "pre-chorus", "prechorus":
		return "#8a8f4d"
	case "chorus", "hook":
		return "#c96b43"
	case "bridge":
		return "#8c6d9c"
	case "instrumental", "solo", "break":
		return "#4f8a83"
	case "outro":
		return "#6b7680"
	default:
		return "#7a8c6e"
	}
}

func formatAxisTime(seconds float64) string {
	if seconds < 0 || !finite(seconds) {
		seconds = 0
	}
	total := int(math.Round(seconds))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func truncateLabel(s string, maxChars int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxChars || maxChars <= 1 {
		return string(r)
	}
	return string(r[:maxChars-1]) + "…"
}

func (w workspacePage) waveformHUD() gosx.Node {
	if w.project == nil || w.store == nil {
		return gosx.Fragment()
	}
	track := object(w.project, "soundtrack")
	if track == nil || shotText(track, "path") == "" {
		return gosx.Fragment()
	}
	analysis, err := analyzeProjectSoundtrack(w.store, w.project)
	if err != nil {
		return cls("div", "paper", cls("p", "fine", txt("Waveform analysis unavailable: "+err.Error())))
	}
	return w.renderWaveformPanel(analysis)
}

func (w workspacePage) renderWaveformPanel(a *WaveformAnalysis) gosx.Node {
	const (
		svgW     = 960.0
		svgH     = 192.0
		plotX    = 12.0
		plotW    = 936.0
		waveTop  = 32.0
		waveMid  = 90.0
		waveHalf = 54.0
		specTop  = 152.0
		specH    = 14.0
		axisY    = 183.0
	)
	dur := a.DurationSeconds
	if dur <= 0 {
		dur = 1
	}
	timeToX := func(t float64) float64 {
		ratio := clamp01(t / dur)
		return plotX + ratio*plotW
	}

	svgNodes := []any{
		el("rect", attrs("x", "0", "y", "0", "width", "960", "height", "192", "rx", "6", "fill", "#1f2b25")),
		// Subtle horizontal amplitude guides
		el("line", attrs("x1", "12", "y1", "36", "x2", "948", "y2", "36", "stroke", "#2e3f36", "stroke-width", "1")),
		el("line", attrs("x1", "12", "y1", "90", "x2", "948", "y2", "90", "stroke", "#394d42", "stroke-width", "1")),
		el("line", attrs("x1", "12", "y1", "144", "x2", "948", "y2", "144", "stroke", "#2e3f36", "stroke-width", "1")),
		el("rect", attrs("x", "12", "y", "152", "width", "936", "height", "14", "rx", "2", "fill", "#17211c")),
	}

	// 1. Overlaid song section spans
	sections := list(w.project, "music_sections")
	for _, s := range sections {
		start := number(s, "start_seconds")
		end := number(s, "end_seconds")
		if end <= start {
			continue
		}
		x1 := timeToX(start)
		x2 := timeToX(end)
		bw := math.Max(2, x2-x1)
		color := sectionBandColor(shotText(s, "kind"))
		label := shotText(s, "label")
		if label == "" {
			label = shotText(s, "kind")
		}
		tip := fmt.Sprintf("%s (%s) · %.2f–%.2fs", label, shotText(s, "kind"), start, end)
		band := []any{
			el("title", txt(tip)),
			el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x1),
				"y", "26",
				"width", fmt.Sprintf("%.2f", bw),
				"height", "122",
				"fill", color,
				"opacity", "0.20",
			)),
			el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x1),
				"y", "26",
				"width", fmt.Sprintf("%.2f", bw),
				"height", "4",
				"fill", color,
				"opacity", "0.9",
			)),
		}
		if bw >= 34 {
			maxChars := int(bw / 6.5)
			band = append(band, el("text", attrs(
				"x", fmt.Sprintf("%.2f", x1+4),
				"y", "20",
				"fill", "#dce4d2",
				"font-size", "10",
				"font-family", "Inter, Segoe UI, system-ui, sans-serif",
			), txt(truncateLabel(label, maxChars))))
		}
		svgNodes = append(svgNodes, el("g", attrs("data-waveform-section", shotText(s, "id")), fragment(band...)))
	}

	// 2. Waveform peak + RMS envelope bars
	if n := len(a.Buckets); n > 0 {
		step := plotW / float64(n)
		barW := math.Max(1.2, step-0.8)
		peakBars := make([]any, 0, n)
		rmsBars := make([]any, 0, n)
		for i, b := range a.Buckets {
			x := plotX + float64(i)*step
			peakH := math.Max(2.0, b.Peak*2.0*waveHalf)
			rmsH := math.Max(1.4, b.RMS*2.0*waveHalf)
			peakBars = append(peakBars, el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x),
				"y", fmt.Sprintf("%.2f", waveMid-peakH/2),
				"width", fmt.Sprintf("%.2f", barW),
				"height", fmt.Sprintf("%.2f", peakH),
				"rx", "0.8",
				"fill", "#7fa16e",
				"opacity", "0.52",
			)))
			rmsBars = append(rmsBars, el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x),
				"y", fmt.Sprintf("%.2f", waveMid-rmsH/2),
				"width", fmt.Sprintf("%.2f", barW),
				"height", fmt.Sprintf("%.2f", rmsH),
				"rx", "0.8",
				"fill", "#d7e2c7",
				"opacity", "0.92",
			)))
		}
		svgNodes = append(svgNodes,
			el("g", attrs("data-waveform-peaks", "true"), fragment(peakBars...)),
			el("g", attrs("data-waveform-rms", "true"), fragment(rmsBars...)),
		)
	}

	// 3. Compact 3-band spectrum energy ribbon (low/mid/high)
	if n := len(a.Spectrum); n > 0 {
		step := plotW / float64(n)
		barW := math.Max(1.0, step-0.4)
		specBars := make([]any, 0, n*2)
		for i, sf := range a.Spectrum {
			x := plotX + float64(i)*step
			dominant := "#5f8d6b" // low
			energy := sf.Low
			if sf.Mid >= energy {
				energy = sf.Mid
				dominant = "#a7bf84"
			}
			if sf.High > energy {
				energy = sf.High
				dominant = "#e3b354"
			}
			h := math.Max(1.0, energy*(specH-2))
			specBars = append(specBars, el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x),
				"y", fmt.Sprintf("%.2f", specTop+specH-h),
				"width", fmt.Sprintf("%.2f", barW),
				"height", fmt.Sprintf("%.2f", h),
				"fill", dominant,
				"opacity", "0.85",
			)))
		}
		svgNodes = append(svgNodes, el("g", attrs("data-waveform-spectrum", "true"), fragment(specBars...)))
	}

	// 4. Detected beat / transient ticks
	if len(a.Beats) > 0 {
		beatNodes := make([]any, 0, len(a.Beats))
		for _, beat := range a.Beats {
			x := timeToX(beat.TimeSeconds)
			tickLen := 6.0 + beat.Strength*11.0
			beatNodes = append(beatNodes, el("g", attrs("data-waveform-beat", fmt.Sprintf("%.3f", beat.TimeSeconds)),
				el("title", txt(fmt.Sprintf("Beat · %.2fs (strength %.0f%%)", beat.TimeSeconds, beat.Strength*100))),
				el("line", attrs(
					"x1", fmt.Sprintf("%.2f", x),
					"y1", fmt.Sprintf("%.2f", waveTop),
					"x2", fmt.Sprintf("%.2f", x),
					"y2", fmt.Sprintf("%.2f", waveTop+tickLen),
					"stroke", "#e3b354",
					"stroke-width", "1.6",
					"opacity", "0.9",
				)),
				el("circle", attrs(
					"cx", fmt.Sprintf("%.2f", x),
					"cy", fmt.Sprintf("%.2f", waveTop),
					"r", "1.8",
					"fill", "#f0c869",
				)),
			))
		}
		svgNodes = append(svgNodes, el("g", attrs("data-waveform-beats", "true"), fragment(beatNodes...)))
	}

	// 5. Cue markers for the current soundtrack SHA-256
	cueCount := 0
	for _, c := range list(w.project, "music_cues") {
		if shotText(c, "track_sha256") != a.TrackSHA256 {
			continue
		}
		cueCount++
		start := number(c, "seconds")
		end := max(start, number(c, "end_seconds"))
		x1 := timeToX(start)
		x2 := timeToX(end)
		label := shotText(c, "label")
		cueParts := []any{
			el("title", txt(fmt.Sprintf("Cue: %s · %.2f–%.2fs", label, start, end))),
		}
		if x2 > x1+1 {
			cueParts = append(cueParts, el("rect", attrs(
				"x", fmt.Sprintf("%.2f", x1),
				"y", "32",
				"width", fmt.Sprintf("%.2f", x2-x1),
				"height", "116",
				"fill", "#d97757",
				"opacity", "0.14",
			)))
		}
		cueParts = append(cueParts,
			el("line", attrs(
				"x1", fmt.Sprintf("%.2f", x1),
				"y1", "26",
				"x2", fmt.Sprintf("%.2f", x1),
				"y2", "150",
				"stroke", "#d97757",
				"stroke-width", "1.8",
				"stroke-dasharray", "4 3",
			)),
			el("circle", attrs(
				"cx", fmt.Sprintf("%.2f", x1),
				"cy", "28",
				"r", "3.2",
				"fill", "#d97757",
			)),
		)
		svgNodes = append(svgNodes, el("g", attrs("data-waveform-cue", shotText(c, "id")), fragment(cueParts...)))
	}

	// 6. Time axis ticks
	const tickCount = 6
	axisNodes := make([]any, 0, tickCount+1)
	for i := 0; i <= tickCount; i++ {
		ratio := float64(i) / float64(tickCount)
		t := ratio * dur
		x := plotX + ratio*plotW
		anchor := "middle"
		if i == 0 {
			anchor = "start"
		} else if i == tickCount {
			anchor = "end"
		}
		axisNodes = append(axisNodes, el("text", attrs(
			"x", fmt.Sprintf("%.2f", x),
			"y", fmt.Sprintf("%.0f", axisY),
			"text-anchor", anchor,
			"fill", "#9eb0a2",
			"font-size", "10",
			"font-family", "Inter, Segoe UI, system-ui, sans-serif",
		), txt(formatAxisTime(t))))
	}
	svgNodes = append(svgNodes,
		el("g", attrs("data-waveform-axis", "true"), fragment(axisNodes...)),
		el("line", attrs(
			"x1", fmt.Sprintf("%.2f", plotX),
			"y1", "24",
			"x2", fmt.Sprintf("%.2f", plotX),
			"y2", "168",
			"stroke", "#f7f4e8",
			"stroke-width", "2",
			"opacity", "0.95",
			"data-waveform-playhead", "true",
		)),
	)

	svg := el("svg", attrs(
		"viewBox", fmt.Sprintf("0 0 %.0f %.0f", svgW, svgH),
		"width", "100%",
		"class", "waveform-interactive-svg",
		"role", "img",
		"data-waveform-svg", "true",
		"data-duration-seconds", fmt.Sprintf("%.6f", dur),
		"aria-label", fmt.Sprintf("Soundtrack waveform timeline (%s)", a.Loudness.Badge),
	), fragment(svgNodes...))

	metaText := fmt.Sprintf("%.1f kHz · %d ch · %d-bit PCM · Peak %.1f dBFS · %d beats · %d sections · %d cues",
		float64(a.SampleRate)/1000.0, a.Channels, a.BitsPerSample, a.Loudness.PeakDBFS, len(a.Beats), len(sections), cueCount)
	if a.Loudness.Silent {
		metaText = fmt.Sprintf("%.1f kHz · %d ch · %d-bit PCM · %d beats · %d sections · %d cues",
			float64(a.SampleRate)/1000.0, a.Channels, a.BitsPerSample, len(a.Beats), len(sections), cueCount)
	}

	panelChildren := []any{
		attrs("data-waveform-panel", "true"),
		cls("p", "eyebrow", txt("WAVEFORM · LOUDNESS & BEAT MAP")),
		el("p",
			cls("span", "status", attrs("data-loudness-badge", "true"), txt(a.Loudness.Badge)),
			txt(" · "),
			cls("span", "fine", txt(metaText)),
		),
		svg,
		cls("p", "fine waveform-transport-readout", attrs("role", "status", "data-waveform-readout", "true"), txt("Click anywhere on the waveform or any Cicada section row to audition.")),
		cls("p", "fine", txt("Bars: RMS & peak envelope · Bands: song sections · Amber ticks: detected beats · Dashed coral lines: cues · Bottom ribbon: low/mid/high spectrum energy.")),
		el("div", attrs("class", "button-row"),
			link("Waveform & spectrum JSON ↗", "/music/waveform?project="+url.QueryEscape(shotText(w.project, "id")), "button secondary"),
		),
	}

	if len(a.Beats) > 0 {
		parts := make([]string, 0, len(a.Beats))
		for _, b := range a.Beats {
			parts = append(parts, fmt.Sprintf("%.2fs", b.TimeSeconds))
		}
		panelChildren = append(panelChildren, el("details",
			el("summary", txt(fmt.Sprintf("Detected beat markers (%d)", len(a.Beats)))),
			cls("p", "fine", txt(strings.Join(parts, " · "))),
		))
	}

	return cls("div", "paper", panelChildren...)
}
