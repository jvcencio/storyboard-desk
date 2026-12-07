package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/highlight"
)

func (w workspacePage) cicadaPanel() gosx.Node {
	if w.project == nil {
		return gosx.Fragment()
	}

	starters := CicadaStarters()
	defaultStarter, _ := StarterCicadaScore("")
	savedScore := shotText(w.project, "cicada_score")
	saveForm := w.form("/cicada-save")
	editorScore := saveForm.value("cicada_score", savedScore)
	usingStarterFallback := false
	if strings.TrimSpace(editorScore) == "" {
		editorScore = defaultStarter.Source
		usingStarterFallback = true
	}

	parsed, parseErr := ParseCicadaScore(editorScore)
	var diags []CicadaDiagnostic
	if parseErr != nil {
		var ce *CicadaParseError
		if errors.As(parseErr, &ce) {
			diags = ce.Diagnostics
		} else {
			diags = []CicadaDiagnostic{{Line: 1, Code: "CICADA-ERROR", Message: parseErr.Error()}}
		}
	}

	engineBadge := "GoSX PCM16 Guide Synth Ready"
	if _, hasCLI := LookupCicadaBinary(); hasCLI {
		engineBadge = "Cicada CLI Renderer Detected"
	}

	// 1. Starter preset quick-load row
	starterNodes := make([]any, 0, len(starters))
	for _, st := range starters {
		sf := w.controls("/cicada-save")
		btnClass := "button secondary cicada-starter-btn"
		if strings.TrimSpace(editorScore) == strings.TrimSpace(st.Source) {
			btnClass += " is-active"
		}
		sf = append(sf,
			hidden("starter", st.ID),
			el("button", attrs("type", "submit", "class", btnClass, "title", st.Description),
				cls("span", "cicada-starter-title", txt(st.Name)),
				cls("span", "cicada-starter-badge", txt(st.Badge)),
			),
		)
		starterNodes = append(starterNodes, el("form", sf...))
	}

	// 2. Score editor form (POST /cicada-save)
	textarea := el("textarea",
		attrs(
			"name", "cicada_score",
			"rows", "14",
			"maxlength", "65536",
			"spellcheck", "false",
			"class", "cicada-textarea",
			"data-cicada-editor", "true",
		),
		saveForm.validationAttrs("cicada_score"),
		txt(editorScore),
	)
	saveControls := saveForm.controls()
	saveControls = append(saveControls,
		saveForm.label("Cicada score (.cicada · Edition 1 song or Edition 2 arrange)", "cicada_score", textarea),
		el("div", attrs("class", "cicada-action-row"),
			el("button", attrs("type", "submit", "class", "button secondary"), txt("Save score")),
		),
	)

	// 3. Progressive WebMCP Sync Form & Synthesize WAV Form
	syncControls := w.controls("/cicada-sync")
	syncControls = append(syncControls,
		webmcpFormAttrs(
			"storyboard_sync_cicada_score",
			"Parse the Cicada score and sync exact bar-timed song sections and cues onto the storyboard.",
		),
		attrs("class", "cicada-inline-form"),
	)
	if usingStarterFallback {
		syncControls = append(syncControls, hidden("starter_fallback", defaultStarter.ID))
	}
	syncControls = append(syncControls, button("Sync song sections & cues from score"))

	renderControls := w.controls("/cicada-render")
	renderControls = append(renderControls, attrs("class", "cicada-inline-form"))
	if usingStarterFallback {
		renderControls = append(renderControls, hidden("starter_fallback", defaultStarter.ID))
	}
	renderControls = append(renderControls,
		el("button", attrs("type", "submit", "class", "button primary"), txt("Synthesize soundtrack WAV from score")),
	)

	children := []any{
		attrs("id", "cicada-score-bridge", "data-cicada-panel", "true"),
		el("div", attrs("class", "cicada-header"),
			el("div",
				cls("p", "eyebrow", txt("CICADA SCORE & SECTION BRIDGE")),
				el("h3", txt("Cicada Score & Section Bridge")),
			),
			cls("span", "cicada-engine-pill", attrs("data-cicada-engine", "true"), txt(engineBadge)),
		),
		cls("p", "fine", txt("Author or load a Cicada score (Edition 1 song scenes or Edition 2 arrange timeline) to derive frame-accurate song sections, bar cues, and a beat-locked stereo PCM WAV guide soundtrack.")),
		cls("div", "cicada-starters", attrs("aria-label", "Starter Cicada scores"), fragment(starterNodes...)),
	}

	if len(diags) > 0 {
		items := make([]any, 0, len(diags))
		for _, d := range diags {
			loc := "Score"
			if d.Line > 0 {
				loc = fmt.Sprintf("Line %d", d.Line)
			}
			items = append(items, el("li",
				cls("span", "cicada-diag-code", txt(loc+" · "+d.Code)),
				txt(" "+d.Message),
			))
		}
		children = append(children, cls("div", "error cicada-diagnostics", attrs("role", "alert", "data-cicada-diagnostics", "true"),
			el("strong", txt("Cicada score diagnostics")),
			el("ul", fragment(items...)),
		))
	}

	children = append(children,
		cls("div", "cicada-workbench",
			cls("div", "cicada-editor-col",
				el("form", saveControls...),
				cls("div", "cicada-cta-bar",
					el("form", syncControls...),
					el("form", renderControls...),
				),
			),
			cls("div", "cicada-preview-col",
				cls("p", "eyebrow", txt(fmt.Sprintf("HIGHLIGHTED SCORE PREVIEW · %d LINES", highlight.LineCount(editorScore)))),
				renderCicadaHighlightedCode(editorScore),
			),
		),
	)

	if parsed != nil {
		hasSoundtrack := object(w.project, "soundtrack") != nil && shotText(object(w.project, "soundtrack"), "path") != ""
		children = append(children, renderCicadaArrangementTable(parsed, hasSoundtrack))
	}

	return cls("section", "paper cicada-card", children...)
}

