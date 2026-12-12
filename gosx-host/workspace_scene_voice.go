package main

import (
	"fmt"
	"unicode/utf8"

	"m31labs.dev/gosx"
)

func (w workspacePage) sceneVoiceOptions(timing sceneTiming) gosx.Node {
	if w.labMode() {
		return cls("p", "fine", txt("In the lab you can record or import performances and compare them locally."))
	}
	const path = "/scene-voice-price"
	scene := shotText(w.shot, "scene")
	state := w.cloudState
	voice, script, original := "Rachel", sceneScript(timing), ""
	if len(w.voiceQuotes) > 0 {
		script = ""
	}
	for _, q := range w.voiceQuotes {
		voice, original = shotText(q, "voice"), shotText(q, "original_id")
		if shotText(q, "model") == falVoiceTTS {
			script = shotText(q, "prompt")
		}
	}
	form := w.form(path)
	original = form.value("original_take", original)
	var recordings []ProjectDocument
	for _, take := range list(w.project, "scene_audio_takes") {
		if shotText(take, "scene") == scene && shotText(take, "source") == "Recorded performance" {
			recordings = append(recordings, take)
		}
	}
	if original == "" && len(w.voiceQuotes) == 0 && form.Rejected == nil && len(recordings) > 0 {
		original = shotText(recordings[len(recordings)-1], "id")
	}
	opts := []any{attrs("name", "original_take"), el("option", attrs("value", ""), txt("Script only"))}
	for _, take := range recordings {
		a := attrs("value", shotText(take, "id"))
		if shotText(take, "id") == original {
			a = append(a, gosx.Attr("selected", "selected"))
		}
		opts = append(opts, el("option", a, txt(fmt.Sprintf("%s · %.2f s", shotText(take, "original_name"), number(take, "duration_seconds")))))
	}
	content := []any{attrs("id", "scene-voice"), el("h2", txt("Voice takes through fal")), el("p", txt("Your original costs $0 to record. Compare a change of voice with a new reading of the script. Each paid take uses the target voice you choose."))}
	if w.cloudError != "" {
		content = append(content, cls("p", "error", txt(w.cloudError)))
	}
	control := append(form.controls(), el("label", txt("Original recording"), el("select", opts...)), el("label", txt("Target voice name or ElevenLabs voice ID"), el("input", attrs("name", "voice", "list", "fal-voice-options", "maxlength", "128", "required", "required", "value", form.value("voice", voice)))),
		el("datalist", attrs("id", "fal-voice-options"), el("option", attrs("value", "Rachel")), el("option", attrs("value", "Aria")), el("option", attrs("value", "George")), el("option", attrs("value", "Daniel"))),
		form.field("Spoken lines for TTS · add direction such as [whispers]", "script", script, "textarea"), button("Get fal estimates"))
	content = append(content, el("form", control...))
	allowance, committed := number(state, "allowance_usd"), number(state, "committed_usd")
	remaining := allowance - committed
	budget := append(w.jobControls("/cloud-allowance"), el("label", txt("Total project allowance (USD)"), el("input", attrs("type", "number", "name", "allowance", "min", "0", "max", "1000", "step", "any", "required", "required", "value", fmt.Sprint(number(state, "allowance_usd"))))), button("Save project allowance"))
	balance := fmt.Sprintf("$%.4f available", remaining)
	if exceedsAllowance(committed, allowance) {
		balance = fmt.Sprintf("$%.4f over budget", -remaining)
	}
	content = append(content, el("details", el("summary", txt("Project allowance · "+balance)), el("form", budget...)))
	jobs := list(state, "jobs")
	var estimates []any
	var unsubmitted int
	var pairCost float64
	for _, q := range w.voiceQuotes {
		model := shotText(q, "model")
		rate := number(object(q, "rate"), "unit_price")
		title := voiceLabel(model)
		summary := fmt.Sprintf("%d characters at $%g per 1,000 · Eleven v3", utf8.RuneCountInString(shotText(q, "prompt")), rate)
		input := el("pre", txt(shotText(q, "prompt")))
		if model == falVoiceChange {
			summary = fmt.Sprintf("%.2f seconds · $%g per minute · one-minute minimum. SBD reserves each started minute.", number(q, "duration"), rate)
			if number(q, "reserved_usd") != voiceReservation(q) {
				summary = fmt.Sprintf("%.2f seconds · earlier prorated estimate at $%g per minute", number(q, "duration"), rate)
			}
			input = el("p", txt("Sends "+shotText(q, "original_name")+" to fal. Longer recordings use a mono transfer copy."))
		}
		nodes := []any{attrs("data-voice-estimate", model), el("h3", txt(title)), el("p", txt(fmt.Sprintf("Estimated $%.4f · %s", number(q, "reserved_usd"), shotText(q, "voice")))), el("p", txt(summary)), input}
		var existing ProjectDocument
		for _, j := range jobs {
			if shotText(j, "id") == shotText(q, "id") {
				existing = j
				break
			}
		}
		cost := number(q, "reserved_usd")
		stale := cost != voiceReservation(q)
		if existing == nil && !stale {
			unsubmitted++
			pairCost += cost
		}
		if existing != nil {
			nodes = append(nodes, el("p", txt("Request · "+shotText(existing, "status"))))
			if aid := shotText(existing, "asset_id"); aid != "" {
				nodes = append(nodes, link("Audition this take", "#performance-"+aid, "button secondary"))
			}
		} else if stale {
			nodes = append(nodes, el("p", txt("Get fresh fal estimates to use current billing.")))
		} else if exceedsAllowance(committed+cost, allowance) {
			nodes = append(nodes, el("p", txt(fmt.Sprintf("This take exceeds the available allowance by $%.4f.", cost-remaining))))
		} else {
			f := append(w.jobControls("/cloud-submit"), hidden("quote", shotText(q, "id")), hidden("confirmed", "true"), button(fmt.Sprintf("Generate %s · est. $%.4f", title, cost)))
			nodes = append(nodes, el("form", f...))
		}
		estimates = append(estimates, cls("article", "paper take-card", nodes...))
	}
	if unsubmitted == 2 {
		message := fmt.Sprintf("Both takes together are estimated at $%.4f.", pairCost)
		if exceedsAllowance(committed+pairCost, allowance) {
			message += fmt.Sprintf(" The pair exceeds the available allowance by $%.4f.", pairCost-remaining)
		}
		content = append(content, el("p", txt(message)))
	}
	if len(estimates) > 0 {
		content = append(content, cls("div", "media-grid", estimates...))
	}
	var receipts []any
	for _, j := range jobs {
		if voiceModel(shotText(j, "model")) && shotText(j, "scene") == scene {
			if shotText(j, "status") == "done" {
				receipts = append(receipts, w.cloudJobCard(j))
			} else {
				content = append(content, w.cloudJobCard(j))
			}
		}
	}
	if len(receipts) > 0 {
		content = append(content, el("details", append([]any{el("summary", txt("Completed voice requests and receipts"))}, receipts...)...))
	}
	return cls("section", "paper", content...)
}
