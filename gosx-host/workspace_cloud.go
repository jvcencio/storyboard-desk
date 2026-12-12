package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

// Audition precisely the local WAV that Submit checks against the saved quote.
func (h *workspaceHandler) falDialoguePreview(rw http.ResponseWriter, r *http.Request) {
	qid, pid := r.URL.Query().Get("quote"), r.URL.Query().Get("project")
	if !preparedJobID.MatchString(qid) {
		http.NotFound(rw, r)
		return
	}
	q, err := h.store.auxJSON("", "cloud/quotes/"+qid+".json", nil)
	if err != nil || shotText(q, "project_id") != pid || shotText(q, "model") != falModel || !boolean(q, "generate_audio") {
		http.NotFound(rw, r)
		return
	}
	p, err := h.store.Load(pid)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	shot, err := findShot(p, shotText(q, "shot_id"))
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	cloud, err := h.store.Cloud()
	if err != nil {
		http.Error(rw, "Cannot open dialogue preview", http.StatusInternalServerError)
		return
	}
	ref, audio, err := cloud.dialogueRef(p, shot, number(q, "duration"))
	for _, quoted := range list(q, "refs") {
		if err == nil && shotText(quoted, "role") == "dialogue" && shotText(ref, "sha256") == shotText(quoted, "sha256") {
			rw.Header().Set("Content-Type", "audio/wav")
			rw.Header().Set("Cache-Control", "no-store")
			http.ServeContent(rw, r, "fal-dialogue.wav", time.Time{}, bytes.NewReader(audio))
			return
		}
	}
	http.Error(rw, "The dialogue reference changed. Prepare a new request to hear it.", http.StatusConflict)
}