func renderCicadaHighlightedCode(source string) gosx.Node {
	trimmed := strings.TrimRight(source, "\n")
	lines := strings.Split(trimmed, "\n")
	rows := make([]any, 0, len(lines))
	for idx, line := range lines {
		spans := TokenizeCicadaLine(line)
		codeParts := make([]any, 0, max(1, len(spans)))
		if len(spans) == 0 {
			codeParts = append(codeParts, txt(" "))
		}
		for _, tok := range spans {
			switch tok.Type {
			case CicadaTokKeyword:
				codeParts = append(codeParts, cls("span", "cicada-kw", txt(tok.Text)))
			case CicadaTokString:
				codeParts = append(codeParts, cls("span", "cicada-str", txt(tok.Text)))
			case CicadaTokNumber:
				codeParts = append(codeParts, cls("span", "cicada-num", txt(tok.Text)))
			case CicadaTokComment:
				codeParts = append(codeParts, cls("span", "cicada-comment", txt(tok.Text)))
			case CicadaTokPosition:
				codeParts = append(codeParts, cls("span", "cicada-pos", txt(tok.Text)))
			default:
				codeParts = append(codeParts, txt(tok.Text))
			}
		}
		rows = append(rows, cls("span", "cicada-code-line",
			cls("span", "cicada-lineno", attrs("aria-hidden", "true"), txt(strconv.Itoa(idx+1))),
			cls("span", "cicada-line-tokens", fragment(codeParts...)),
		))
	}
	return cls("pre", "cicada-preview", attrs("data-cicada-highlight", "true", "tabindex", "0"),
		el("code", fragment(rows...)),
	)
}

