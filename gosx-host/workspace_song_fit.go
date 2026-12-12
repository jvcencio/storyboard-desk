package main

import (
	"crypto/subtle"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
	"m31labs.dev/gosx"
)

const fitExample = `cue,First light,River pulse,Late refrain
duration_s,18,19.5,19.5
bpm,80,80,76
sections_s,0 6 12 15,0 7.5 13.5 16.5,0 7.5 14 17
Opening,0,1.5,1.5
*Chorus,6,7.5,7.5
Return,12,13.5,14
Last chord,15,16.5,17`

// The request is static. Never include a project, media, names or lyrics.
const fitPrompt = `Use Suno to compare the existing recordings I identify. Ask me to identify the master and up to eight alternate songs if unclear. Use only free analysis and lyric alignment. Do not generate, edit, download, publish or spend credits.
Return UTF-8 CSV only. One column per recording, master first. Row 1 begins with cue followed by unique short take names. Row 2 begins with duration_s and has the duration of each track in seconds. Optional rows in order are bpm, key, suno_id (full distinct song UUIDs), sections_s (space-separated section start seconds in each cell). Skip an optional row if unavailable.
Then include 6 to 20 important matching vocal moments across the song. Use one unique short label and one start time per recording per row. Prefix one label with * to lock the most important moment. Use increasing times in seconds from each recording's start, at most three decimal places. Quote CSV fields containing commas. Use confirmed equivalent words or phrases, skip uncertain or missing matches. Never invent timings. If three reliable matches aren't available, say so instead.`

func (w workspacePage) fitFields() []any {
	f := w.formScope()
	return []any{attrs("action", "/song-fit", "method", "post", "enctype", "multipart/form-data", "target", "_blank", "rel", "noopener", "data-draft-form", ""),
		hidden("project", f.ProjectID), hidden("revision", f.Revision), hidden("csrf", f.CSRF)}
}

func fitControls() gosx.Node {
	return cls("div", "audition-actions fit-actions",
		el("label", txt("Timing tolerance"), el("select", attrs("name", "tolerance"),
			el("option", attrs("value", "100"), txt("± 0.10 s")),
			el("option", attrs("value", "250", "selected", "selected"), txt("± 0.25 s")),
			el("option", attrs("value", "500"), txt("± 0.50 s")),
			el("option", attrs("value", "1000"), txt("± 1.00 s")))),
		button("Compare timing ↗"),
		el("button", attrs("type", "submit", "name", "save", "value", "yes", "class", "secondary"), txt("Save offline report")))
}

func (w workspacePage) fitPanel() gosx.Node {
	form := w.fitFields()
	form = append(form,
		el("label", txt("Timing CSV or saved A/B comparison"), el("input", attrs("type", "file", "name", "sheet", "accept", ".csv,.json,text/csv,application/json"))),
		el("details", el("summary", txt("Or paste a timing CSV")), el("label", txt("Timing data"), el("textarea", attrs("name", "timings", "rows", "7", "maxlength", "131072", "spellcheck", "false", "placeholder", fitExample)))),
		fitControls())
	demo := gosx.Fragment()
	if w.sampleBoard() && len(w.shots) == 6 {
		fields := append(w.fitFields(), hidden("demo", "yes"), hidden("tolerance", "250"), el("button", attrs("class", "secondary", "type", "submit"), txt("Try a sample comparison ↗")))
		demo = el("form", fields...)
	}
	return cls("details", "song-tempo fit-panel", attrs("id", "song-fit"),
		el("summary", txt("Check song compatibility before downloading")),
		el("p", txt("Compare up to eight takes with this board. See which words stay on cue, which move to another shot and where the recording runs out.")),
		cls("div", "fit-grid", el("form", form...), el("div",
			el("strong", txt("Using Suno?")),
			el("p", txt("Copy the request into a chat with Suno connected. Choose the recordings there, then bring the timing CSV back here.")),
			copyArea("fit-prompt", "Copy the Suno request", fitPrompt),
			copyArea("fit-example", "See the CSV format", fitExample), demo)),
		cls("p", "fine", txt("The first recording sets the reference. Mark one cue with * to align it, or compare from zero. For two tracks already loaded, use Save or resume an A/B comparison below. Reports stay local and leave the board unchanged.")))
}

func (w workspacePage) liveFit() gosx.Node {
	form := w.fitFields()
	form = append(form, hidden("timings", ""), fitControls())
	return el("div", attrs("data-live-fit", "", "hidden", ""), el("p", txt("Check the current pair against the board. A is the reference.")), el("form", form...))
}

// Read only the saved revision and the supplied timings. No uploaded file
// reaches the media store and no library request is made from the lab.
func (h *workspaceHandler) songFit(rw http.ResponseWriter, r *http.Request) {
	if !h.store.lab || h.store.inspect {
		http.NotFound(rw, r)
		return
	}
	const limit = audition.MaxSheetBytes
	r.Body = http.MaxBytesReader(rw, r.Body, limit+(128<<10))
	if err := r.ParseMultipartForm(limit + (128 << 10)); err != nil {
		http.Error(rw, "Choose a CSV or saved comparison up to 2 MB.", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	values := r.PostForm
	if h.csrf == "" || subtle.ConstantTimeCompare([]byte(values.Get("csrf")), []byte(h.csrf)) != 1 {
		http.Error(rw, "Invalid token", 403)
		return
	}
	snap, e := h.store.snapshot(values.Get("project"))
	if e != nil {
		http.Error(rw, "The saved board is unavailable.", 404)
		return
	}
	if values.Get("revision") != strconv.Itoa(documentRevision(snap.document)) {
		http.Error(rw, "The board changed. Refresh Song auditions before comparing.", 409)
		return
	}
	tolerance := int64(250)
	switch values.Get("tolerance") {
	case "100", "250", "500", "1000":
		tolerance, _ = strconv.ParseInt(values.Get("tolerance"), 10, 64)
	case "":
	default:
		http.Error(rw, "Choose a listed timing tolerance.", 400)
		return
	}
	raw := []byte(strings.TrimSpace(values.Get("timings")))
	files := r.MultipartForm.File["sheet"]
	if values.Get("demo") == "yes" && h.store.labSample == values.Get("project") {
		raw = []byte(fitExample)
	} else if len(files) > 0 {
		if len(files) > 1 || len(raw) != 0 || files[0].Size > limit {
			http.Error(rw, "Use either one file up to 2 MB or pasted timings.", 400)
			return
		}
		f, err := files[0].Open()
		if err != nil {
			http.Error(rw, "Could not open timing file.", 400)
			return
		}
		defer f.Close()
		raw, e = io.ReadAll(io.LimitReader(f, limit+1))
		if e != nil {
			http.Error(rw, "Could not read timing file.", 400)
			return
		}
	}
	if len(raw) == 0 {
		http.Error(rw, "Select a timing CSV or saved comparison, or paste the CSV into the form.", 400)
		return
	}
	sheet, e := audition.ReadFit(raw)
	if e != nil {
		http.Error(rw, e.Error(), 400)
		return
	}
	page, e := fitHTML(snap, sheet, tolerance)
	if e != nil {
		http.Error(rw, e.Error(), 400)
		return
	}
	if values.Get("save") == "yes" {
		rw.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"song-fit-r%d.html\"", documentRevision(snap.document)))
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.Header().Set("Content-Security-Policy", fitPolicy())
	rw.Write(page)
}