func (h *workspaceHandler) cloudCommand(rw http.ResponseWriter, r *http.Request, id string, rev int, values url.Values) (ProjectDocument, error) {
	cloud, err := h.store.Cloud()
	if err != nil {
		return nil, err
	}
	if r.URL.Path == "/cloud-submit" || r.URL.Path == "/cloud-reconcile" || r.URL.Path == "/cloud-resume" {
		folder, key := "jobs", "job"
		if r.URL.Path == "/cloud-submit" {
			folder, key = "quotes", "quote"
		}
		entryID := values.Get(key)
		if !preparedJobID.MatchString(entryID) {
			return nil, fmt.Errorf("invalid cloud request")
		}
		entry, e := h.store.auxJSON("", "cloud/"+folder+"/"+entryID+".json", nil)
		if e != nil || entry == nil || shotText(entry, "project_id") != id {
			return nil, fmt.Errorf("choose a request in this project")
		}
		if values.Get("view") == "scene-audio" {
			p, e := h.store.Load(id)
			if e != nil {
				return nil, e
			}
			shot, e := findShot(p, values.Get("shot"))
			if e != nil || !voiceModel(shotText(entry, "model")) || shotText(shot, "scene") != shotText(entry, "scene") {
				return nil, fmt.Errorf("choose a voice request for this scene")
			}
		}
	}
	switch r.URL.Path {
	case "/fal-connect":
		err = cloud.ConnectFal(id)
	case "/fal-bill":
		err = cloud.RefreshFalBill(id, values.Get("job"))
	case "/cloud-connect":
		err = cloud.Connect(id)
	case "/cloud-allowance":
		var n float64
		n, err = strconv.ParseFloat(values.Get("allowance"), 64)
		if err == nil {
			err = cloud.Allowance(id, n)
		}
	case "/cloud-brief":
		err = cloud.CreateBrief(id)
	case "/cloud-approve-brief":
		err = cloud.ApproveBrief(id, values.Get("hash"))
	case "/scene-voice-price":
		var quotes []ProjectDocument
		quotes, err = cloud.prepareVoices(id, values.Get("shot"), rev, values.Get("original_take"), values.Get("voice"), values.Get("script"))
		if err == nil {
			http.Redirect(rw, r, pageURL(id, "scene-audio", values.Get("shot"), values.Get("scene_filter"))+"&quote="+shotText(quotes[0], "id")+"#scene-voice", 303)
		}
	case "/cloud-prepare":
		var raw ProjectDocument
		raw, err = formDocument(values)
		if err == nil {
			if values.Has("duration") {
				var n float64
				n, err = strconv.ParseFloat(values.Get("duration"), 64)
				if err == nil && finite(n) {
					raw["duration"] = rawValue(n)
				} else {
					err = fmt.Errorf("enter a valid duration")
				}
			}
			raw["use_dialogue"] = rawValue(values.Get("use_dialogue") == "true")
			ids := values["reference_ids"]
			if ids == nil {
				ids = []string{}
			}
			raw["reference_ids"] = rawValue(ids)
			if raw["reference_ids"] == nil {
				raw["reference_ids"] = rawValue([]string{})
			}
			if err == nil {
				var q ProjectDocument
				q, err = cloud.Prepare(id, values.Get("shot"), rev, raw)
				if err == nil {
					http.Redirect(rw, r, pageURL(id, "generate", values.Get("shot"), "")+"&quote="+url.QueryEscape(shotText(q, "id")), 303)
					return nil, nil
				}
			}
		}
	case "/cloud-submit":
		var job ProjectDocument
		job, err = cloud.Submit(values.Get("quote"), values.Get("confirmed") == "true")
		if err == nil && shotText(job, "status") == "queued" {
			_, err = cloud.Process(shotText(job, "id"))
		}
	case "/cloud-resume":
		_, err = cloud.Process(values.Get("job"))
	case "/cloud-reconcile":
		_, err = cloud.Reconcile(values.Get("job"))
	default:
		err = fmt.Errorf("unknown generation operation")
	}
	return nil, err
}
func (w workspacePage) generation() gosx.Node {
	if w.hasTrial() {
		return cls("section", "paper", el("h2", txt("Generation history")), el("p", txt("Generation receipts stayed in the original workspace. Use read-only inspection there to check unfinished work. This temporary trial cannot submit or resume requests.")))
	}
	if w.cloudError != "" {
		return cls("div", "error", txt(w.cloudError))
	}
	state := w.cloudState
	if w.labMode() {
		content := []any{el("h2", txt("Generation history")), el("p", txt("These receipts belong to the temporary copy. The lab cannot submit or resume provider requests."))}
		jobs := list(state, "jobs")
		if len(jobs) == 0 {
			content = append(content, el("p", txt("No generation receipts in this project.")))
		}
		for _, j := range jobs {
			content = append(content, cls("article", "paper", el("h3", txt(shotText(j, "model")+" · "+shotText(j, "status"))), el("p", txt(shotText(j, "message"))), el("p", txt(cloudCostCaption(j)))))
		}
		return cls("section", "paper", content...)
	}
	pollerNote := "Background video-job polling is off by default (opt-in via STORYBOARD_CLOUD_POLL=1). Manual checks never submit duplicate requests."
	if diag := w.store.videoPollerDiagnostic(); diag.Enabled {
		pollerNote = fmt.Sprintf("Background video-job watchdog active (%d polls, %d errors) · checks only confirmed in-flight video jobs with a provider ID.", diag.Polls, diag.Errors)
	}
	content := []any{el("h2", txt("Generate images & video")), el("p", txt("Review a production brief, set an allowance, then inspect the exact request before confirming a paid submission. New media arrives unselected.")), el("p", txt(shotText(state, "connection_message"))), cls("p", "fine", attrs("data-cloud-poller", "true"), txt(pollerNote))}
	content = append(content, w.spendSummary())
	f := w.controls("/cloud-connect")
	f = append(f, button("Check OpenRouter connection"))
	content = append(content, el("form", f...))
	f = w.controls("/fal-connect")
	f = append(f, button("Check fal connection"))
	falMessage := "Use Set Up fal Key.command to save your key in Mac Keychain."
	if boolean(state, "fal_connected") {
		falMessage = "fal connected · Seedance pricing verified."
	}
	content = append(content, el("form", f...), el("p", txt(falMessage)))
	f = w.controls("/cloud-allowance")
	f = append(f, w.field("/cloud-allowance", "Total project allowance (USD)", "allowance", fmt.Sprint(number(state, "allowance_usd")), "number"), button("Set allowance"))
	content = append(content, el("p", txt(fmt.Sprintf("Committed charges and reservations: $%.4f", number(state, "committed_usd")))), el("form", f...))
	f = w.controls("/cloud-brief")
	f = append(f, button("Prepare / refresh production brief"))
	content = append(content, el("form", f...))
	if brief := object(state, "brief"); brief != nil {
		f = w.controls("/cloud-approve-brief")
		hash := pythonDigest(object(brief, "content"))
		f = append(f, hidden("hash", hash), el("pre", txt(jsonText(object(brief, "content")))), button("Approve this production brief"))
		content = append(content, el("details", attrs("class", "paper"), el("summary", txt("Review production brief")), el("form", f...)))
	}
	selector := []any{attrs("method", "get", "action", "/"), hidden("project", shotText(w.project, "id")), hidden("view", "generate"), w.shotSelector("shot", shotText(w.shot, "id")), button("Choose shot")}
	content = append(content, el("form", selector...))
	f = w.controls("/cloud-prepare")
	f = append(f, attrs("data-cloud-form", "true"))
	f = append(f, w.selectField("/cloud-prepare", "Output", "kind", "image", []string{"image", "video"}))
	models := []any{attrs("name", "model")}
	hasLastFrameModel := false
	for _, key := range []string{"image_models", "video_models"} {
		for _, m := range list(state, key) {
			supportsLast := key == "video_models" && modelSupportsLastFrame(m)
			if supportsLast {
				hasLastFrameModel = true
			}
			models = append(models, el("option", attrs("value", shotText(m, "id"), "data-kind", strings.TrimSuffix(key, "_models"), "data-last-frame", strconv.FormatBool(supportsLast)), txt(shotText(m, "name"))))
		}
	}
	f = append(f, el("label", txt("Model"), el("select", models...)), w.field("/cloud-prepare", "Exact generation prompt", "prompt", shotText(promptPackage(w.project, w.shot, "grok"), "composition"), "textarea"), w.selectField("/cloud-prepare", "Video duration", "duration", "8", []string{"4", "6", "8", "12"}), w.selectField("/cloud-prepare", "Video resolution", "resolution", "720p", []string{"720p", "1080p", "4K"}))
	if hasLastFrameModel {
		endOpts := []any{attrs("name", "end_asset"), el("option", attrs("value", ""), txt("None (single-frame video)"))}
		for _, r := range cloudImages(w.project) {
			endOpts = append(endOpts, el("option", attrs("value", shotText(r, "id")), txt(shotText(r, "label"))))
		}
		f = append(f, el("label", attrs("data-video-end-frame", "true"), txt("End frame (optional · Veo 3.1 last_frame transition)"), el("select", endOpts...)))
	}
	dialogueLabel := "Use the project dialogue WAV for timing and generate synchronized sound. Match the take duration to the WAV."
	if audioFirst(w.project) {
		dialogueLabel = "Send this shot’s locked audio excerpt to fal for synchronized sound."
		timing := timingForScene(w.project, w.shot)
		label := "Lock the scene performance before animating"
		if a := lockedPerformance(w.project, w.shot, timing); a != nil {
			label = "Locked performance · " + shotText(a, "original_name")
		}
		content = append(content, link(label, w.href("scene-audio", shotText(w.shot, "id")), "button secondary"))
	}
	f = append(f, el("label", attrs("data-fal-dialogue", "true"), el("input", attrs("name", "use_dialogue", "type", "checkbox", "value", "true")), txt(dialogueLabel)))
	refs := []any{el("legend", txt("Image references · up to six for images; video uses the approved starter"))}
	studyID := selectedTextureStudy(w.shot)
	for _, r := range cloudImages(w.project) {
		input := attrs("type", "checkbox", "name", "reference_ids", "value", shotText(r, "id"))
		if studyID != "" && studyID == shotText(r, "id") {
			input = append(input, attrs("checked", "checked")...)
		}
		refs = append(refs, el("label", txt(shotText(r, "label")), el("input", input)))
	}
	pkg := promptPackage(w.project, w.shot, "grok")
	f = append(f, el("textarea", attrs("data-default-fal", "true", "hidden", "hidden"), txt(shotText(pkg, "animation")+"\nUse @Image1 as the character and framing reference.")))
	f = append(f, el("textarea", attrs("data-default-image", "true", "hidden", "hidden"), txt(shotText(pkg, "composition"))), el("textarea", attrs("data-default-video", "true", "hidden", "hidden"), txt(shotText(pkg, "animation")+"\nSilent picture only. No speech, music or effects.")))
	f = append(f, el("fieldset", refs...), button("Prepare request · no paid call"))
	content = append(content, cls("div", "paper", el("h3", txt(shotText(w.shot, "title"))), el("form", f...)))
	if q := w.quote; q != nil {
		f = w.controls("/cloud-submit")
		format := shotText(q, "resolution")
		if shotText(q, "kind") == "video" {
			format = fmt.Sprintf("%.0f s · %s · %s", number(q, "duration"), format, shotText(q, "aspect"))
		}
		f = append(f, hidden("quote", w.quoteID), el("h2", txt("Review this exact request")), el("p", txt(fmt.Sprintf("%s · %s · %s · reservation $%.4f", shotText(q, "kind"), shotText(q, "model"), format, number(q, "reserved_usd")))), el("pre", txt(shotText(q, "prompt"))), el("p", txt(shotText(q, "price_note"))))
		for _, ref := range list(q, "refs") {
			if shotText(ref, "role") == "dialogue" {
				src := "/fal-dialogue.wav?" + url.Values{"project": {shotText(q, "project_id")}, "quote": {w.quoteID}}.Encode()
				f = append(f, el("p", txt("Dialogue · "+shotText(ref, "title"))), el("audio", attrs("controls", "controls", "src", src)))
				continue
			}
			label := shotText(ref, "title")
			switch shotText(ref, "role") {
			case "first_frame":
				label = "Start frame (first_frame) · " + label
			case "last_frame":
				label = "End frame (last_frame) · " + label
			}
			f = append(f, el("p", txt(label)), el("img", attrs("class", "reference-image", "src", mediaURL(shotText(w.project, "id"), shotText(ref, "path")), "alt", label)))
		}
		total := number(state, "committed_usd") + number(q, "reserved_usd")
		allowance := number(state, "allowance_usd")
		overBudget := exceedsAllowance(total, allowance)
		if overBudget {
			f = append(f, el("p", txt(fmt.Sprintf("This request exceeds the available allowance by $%.4f.", total-allowance))))
		}
		if boolean(q, "needs_starter") {
			f = append(f, el("p", txt("Audio and price preview. Approve a starter image for this shot, then prepare a fresh request to generate.")))
		} else if !overBudget {
			f = append(f, w.field("/cloud-submit", "I reviewed the exact prompt, references and reservation", "confirmed", "false", "checkbox"), button("Confirm one paid generation request"))
		}
		content = append(content, cls("section", "paper quote", el("form", f...)))
	}
	for _, j := range list(state, "jobs") {
		content = append(content, w.cloudJobCard(j))
	}
	return el("section", content...)
}