func renderCicadaArrangementTable(score *CicadaScore, hasSoundtrack bool) gosx.Node {
	title := score.Title
	if title == "" {
		title = "Untitled Score"
	}
	summary := fmt.Sprintf("%s · Edition %d (%s) · %d/%d · Key %s %s · %d bars · %.2fs total · %d cues",
		title,
		score.Edition,
		score.ArrangementMode,
		score.MeterBeats,
		score.MeterUnit,
		strings.ToUpper(score.KeyRoot),
		score.KeyMode,
		score.TotalBars,
		score.DurationSeconds,
		len(score.Cues),
	)

	bodyRows := make([]any, 0, len(score.Sections))
	for _, sec := range score.Sections {
		barRange := fmt.Sprintf("Bar %d (%d)", sec.BarStart, sec.BarCount)
		if sec.BarCount > 1 {
			barRange = fmt.Sprintf("Bars %d–%d (%d)", sec.BarStart, sec.BarStart+sec.BarCount-1, sec.BarCount)
		}
		tempoText := fmt.Sprintf("%.3g BPM", sec.BPM)
		if sec.EndBPM > 0 && math.Abs(sec.EndBPM-sec.BPM) >= 0.001 {
			tempoText = fmt.Sprintf("%.3g→%.3g BPM", sec.BPM, sec.EndBPM)
		}
		auditionAttrs := attrs(
			"type", "button",
			"class", "button secondary cicada-audition-btn",
			"data-audition-start", fmt.Sprintf("%.3f", sec.StartSeconds),
			"data-audition-end", fmt.Sprintf("%.3f", sec.EndSeconds),
			"data-audition-label", sec.Label,
			"aria-pressed", "false",
		)
		if !hasSoundtrack {
			auditionAttrs = append(auditionAttrs, attrs("disabled", "disabled", "title", "Synthesize or upload a soundtrack WAV first")...)
		} else {
			auditionAttrs = append(auditionAttrs, attrs("title", fmt.Sprintf("Audition %s (%.2f–%.2fs)", sec.Label, sec.StartSeconds, sec.EndSeconds))...)
		}
		bodyRows = append(bodyRows, el("tr", attrs("data-cicada-section-row", strconv.Itoa(sec.Index)),
			el("td", attrs("class", "cicada-col-num"), txt(strconv.Itoa(sec.Index))),
			el("td",
				el("strong", txt(sec.Label)),
				txt(" "),
				cls("span", "cicada-tag-pill", txt(sec.Kind)),
			),
			el("td", attrs("class", "cicada-col-mono"), txt(barRange)),
			el("td", attrs("class", "cicada-col-mono"), txt(tempoText)),
			el("td", attrs("class", "cicada-col-mono"), txt(fmt.Sprintf("%.3f–%.3fs", sec.StartSeconds, sec.EndSeconds))),
			el("td", attrs("class", "cicada-col-mono"), txt(fmt.Sprintf("%.3fs", sec.Duration))),
			el("td", el("button", auditionAttrs, txt("▶ Play"))),
		))
	}

	return cls("div", "cicada-schedule", attrs("data-cicada-schedule", "true"),
		el("div", attrs("class", "cicada-schedule-head"),
			cls("p", "eyebrow", txt("EXTRACTED SECTION & BAR CUE SCHEDULE")),
			cls("p", "fine", txt(summary)),
		),
		cls("div", "cicada-table-wrap",
			cls("table", "cicada-table",
				el("thead",
					el("tr",
						el("th", attrs("scope", "col"), txt("#")),
						el("th", attrs("scope", "col"), txt("Scene")),
						el("th", attrs("scope", "col"), txt("Bars")),
						el("th", attrs("scope", "col"), txt("Tempo")),
						el("th", attrs("scope", "col"), txt("Start – End")),
						el("th", attrs("scope", "col"), txt("Duration")),
						el("th", attrs("scope", "col"), txt("Audition")),
					),
				),
				el("tbody", fragment(bodyRows...)),
			),
		),
	)
}
