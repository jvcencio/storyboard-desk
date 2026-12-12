package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"m31labs.dev/gosx"
)

func (w workspacePage) sceneAudioView() gosx.Node {
	if w.shot == nil {
		return cls("section", "paper", txt("Choose a shot to open its scene."))
	}
	if w.inspection() {
		return w.inspectPerformances()
	}
	mode := w.controls("/scene-audio-mode")
	switch {
	case boolean(w.project, "music_video"):
		mode = append(mode, el("p", txt("This project follows its song in Music & lyrics.")))
	case audioFirst(w.project):
		mode = append(mode, hidden("enabled", "false"), el("p", txt("Animation requires a locked performance for each scene.")), button("Turn off audio-first production"))
	default:
		mode = append(mode, hidden("enabled", "true"), button("Use audio-first production for this project"))
	}
	scene := shotText(w.shot, "scene")
	name := scene
	if name == "" {
		name = "Unassigned scene"
	}
	choose := el("form", attrs("method", "get", "action", "/"), hidden("project", shotText(w.project, "id")), hidden("view", "scene-audio"), w.shotSelector("shot", shotText(w.shot, "id")), button("Open scene"))
	timing := timingForScene(w.project, w.shot)
	locked := lockedPerformance(w.project, w.shot, timing)
	lock := object(object(w.project, "scene_audio_locks"), scene)
	status := "Choose a performance to lock."
	if locked != nil {
		status = "Locked · " + shotText(locked, "original_name")
	} else if lock != nil {
		status = "Script or timing changed. Listen again and lock the performance for this cut."
	}
	cuts := w.form("/scene-audio-cuts")
	rows := []any{}
	clock := 0.0
	for _, shot := range timing.shots {
		end := clock + number(shot, "duration")
		line := shotText(shot, "dialogue")
		if line == "" {
			line = shotText(shot, "narration")
		}
		if line == "" {
			line = shotText(shot, "sound")
		}
		if line == "" {
			line = "—"
		}
		rows = append(rows, el("tr", el("td", el("input", attrs("type", "number", "step", "0.001", "min", "1", "required", "required", "aria-label", "Cut after "+shotText(shot, "title"), "name", "end_"+shotText(shot, "id"), "value", cuts.value("end_"+shotText(shot, "id"), fmt.Sprint(roundSeconds(end)))))), el("td", link(shotText(shot, "title"), w.href("board", shotText(shot, "id"))+"#shot-editor", "")), el("td", txt(line))))
		clock = end
	}
	parents := []any{attrs("name", "parent"), el("option", attrs("value", ""), txt("Choose if available"))}
	importForm := w.form("/upload")
	var cards []any
	for _, a := range list(w.project, "scene_audio_takes") {
		if shotText(a, "scene") != scene {
			continue
		}
		aid := shotText(a, "id")
		option := attrs("value", aid)
		if importForm.value("parent", "") == aid {
			option = append(option, gosx.Attr("selected", "selected"))
		}
		parents = append(parents, el("option", option, txt(shotText(a, "original_name"))))
		nodes := w.performancePlayer(a)
		if parent := sceneTake(w.project, scene, shotText(a, "parent")); parent != nil {
			nodes = append(nodes, el("p", txt("Original performance · "+shotText(parent, "original_name"))))
		}
		if g := object(a, "cloud_generation"); g != nil {
			receipt := g
			for _, job := range list(w.cloudState, "jobs") {
				if shotText(job, "id") == shotText(g, "job_id") {
					receipt = job
					break
				}
			}
			nodes = append(nodes, el("p", txt(cloudCostCaption(receipt))))
			if shotText(g, "model") == falVoiceTTS {
				if take := sceneTake(w.project, scene, shotText(g, "original_id")); take != nil {
					nodes = append(nodes, el("p", txt("Compared with "+shotText(take, "original_name"))))
				}
				nodes = append(nodes, el("details", el("summary", txt("Read script")), el("pre", txt(shotText(g, "prompt")))))
			}
		}
		if note := shotText(a, "notes"); note != "" {
			nodes = append(nodes, el("p", txt(note)))
		}
		form := w.controls("/scene-audio-lock")
		if locked != nil && shotText(locked, "id") == aid {
			form = append(form, hidden("asset", ""), button("Unlock performance"))
		} else if missing := timing.duration - number(a, "duration_seconds"); missing > 0.0000001 {
			form = append(form, el("p", txt(fmt.Sprintf("This take ends %.2f s before the last cut. Adjust cut times or use a longer take to lock the scene.", missing))))
		} else {
			form = append(form, hidden("asset", aid), button("Lock this performance"))
		}
		cards = append(cards, cls("article", "paper take-card", append(nodes, el("form", form...))...))
	}
	upload := w.controls("/upload")
	upload = append(upload, attrs("enctype", "multipart/form-data"), hidden("kind", "scene_audio"),
		w.selectField("/upload", "Performance source", "source", performanceSources[0], performanceSources),
		el("label", txt("Original take for a transformed recording"), el("select", parents...)),
		w.field("/upload", "Performance notes", "notes", "", "textarea"),
		el("label", txt("Audio or video with dialogue · up to 256 MiB"),
			el("input", attrs("type", "file", "name", "file", "accept", ".wav,.mp3,.m4a,.mp4,.mov,.webm", "required", "required"))),
		button("Import performance"))
	headings := el("thead", el("tr", el("th", txt("Cut at (scene seconds)")), el("th", txt("Shot")), el("th", txt("Dialogue / sound"))))
	timings := append(cuts.controls(), el("table", headings, el("tbody", rows...)), button("Save cut times"), previewButton("/scene-audio-cuts"))
	var compare []any
	if len(cards) > 0 {
		compare = append(compare, cls("div", "paper", attrs("id", "compare-performances"), el("h2", txt("Compare performances")),
			el("label", txt("Start each take at scene second"), el("input", attrs("type", "number", "min", "0", "step", "0.001", "value", "0", "data-audition-cue", pythonDigest([]string{shotText(w.project, "id"), scene})))),
			el("p", attrs("role", "status", "data-audition-status", ""), txt("Choose Play from cue on a take."))), cls("div", "media-grid", cards...))
	}
	return el("section", attrs("data-scene-performances", ""),
		cls("div", "paper", el("h2", txt("Scene audio")), choose, el("form", mode...)),
		cls("div", "paper", el("h2", txt(name)), el("p", txt(fmt.Sprintf("%.2f seconds in storyboard order. %s", timing.duration, status))), el("form", timings...)),
		w.sceneRecorder(scene), w.sceneVoiceOptions(timing), fragment(compare...),
		cls("div", "paper", el("h3", txt("Import a performance")), el("p", txt("For a voice transformation, select its original take. For an emotive TTS read, choose Text to speech.")), el("form", upload...)))
}