func (w workspacePage) jobControls(path string) []any {
	f := w.controls(path)
	if w.view == "scene-audio" {
		f = append(f, hidden("comparison_quote", w.quoteID))
	}
	return f
}
func (w workspacePage) cloudJobCard(j ProjectDocument) gosx.Node {
	f := w.jobControls("/cloud-resume")

	f = append(f, hidden("job", shotText(j, "id")), el("h3", txt(shotText(j, "model")+" · "+shotText(j, "status"))), el("p", txt(shotText(j, "message"))), el("p", txt(cloudCostCaption(j))), el("small", txt("SBD job "+shotText(j, "id")+" · "+shotText(j, "remote_id"))))
	if shotText(j, "kind") != "review" && !boolean(j, "external") && !cloudJobRuleFor(j).final && (shotText(j, "remote_id") != "" || shotText(j, "result_file") != "" || shotText(j, "status") == "queued") {
		f = append(f, button("Check / recover this existing job"))
	}
	var bill gosx.Node
	if shotText(j, "provider") == "fal" && shotText(j, "remote_id") != "" && cloudJobRuleFor(j).final && nullJSON(j["actual_cost_usd"]) {
		bill = el("form", append(w.jobControls("/fal-bill"), hidden("job", shotText(j, "id")), button("Check fal charge"))...)
	}
	var reconcile gosx.Node
	if shotText(j, "status") == "unknown" {
		// The app cannot learn what happened to this request. The shot
		// stays closed to new paid jobs until the person says they looked.
		reconcile = el("form", append(w.jobControls("/cloud-reconcile"), hidden("job", shotText(j, "id")),
			el("p", txt("This shot takes no new request until you have checked your provider activity for this one. The reservation stays either way.")),
			el("button", attrs("type", "submit", "class", "button secondary"), txt("I checked provider activity for this request")))...)
	}
	return cls("article", "paper", attrs("data-cloud-job", shotText(j, "id")), el("form", f...), bill, reconcile)
}

func cloudCostCaption(j ProjectDocument) string {
	charge := "awaiting receipt"
	if value, ok := j["usage_cost_usd"]; ok && !nullJSON(value) {
		charge = fmt.Sprintf("$%.4f from billed units, before any discount", number(j, "usage_cost_usd"))
	}
	if value, ok := j["actual_cost_usd"]; ok && !nullJSON(value) {
		charge = fmt.Sprintf("charged $%.4f", number(j, "actual_cost_usd"))
	}
	if src := shotText(j, "billing_source"); src != "" && !nullJSON(j["actual_cost_usd"]) {
		charge = fmt.Sprintf("$%.6f · %s", number(j, "actual_cost_usd"), src)
	}
	label := "Reserved"
	if voiceModel(shotText(j, "model")) {
		label = "Estimated"
	}
	return fmt.Sprintf("%s $%.4f · %s", label, number(j, "reserved_usd"), charge)
}
