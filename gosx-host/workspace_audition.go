package main

import (
	"fmt"
	"strconv"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

// Deliberately static. Copying this prompt never includes the project, lyrics,
// track names or local file paths. The user chooses a song in their own session.
const sunoTimingRequest = "Use the official Suno connector to read existing lyric timings for the one song version I identify in my library. Ask me to choose if the version is unclear. Return plain text only, one vocal phrase per line in increasing order, as seconds from the start of the file | short label. For example, 3.250 | Chorus. Use up to three decimal places. Do not estimate or invent timings. If timings are unavailable, tell me and stop. Do not create, change, publish or download anything, or spend credits."

func auditionSlot(name string) gosx.Node {
	return cls("div", "audition-slot", attrs("data-track", name),
		el("label", txt("Take "+name+" · MP3 or WAV"), el("input", attrs("type", "file", "accept", ".mp3,.wav,audio/mpeg,audio/wav", "data-local-track", ""))),
		cls("div", "saved-file", attrs("data-saved-name", "", "hidden", "")),
		cls("div", "audition-actions", el("button", attrs("type", "button", "data-listen", "", "disabled", "", "aria-pressed", "false"), txt("Select "+name)),
			el("button", attrs("type", "button", "data-clear-track", "", "disabled", "", "aria-label", "Clear take "+name), txt("Clear"))),
		el("span", attrs("class", "fine", "data-fit", "", "role", "status"), txt("No file selected")),
		el("audio", attrs("preload", "metadata", "controls", "controls", "hidden", "", "aria-label", "Take "+name)))
}

func (w workspacePage) auditionView() gosx.Node {
	elapsed := 0.0
	motion := 0
	opts := []any{attrs("data-song-shot", "")}
	for i, s := range w.shots {
		start := elapsed
		elapsed += number(s, "duration")
		src := ""
		if p, _ := boardPreview(s); p != "" {
			src = mediaURL(shotText(w.project, "id"), p) + "?preview=grid"
		}
		title := shotText(s, "title")
		a := attrs("value", strconv.Itoa(i), "data-start", audition.Seconds(audition.Millis(start)), "data-end", audition.Seconds(audition.Millis(elapsed)), "data-title", title, "data-preview", src, "data-purpose", shotText(s, "purpose"))
		if shotText(s, "selected_clip") != "" {
			clip := selectedAsset(s, "clip")
			in, end, length := number(clip, "in_seconds"), rangeEnd(clip), number(clip, "duration_seconds")
			path := shotText(clip, "path")
			if shotText(clip, "kind") == "clip" && path != "" && in >= 0 && end > in && (length <= 0 || end <= length+.001) {
				a = append(a, attrs("data-motion", mediaURL(shotText(w.project, "id"), path), "data-in", audition.Seconds(audition.Millis(in)), "data-out", audition.Seconds(audition.Millis(end)))...)
				motion++
			}
		}
		opts = append(opts, el("option", a, txt(fmt.Sprintf("%03d · %s · %s", (i+1)*10, title, sectionSeconds(start)))))
	}
	heading := el("h2", txt("Song auditions"))
	if len(w.shots) == 0 || elapsed <= 0 {
		return cls("section", "paper", heading, el("p", txt("Add timed shots to the board to compare songs.")))
	}
	video, controls := gosx.Fragment(), gosx.Fragment()
	hint := "Picture follows the board’s target durations, including empty shots. This preview uses stills and clip posters."
	if motion > 0 {
		video = el("video", attrs("data-song-video", "", "muted", "", "playsinline", "", "preload", "metadata", "hidden", "", "aria-label", "Selected clip"))
		controls = cls("div", "audition-motion", el("label", el("input", attrs("type", "checkbox", "data-motion-toggle", "", "autocomplete", "off")), txt("Play selected clips · "+countLabel(motion, "shot"))), cls("span", "fine", attrs("data-motion-status", "", "role", "status"), txt("Stills only")))
		hint = "The song sets the pace. Clips play muted within their trims. Stills cover any remaining time."
	}
	return cls("section", "paper audition", attrs("id", "audition", "data-audition", "", "data-example-start", w.example),
		cls("span", "eyebrow", txt(fmt.Sprintf("Lab · %d shots · %s of picture", len(w.shots), sectionSeconds(elapsed)))), heading,
		el("p", txt("Compare two Suno downloads or local tracks against the same shots. Your saved song stays unchanged. Download timings or create a new board before leaving this tab.")),
		w.fitPanel(),
		tempoPanel(w.example == "tempo"),
		cls("div", "audition-layout",
			cls("div", "audition-screen",
				cls("div", "audition-art", el("img", attrs("data-song-art", "", "hidden", "", "alt", "")), el("span", attrs("data-song-gap", ""), txt("Picture pending")), video, el("span", attrs("data-playing-take", "", "hidden", "")), el("strong", attrs("data-current-cue", ""))),
				cls("div", "audition-caption", el("strong", attrs("data-song-title", "")), el("span", attrs("data-song-clock", "")), el("span", attrs("data-song-line", ""))),
				el("label", txt("Jump to shot"), el("select", opts...)), controls,
				cls("div", "shot-audition", attrs("data-rehearsal", "", "id", "example-player"),
					el("button", attrs("type", "button", "data-loop-shot", "", "disabled", "", "aria-pressed", "false"), txt("Loop this shot")),
					el("button", attrs("type", "button", "data-hear-both", "", "disabled", "", "aria-pressed", "false"), txt("Play A then B")),
					el("span", attrs("role", "status", "data-rehearsal-status", ""), txt("Choose a track to rehearse the current shot.")),
					el("audio", attrs("hidden", "", "preload", "none", "data-rehearsal-player", "")))),
			cls("div", "audition-source",
				w.exampleAudition(), w.recordingPicker(),
				cls("div", "audition-pair", auditionSlot("A"), auditionSlot("B")),
				cls("div", "fine needs-work", attrs("data-same-recording", "", "role", "status", "hidden", ""), txt("A and B contain identical audio files. Choose another recording to compare versions, or keep both to try different start times.")),
				cls("div", "audition-player", el("strong", attrs("data-listening", ""), txt("Choose a track to begin")), el("div", attrs("data-transport", "")),
					el("label", txt("Picture starts at song second"), el("input", attrs("data-offset", "", "type", "number", "min", "0", "step", "0.001", "value", "0", "disabled", ""))),
					el("button", attrs("type", "button", "data-start-here", "", "disabled", ""), txt("Start picture here"))),
				el("div", attrs("role", "status", "data-song-status", ""), txt("Each take has its own start time. Switching pauses at the same picture time.")),
				cls("details", "audition-match", el("summary", txt("Match a song moment to a cut")),
					el("p", txt("Choose a cue below or pause at a beat. Pick the shot you want to start there.")),
					el("label", attrs("data-match-cut", ""), txt("Start this shot at the playhead")),
					el("button", attrs("type", "button", "data-match-here", "", "disabled", ""), txt("Match cut")),
					el("span", attrs("data-match-status", "", "role", "status"))),
				cls("p", "fine", txt(hint)))),
		wavePanel(),
		cls("div", "audition-cues",
			cls("div", "audition-entry", cls("div", "audition-actions", el("h3", txt("Lyric & section cues")),
				el("button", attrs("type", "button", "data-mark-cue", "", "disabled", ""), txt("Mark cue"))),
				el("label", el("span", attrs("data-cue-label", ""), txt("Choose a take first")), el("textarea", attrs("data-timings", "", "disabled", "", "rows", "4", "maxlength", "131072", "spellcheck", "false", "autocomplete", "off", "placeholder", "0 | Intro\n3.250 | Chorus\n[00:06.00]Second line"))),
				el("p", attrs("data-cue-error", "", "role", "status", "class", "field-error")),
				cls("details", "cue-import", el("summary", txt("Open a cue sheet or timing file")),
					el("label", txt("Storyboard CSV, LRC, plain SRT or WebVTT, or timing text"), el("input", attrs("type", "file", "data-cue-file", "", "accept", ".csv,.lrc,.srt,.vtt,.txt,.tsv", "disabled", ""))),
					cls("p", "fine", txt("Use times from the start of this recording. CSV checks the name, duration and any audio fingerprint before restoring picture start. Other files keep the current start.")),
					el("p", attrs("role", "status", "data-import-status", "")),
					el("pre", attrs("data-import-lines", "", "tabindex", "0", "aria-label", "Proposed timings and shot positions", "hidden", "")),
					el("button", attrs("type", "button", "data-apply-cues", "", "hidden", ""), txt("Use these timings")),
					el("button", attrs("type", "button", "data-undo-import", "", "hidden", ""), txt("Undo timing import"))),
				el("details", el("summary", txt("Get timings from Suno")), el("p", txt("In a separate chat with the official Suno connector, identify the exact recording and ask for available timings. Check them by ear before using them. You can also type your own markers.")),
					copyArea("suno-timing-request", "View and copy timing request", sunoTimingRequest)), captionDraftPanel()),
			cls("div", "audition-results", cls("div", "audition-actions", el("h3", txt("Cue to shot")), el("a", attrs("class", "button", "data-cue-sheet", "", "download", "cue-sheet.csv", "hidden", ""), txt("Download CSV ↓"))),
				el("div", attrs("data-cue-list", "", "aria-label", "Jump to cue"), txt("Enter cue times to see where they land.")), el("span", attrs("data-audio-match", "", "class", "fine", "role", "status")), w.reviewCueButton())),
		cls("details", "song-wave", attrs("data-working-audio", "", "hidden", ""),
			el("summary", txt("Make a working WAV from this MP3")),
			cls("p", "fine", txt("Prepare a local 16-bit, 44.1 kHz copy for Music & lyrics. This keeps the full recording and its MP3 sound quality. Use the original WAV when available.")),
			cls("div", "audition-actions",
				el("button", attrs("type", "button", "data-prepare-wav", ""), txt("Prepare WAV")),
				el("a", attrs("class", "button primary", "data-working-wav", "", "hidden", ""), txt("Download WAV ↓")),
				el("a", attrs("class", "button", "data-working-csv", "", "hidden", ""), txt("Download CSV for this WAV ↓"))),
			el("p", attrs("class", "fine", "role", "status", "data-working-status", "")),
			el("p", attrs("class", "fine", "data-working-cues", ""))),
		cueComparison(w.example == "songs"), w.auditionSession(), w.auditionDraft())
}

func (w workspacePage) auditionSession() gosx.Node {
	return cls("details", "compare-cues audition-session", attrs("data-session", ""),
		el("summary", txt("Save or resume an A/B comparison")),
		el("p", txt("Keep both picture starts, cue lists and manual pairs together. The JSON includes filenames, audio fingerprints and cue text. Audio and storyboard files stay separate.")),
		cls("div", "audition-actions",
			el("a", attrs("class", "button", "data-session-download", "", "hidden", "", "download", "song-comparison.json"), txt("Save comparison file ↓")),
			cls("span", "fine", attrs("data-session-info", ""))),
		w.liveFit(),
		el("label", txt("Open a saved comparison"), el("input", attrs("type", "file", "data-session-file", "", "accept", ".json,application/json"))),
		el("div", attrs("data-session-preview", "", "hidden", ""),
			cls("div", "session-tracks", el("div", attrs("data-session-a", "")), el("div", attrs("data-session-b", ""))),
			el("details", el("summary", txt("Review cue lists and manual pairs")), el("pre", attrs("tabindex", "0", "data-session-lines", "")))),
		el("p", attrs("role", "status", "data-session-status", "")),
		cls("div", "audition-actions",
			el("button", attrs("type", "button", "data-session-apply", "", "hidden", ""), txt("Restore both takes’ timings")),
			el("button", attrs("type", "button", "data-session-cancel", "", "hidden", ""), txt("Close preview")),
			el("button", attrs("type", "button", "data-session-undo", "", "hidden", ""), txt("Undo restore"))))
}

func captionDraftPanel() gosx.Node {
	return cls("details", "cue-import caption-draft", attrs("data-caption-draft", ""),
		el("summary", txt("Draft captions from these cues")),
		cls("p", "fine", txt("Every included cue label becomes a caption. Ends are estimated from the next cue, the time limit and the end of the track or picture. Check the words and timing before sharing.")),
		cls("div", "caption-options",
			el("label", txt("Start at"), el("select", attrs("data-caption-source", ""), el("option", attrs("value", "picture"), txt("Picture start")), el("option", attrs("value", "song"), txt("Song start")))),
			el("label", txt("Maximum hold"), el("select", attrs("data-caption-hold", ""), el("option", attrs("value", "2000"), txt("2 seconds")), el("option", attrs("value", "4000", "selected", ""), txt("4 seconds")), el("option", attrs("value", "6000"), txt("6 seconds")), el("option", attrs("value", "8000"), txt("8 seconds"))))),
		el("button", attrs("type", "button", "data-caption-preview", "", "disabled", ""), txt("Preview captions")),
		el("p", attrs("data-caption-status", "", "role", "status")),
		el("pre", attrs("data-caption-lines", "", "aria-label", "Draft SRT captions", "tabindex", "0", "hidden", "")),
		cls("div", "audition-actions", el("a", attrs("data-caption-srt", "", "class", "button", "hidden", ""), txt("Download SRT ↓")), el("a", attrs("data-caption-vtt", "", "class", "button", "hidden", ""), txt("Download WebVTT ↓"))))
}

func cueComparison(example bool) gosx.Node {
	a := attrs("data-compare-cues", "", "id", "cue-comparison")
	note := gosx.Fragment()
	if example {
		a = append(a, attrs("open", "")...)
		note = cls("div", "sample-song-help", attrs("data-example-help", ""), el("strong", txt("Try the chorus")), el("p", txt("B has a longer intro. Choose Apply to B to line up both choruses, then "), link("go to Play A then B", "#example-player", "ready-link"), txt(" to hear the same shot twice.")))
	}
	return cls("details", "compare-cues", a,
		el("summary", txt("Compare cue timing across A and B")),
		note,
		el("p", attrs("data-compare-help", "", "class", "fine")),
		cls("div", "manual-pairs", attrs("data-manual-pairs", "", "hidden", ""),
			el("strong", txt("Pair unmatched cues")),
			cls("p", "fine", txt("Pick exact times for a repeated chorus or different names. Pairing leaves the audio and cue labels alone. Editing either cue list or replacing a track clears manual pairs.")),
			cls("div", "audition-actions", attrs("data-pair-selectors", ""),
				el("label", txt("Take A"), el("select", attrs("data-pair-a", "", "autocomplete", "off"))),
				el("label", txt("Take B"), el("select", attrs("data-pair-b", "", "autocomplete", "off"))),
				el("button", attrs("type", "button", "data-pair-add", "", "disabled", ""), txt("Pair cues"))),
			cls("div", "audition-actions",
				el("span", attrs("role", "status", "data-pair-status", "")),
				el("button", attrs("type", "button", "data-pair-remove", "", "hidden", ""), txt("Undo last pair")))),
		el("button", attrs("type", "button", "hidden", "", "data-undo-alignment", ""), txt("Undo alignment")),
		el("div", attrs("data-compare-result", "", "hidden", ""),
			cls("div", "audition-actions",
				el("label", txt("Line up on"), el("select", attrs("data-anchor-cue", "", "autocomplete", "off"))),
				el("label", txt("Picture start to adjust"), el("select", attrs("data-adjust-take", "", "autocomplete", "off"),
					el("option", attrs("value", "B"), txt("Take B")), el("option", attrs("value", "A"), txt("Take A"))))),
			el("p", attrs("data-alignment-preview", "", "role", "status")),
			cls("div", "audition-actions", el("button", attrs("type", "button", "data-align-takes", ""), txt("Apply start")),
				el("a", attrs("class", "button", "data-compare-download", "", "download", "cue-comparison.csv"), txt("Download current comparison ↓"))),
			cls("p", "fine", txt("The table compares moments on the board. Only the chosen picture start changes. The CSV contains current timings, filenames, matching labels and shot titles.")),
			cls("div", "cue-deltas", attrs("tabindex", "0", "data-align-rows", "", "aria-label", "Cue differences"))))
}

func wavePanel() gosx.Node {
	nudge := func(ms string) gosx.Node {
		return el("button", attrs("type", "button", "data-wave-nudge", ms, "aria-label", "Move playhead "+ms+" milliseconds"), txt(ms+" ms"))
	}
	return cls("details", "song-wave", attrs("data-wave", ""),
		el("summary", txt("Waveform · line up a cue by ear")),
		cls("p", "fine", attrs("data-wave-status", "", "role", "status"), txt("Select a take. The browser draws its waveform here.")),
		el("div", attrs("data-wave-controls", "", "hidden", ""),
			cls("div", "wave-axis", el("span", attrs("data-wave-left", "")), el("strong", attrs("data-wave-clock", "")), el("span", attrs("data-wave-right", ""))),
			cls("div", "wave-strip", el("canvas", attrs("width", "2048", "height", "224", "aria-hidden", "true")),
				el("input", attrs("type", "range", "min", "0", "max", "1", "step", "1", "value", "0", "data-wave-seek", "", "aria-label", "Song playhead in milliseconds"))),
			cls("div", "wave-key", el("span", txt("Picture cuts")), el("span", txt("Song cues")), el("span", txt("Drag to seek · arrow keys move 1 ms"))),
			cls("div", "audition-actions", el("label", txt("View"), el("select", attrs("data-wave-zoom", ""), el("option", attrs("value", "0"), txt("Full song")), el("option", attrs("value", "10000"), txt("10 seconds")), el("option", attrs("value", "2000"), txt("2 seconds")))),
				el("button", attrs("type", "button", "data-wave-play", ""), txt("Play")), nudge("-100"), nudge("-10"), nudge("+10"), nudge("+100"),
				el("button", attrs("type", "button", "data-wave-mark", ""), txt("Mark cue"))),
			cls("div", "audition-actions wave-retime", el("span", attrs("data-wave-selection", ""), txt("Choose a cue from the list to adjust its timing.")),
				el("label", attrs("data-wave-choices", "", "hidden", ""), txt("Move"), el("select", attrs("data-wave-scope", "", "autocomplete", "off"),
					el("option", attrs("value", "one"), txt("This cue")),
					el("option", attrs("value", "rest"), txt("This cue and later cues")),
					el("option", attrs("value", "all"), txt("All cues in this take")))),
				el("button", attrs("type", "button", "data-wave-move", "", "hidden", ""), txt("Move cue to playhead")),
				el("button", attrs("type", "button", "data-wave-undo", "", "hidden", ""), txt("Undo move"))),
			el("div", attrs("data-wave-preview", "", "class", "fine", "role", "status", "hidden", "")),
			el("div", attrs("data-wave-message", "", "role", "status", "class", "fine"))))
}

func (w workspacePage) reviewCueButton() gosx.Node {
	track, e := soundtrack(w.project, nil)
	if e != nil || !w.labMode() || !sourceKey(track).valid() || shotText(track, "sha256") == "" {
		return gosx.Fragment()
	}
	id := shotText(w.project, "id")
	return el("form", attrs("method", "post", "action", "/review-cues#cue-review", "target", "_blank", "rel", "noopener", "data-review-cues", mediaURL(id, shotText(track, "path")), "hidden", ""),
		hidden("project", id), hidden("csrf", w.csrf), hidden("revision", strconv.Itoa(documentRevision(w.project))),
		hidden("track", shotText(track, "sha256")), hidden("timings", ""),
		cls("p", "fine", txt("Current saved WAV · Send cue times and labels to this local lab for review. Saving is a separate step. The picture offset stays here.")),
		button("Preview new cues in lab ↗"))
}

func tempoPanel(example bool) gosx.Node {
	a := attrs("data-tempo", "", "id", "song-tempo")
	if example {
		a = append(a, attrs("open", "")...)
	}
	return cls("details", "song-tempo", a,
		el("summary", txt("Find a tempo and draft a Suno brief")),
		cls("div", "tempo-grid",
			el("div", el("h3", txt("Test a pulse against the cuts")),
				cls("p", "fine", txt("Try a suggested tempo or enter your own. The first beat lands at picture start. Each bar has four beats.")),
				cls("div", "audition-actions", el("label", txt("BPM"), el("input", attrs("data-bpm", "", "type", "number", "min", "40", "max", "200", "step", "1", "value", "100", "autocomplete", "off"))), el("div", attrs("data-tempos", "", "class", "audition-actions"))),
				el("p", attrs("data-tempo-fit", "", "role", "status")),
				el("button", attrs("type", "button", "data-tempo-track", "", "disabled", ""), txt("Load click track")),
				cls("p", "fine", attrs("data-tempo-status", "", "role", "status"), txt("Uses an empty take. The higher click marks the first beat of each bar."))),
			el("div", el("h3", txt("Instrumental brief")),
				cls("div", "tempo-fields", el("label", txt("Sound · optional"), el("input", attrs("data-tempo-style", "", "type", "text", "placeholder", "Warm piano, brushed drums", "maxlength", "240", "autocomplete", "off"))),
					el("label", txt("Music change at"), el("select", attrs("data-tempo-accent", "", "autocomplete", "off"), el("option", attrs("value", "0"), txt("No fixed change"))))),
				el("textarea", attrs("id", "tempo-brief", "aria-label", "Instrumental brief", "readonly", "readonly", "rows", "5")),
				el("button", attrs("type", "button", "data-copy", "tempo-brief", "disabled", ""), txt("Copy brief")),
				cls("p", "fine", txt("Only timing and the sound you type go into the brief. Paste it into Suno yourself. Timing is a target. Check the result here by ear.")))))
}

func barPlanFields() gosx.Node {
	choice := func(value, label string) gosx.Node { return el("option", attrs("value", value), txt(label)) }
	return cls("div", "bar-plan", attrs("data-bar-fields", "", "hidden", ""),
		el("p", txt("For a steady tempo, mark the first downbeat and enter the BPM. Or pause at the start of bar 5 and measure the four bars. Check later cuts by ear.")),
		cls("div", "audition-actions",
			el("label", txt("First downbeat (s)"), el("input", attrs("data-bar-first", "", "type", "number", "min", "0", "step", "0.001", "value", "0", "autocomplete", "off"))),
			el("button", attrs("type", "button", "data-bar-mark", ""), txt("Use playhead")),
			el("label", txt("Meter"), el("select", attrs("data-bar-beats", "", "autocomplete", "off"), choice("4", "4/4"), choice("3", "3/4"))),
			el("label", txt("BPM"), el("input", attrs("data-bar-bpm", "", "type", "number", "min", "40", "max", "200", "step", "0.01", "placeholder", "80", "autocomplete", "off"))),
			el("button", attrs("type", "button", "data-bar-measure", ""), txt("Measure four bars")),
			el("label", txt("Mark every"), el("select", attrs("data-bar-every", "", "autocomplete", "off"), choice("1", "Bar"), choice("2", "2 bars"), choice("4", "4 bars")))),
		cls("p", "fine", txt("The new board uses bar times. Lyric timings stay in this audition. The WAV option copies bar markers, including any grouped into longer shots.")))
}

func (w workspacePage) auditionDraft() gosx.Node {
	return cls("details", "audition-draft", attrs("data-song-draft", ""),
		el("summary", txt("Plan a new storyboard from this take")),
		el("p", txt("Start at the beginning of the recording, independent of the picture offset. Nearby cues share a shot. Gaps longer than 10 seconds split into even shots.")),
		el("label", attrs("class", "draft-source"), txt("Plan from"), el("select", attrs("data-plan-source", "", "autocomplete", "off"),
			el("option", attrs("value", "cues"), txt("Lyric & section cues")), el("option", attrs("value", "bars"), txt("Musical bars")))),
		barPlanFields(),
		cls("div", "audition-actions",
			el("label", txt("Minimum shot length"), el("select", attrs("data-shot-min", ""), el("option", attrs("value", "1000"), txt("1 second")), el("option", attrs("value", "3000", "selected", ""), txt("3 seconds")), el("option", attrs("value", "5000"), txt("5 seconds")))),
			FormView{}.selectField("Format", "draft_aspect", shotText(w.project, "aspect"), []string{"16:9", "9:16", "1:1"}),
			el("label", attrs("class", "draft-labels"), el("input", attrs("type", "checkbox", "data-with-labels", "", "autocomplete", "off")), txt("Include labels in titles, sound notes and saved cues")),
			el("button", attrs("type", "button", "data-plan-shots", ""), txt("Preview shot list"))),
		el("p", attrs("data-plan-notice", "", "role", "status")),
		el("div", attrs("data-plan-result", "", "hidden", ""),
			cls("div", "audition-actions draft-audio",
				el("button", attrs("data-plan-play", "", "type", "button", "aria-pressed", "false"), txt("Play plan")),
				el("span", attrs("data-plan-clock", "", "class", "fine", "aria-live", "off"), txt("Select a shot number to hear the plan from that cut.")),
				el("audio", attrs("data-plan-player", "", "hidden", "", "preload", "none"))),
			cls("div", "draft-shots", attrs("tabindex", "0", "aria-label", "Proposed shot list", "data-plan-rows", "")),
			el("details", attrs("class", "draft-guides"),
				el("summary", txt("Take shot timings to an editor")),
				el("p", txt("Both files start at song zero. The CSV follows your label choice. Load the SRT as subtitles over the original song to see shot numbers only.")),
				cls("div", "audition-actions",
					el("a", attrs("class", "button", "data-guide-csv", "", "hidden", ""), txt("Shot list · CSV ↓")),
					el("a", attrs("class", "button", "data-guide-srt", "", "hidden", ""), txt("Shot numbers · SRT ↓")))),
			el("p", txt("Shot list only · Download a template or open a new lab board without audio or saved cues.")),
			el("form", attrs("action", "/create", "method", "post", "target", "_blank", "rel", "noopener", "class", "audition-actions", "data-draft-form", ""),
				hidden("csrf", w.csrf), hidden("view", "board"), hidden("template", ""),
				el("a", attrs("data-draft-download", "", "download", "song-timing-template.json", "class", "button"), txt("Download template ↓")),
				el("button", attrs("type", "submit", "disabled", ""), txt("Create new lab board ↗"))),
			el("details", attrs("class", "song-copy", "data-song-copy", ""), el("summary", txt("Include a WAV and cue times")),
				el("p", attrs("data-copy-status", "", "role", "status")),
				el("form", attrs("action", "/create-song", "method", "post", "enctype", "multipart/form-data", "target", "_blank", "rel", "noopener", "data-draft-form", ""),
					hidden("csrf", w.csrf),
					el("button", attrs("type", "submit", "disabled", ""), txt("Copy WAV and create new lab board ↗"))))))
}

func (w workspacePage) exampleAudition() gosx.Node {
	if !w.sampleBoard() || object(w.project, "soundtrack") != nil {
		return gosx.Fragment()
	}
	return cls("div", "audition-example", attrs("data-example", ""),
		el("button", attrs("type", "button", "data-example-pair", ""), txt("Try two example tracks")),
		el("p", txt("Two original instrumentals. Take B has a longer intro. Try matching its chorus to shot 030.")))
}