func (w workspacePage) performancePlayer(a ProjectDocument) []any {
	title, aid := shotText(a, "original_name"), shotText(a, "id")
	wav := mediaURL(shotText(w.project, "id"), shotText(a, "path"))
	buttons := []any{el("button", attrs("type", "button", "class", "button secondary", "data-audition", "", "data-duration", fmt.Sprint(number(a, "duration_seconds"))), txt("Play from cue"))}
	if !w.inspection() {
		buttons = append(buttons, el("a", attrs("class", "button secondary", "download", strings.TrimSuffix(title, filepath.Ext(title))+".wav", "href", wav, "data-performance-wav", aid), txt("Save WAV")))
	}
	return []any{attrs("data-performance", aid, "id", "performance-"+aid), el("h3", txt(title)),
		el("p", txt(shotText(a, "source")+" · "+sectionSeconds(number(a, "duration_seconds")))),
		el("audio", attrs("controls", "controls", "preload", "none", "aria-label", title, "src", wav)), cls("div", "button-row", buttons...)}
}

func (w workspacePage) sceneRecorder(scene string) gosx.Node {
	scope := w.formScope()
	control := func(action, label, style string, disabled bool) gosx.Node {
		a := attrs("type", "button", "class", "button "+style, "data-record-"+action, "")
		if disabled {
			a = append(a, gosx.Attr("disabled", "disabled"))
		}
		return el("button", a, txt(label))
	}
	return cls("div", "paper", attrs("data-recorder", "", "data-saved-url", w.href("scene-audio", scope.ShotID)), el("h2", txt("Record your delivery")),
		el("form", attrs("data-record-fields", ""), hidden("csrf", scope.CSRF), hidden("project", scope.ProjectID), hidden("shot", scope.ShotID),
			hidden("revision", scope.Revision), hidden("capture_scene", scene), hidden("kind", "scene_audio"), hidden("source", "Recorded performance")),
		el("label", txt("Take name"), el("input", attrs("data-record-name", "", "type", "text", "maxlength", "100", "placeholder", "e.g. Quiet delivery"))),
		cls("div", "button-row", control("start", "Record", "primary", true), control("stop", "Stop", "secondary", true)),
		el("p", attrs("data-record-status", "", "role", "status"), txt("Microphone access is requested when you press Record.")),
		el("output", attrs("data-record-clock", "", "aria-label", "Recording duration", "aria-live", "off")),
		el("div", attrs("data-record-result", "", "hidden", "hidden"),
			el("audio", attrs("data-record-preview", "", "aria-label", "Unsaved recording", "controls", "controls")),
			cls("div", "button-row", control("save", "Save take", "primary", false), control("discard", "Discard take", "secondary", false),
				el("a", attrs("data-record-copy", "", "class", "button secondary", "download", "recording"), txt("Download recording")))))
}
