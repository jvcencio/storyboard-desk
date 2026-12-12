package main

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

func (h *workspaceHandler) scoutMedia(rw http.ResponseWriter, r *http.Request) {
	row, f, e := h.store.openScout(r.URL.Query().Get("id"))
	if e != nil {
		http.NotFound(rw, r)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		http.NotFound(rw, r)
		return
	}
	rel := shotText(row, "path")
	h.serveMediaFile(rw, r, rel, "/scouted-media/"+rel, f, st)
}

type scoutUse struct {
	label, url, project, shot string
	binned                    bool
}

func indexScoutUses(usage map[string][]scoutUse, p projectSnapshot) {
	pid := shotText(p.document, "id")
	for i, shot := range p.shots {
		// Most shots have no scouting sources. Preserve support for escaped JSON keys.
		raw := shot["assets"]
		if !bytes.Contains(raw, []byte(`"scouted_moment"`)) && !bytes.Contains(raw, []byte(`\u`)) {
			continue
		}
		for _, a := range list(shot, "assets") {
			moment := object(a, "scouted_moment")
			key := shotText(moment, "id")
			if key == "" {
				continue
			}
			label := fmt.Sprintf("%s / %03d · %s · Take %g", shotText(p.document, "title"), (i+1)*10, shotText(shot, "title"), number(a, "take"))
			if number(moment, "fps_den") > 0 {
				rate := number(moment, "fps_num") / number(moment, "fps_den")
				label += fmt.Sprintf(" · frames %.0f–%.0f", math.Round(number(a, "in_seconds")*rate), math.Round(rangeEnd(a)*rate))
			}
			sid := shotText(shot, "id")
			q := readLibraryQuery(nil)
			q.focus = sid + ":" + shotText(a, "id")
			binned := shotText(a, "binned_at") != ""
			if binned {
				q.state = "Binned"
			}
			usage[key] = append(usage[key], scoutUse{label, q.href(pid, sid, "", ""), pid, sid, binned})
		}
	}
}

const scoutPageSize = 12

var scoutTypes = []string{"All media", "Clips", "Images"}
var scoutStates = []string{"All moments", "No active placements", "Used anywhere", "Used in this project", "Binned copies"}

type scoutQuery struct {
	search, kind, state, moment string
	page                        int
}

func readScoutQuery(q url.Values) scoutQuery {
	f := scoutQuery{search: strings.TrimSpace(q.Get("q")), kind: q.Get("type"), state: q.Get("state")}
	if !containsField(scoutTypes, f.kind) {
		f.kind = scoutTypes[0]
	}
	if !containsField(scoutStates, f.state) {
		f.state = scoutStates[0]
	}
	f.page, _ = strconv.Atoi(q.Get("page"))
	f.moment = q.Get("moment")
	f.page = max(1, f.page)
	return f
}

func (f scoutQuery) params() url.Values {
	q := url.Values{"type": {f.kind}, "state": {f.state}}
	if f.page > 1 {
		q.Set("page", strconv.Itoa(f.page))
	}
	if f.search != "" {
		q.Set("q", f.search)
	}
	return q
}

func scoutReturnQuery(pid string, v url.Values) url.Values {
	raw, _ := url.ParseQuery(v.Get("scout_query"))
	q := readScoutQuery(raw).params()
	q.Set("project", pid)
	q.Set("shot", v.Get("target_shot"))
	q.Set("view", "scouting")
	if preparedJobID.MatchString(v.Get("moment")) {
		q.Set("moment", v.Get("moment"))
	}
	return q
}

func scoutMatch(state, pid string, uses []scoutUse) bool {
	active, here, binned := false, false, false
	for _, use := range uses {
		if use.binned {
			binned = true
			continue
		}
		active = true
		here = here || use.project == pid
	}
	switch state {
	case "Used in this project":
		return here
	case "Used anywhere":
		return active
	case "No active placements":
		return !active
	case "Binned copies":
		return binned
	default:
		return true
	}
}

func (w workspacePage) scoutMatches() []ProjectDocument {
	pid := shotText(w.project, "id")
	f := w.scout
	needle := strings.ToLower(f.search)
	var found []ProjectDocument
	// The index is append-only and the last saved moment appears first.
	for i := len(w.scouts) - 1; i >= 0; i-- {
		a := w.scouts[i]
		if f.kind == "Clips" && shotText(a, "kind") != "clip" || f.kind == "Images" && shotText(a, "kind") != "keyframe" {
			continue
		}
		if f.state != "" && f.state != scoutStates[0] && !scoutMatch(f.state, pid, w.scoutUsage[shotText(a, "id")]) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(shotText(a, "title")+" "+shotText(a, "source")+" "+shotText(a, "notes")+" "+shotText(a, "original_name")), needle) {
			continue
		}
		found = append(found, a)
	}
	return found
}

func (w workspacePage) scoutUpload() gosx.Node {
	f := w.form("/upload")
	fields := append(f.controls(), attrs("enctype", "multipart/form-data"), hidden("kind", "scouting"), f.field("Moment", "title", "", "text"), f.field("Source or URL", "source", "", "text"), f.field("Why keep it?", "notes", "", "text"), f.field("First source frame", "in_frame", "0", "number"), f.field("End frame (exclusive, blank for whole clip)", "out_frame", "", "number"), el("label", txt("Clip or reference image"), el("input", attrs("type", "file", "name", "file", "required", "required", "accept", ".mp4,.mov,.webm,.jpg,.jpeg,.png,.webp"))), button("Save found moment"))
	nodes := []any{el("summary", txt("Save a found moment"))}
	if f.Rejected != nil {
		nodes = append(nodes, attrs("open", ""), cls("p", "fine", txt("Choose the file again after correcting the fields.")))
	}
	return el("details", append(nodes, el("form", fields...))...)
}

func (w workspacePage) scoutPage() (scoutQuery, []ProjectDocument, int, int) {
	f := w.scout
	found := w.scoutMatches()
	f.page = min(max(1, f.page), max(1, (len(found)+scoutPageSize-1)/scoutPageSize))
	start := (f.page - 1) * scoutPageSize
	end := min(len(found), start+scoutPageSize)
	return f, found, start, end
}

func (w *workspacePage) checkScoutPage(ctx context.Context) {
	_, found, start, end := w.scoutPage()
	s := w.store
	buf := make([]byte, 256<<10)
	w.scoutChecks = make(map[string]string)
	for _, row := range found[start:end] {
		if ctx.Err() != nil {
			return
		}
		id := shotText(row, "id")
		rel, valid := scoutPath(row)
		if !valid {
			w.scoutChecks[id] = "Invalid source path"
			continue
		}
		open := func() (*os.File, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if e := s.checkReader(); e != nil {
				return nil, e
			}
			if e := safeProjectPath(s.root, rel, false); e != nil {
				return nil, e
			}
			return s.root.Open(rel)
		}
		w.scoutChecks[id] = verifyLocalSource(ctx, sourceKey(row), open, buf, nil)
	}
	// A save during a long read can replace the index, including the path or
	// checksum for a previously checked moment. Discard a mixed result.
	current, e := s.scoutRows()
	if e != nil || !sameScoutRecords(w.scouts, current) {
		w.scoutChecks = nil
		w.message = "Scouting records changed during verification. Refresh and try again."
	}
}

func sameScoutRecords(before, after []ProjectDocument) bool {
	if len(before) != len(after) {
		return false
	}
	seen := map[string]bool{}
	for i, old := range before {
		id := shotText(old, "id")
		if seen[id] || id != shotText(after[i], "id") || sourceKey(old) != sourceKey(after[i]) || shotText(old, "kind") != shotText(after[i], "kind") {
			return false
		}
		seen[id] = true
	}
	return true
}

func (w workspacePage) scoutShelf() gosx.Node {
	pid, sid := shotText(w.project, "id"), shotText(w.shot, "id")
	f := w.scout
	states := scoutStates
	if pid == "" {
		states = []string{scoutStates[0], scoutStates[1], scoutStates[2], scoutStates[4]}
	}
	rows := []any{attrs("id", "scouting"), el("h2", txt("Scouting library"))}
	if !w.inspection() {
		rows = append(rows, el("p", txt("Keep source footage here before assigning it to a project.")), w.scoutUpload())
		if f.moment != "" && !w.submission.Submitted() {
			for _, use := range w.scoutUsage[f.moment] {
				if use.project != pid || use.shot != sid {
					continue
				}
				status := "Available in "
				if use.binned {
					status = "This copy is in the bin. Open to restore it in "
				}
				rows = append(rows, cls("p", "scout-result", attrs("role", "status"), txt(status), link(use.label, use.url, "ready-link")))
				break
			}
		}
	}
	if len(w.projectIssues) > 0 {
		rows = append(rows, cls("p", "needs-work", txt("Placement counts exclude unreadable projects.")))
	}
	f, found, start, end := w.scoutPage()
	filters := el("form", attrs("method", "get", "action", "/#scouting", "class", "scout-filters"), hidden("view", "scouting"), hidden("project", pid), hidden("shot", sid),
		el("label", txt("Search"), el("input", attrs("type", "search", "name", "q", "value", f.search, "placeholder", "Title, source, notes or file"))),
		w.selectField("", "Type", "type", f.kind, scoutTypes), w.selectField("", "Placement", "state", f.state, states), button("Search"))
	rows = append(rows, filters)
	base := pageURL(pid, "scouting", sid, "")
	pageLink := func(label string, n int) gosx.Node {
		p := f
		p.page = n
		return link(label, base+"&"+p.params().Encode()+"#scouting", "button secondary")
	}
	count := "No matching moments"
	if len(found) > 0 {
		count = fmt.Sprintf("%d–%d of %d · Newest first", start+1, end, len(found))
	}
	nav := []any{attrs("class", "library-count", "aria-label", "Scouting pages"), el("strong", txt(count))}
	if f.search != "" || f.kind != scoutTypes[0] || f.state != scoutStates[0] {
		nav = append(nav, link("Reset filters", base+"#scouting", "ready-link"))
	}
	if start > 0 {
		nav = append(nav, pageLink("Previous", f.page-1))
	}
	if end < len(found) {
		nav = append(nav, pageLink("Next", f.page+1))
	}
	if end > start {
		verify := base + "&" + f.params().Encode() + "&check=hashes#scouting"
		nav = append(nav, link("Verify this page", verify, "button secondary"))
	}
	rows = append(rows, el("nav", nav...))
	if w.scoutChecks != nil && end > start {
		good := 0
		for _, note := range w.scoutChecks {
			if note == "" {
				good++
			}
		}
		rows = append(rows, cls("p", "fine", attrs("role", "status"), txt(fmt.Sprintf("%d of %d files match their saved checksums on this page.", good, end-start))))
	}
	editable := !w.inspection() && len(w.shots) > 0 && len(found) > 0
	cards := []any{attrs("class", "scout-grid")}
	for _, a := range found[start:end] {
		cards = append(cards, w.scoutCard(a, editable))
	}
	grid := el("div", cards...)
	if editable {
		fields := w.controls("/scout-promote")
		fields = append(fields, hidden("scout_query", f.params().Encode()), cls("div", "scout-destination", shotPicker(w.shots, sid), cls("span", "fine", txt("Copies arrive unselected. Existing takes stay in place."))), grid)
		rows = append(rows, el("form", fields...))
	} else {
		rows = append(rows, grid)
	}
	if len(found) > scoutPageSize {
		rows = append(rows, el("nav", nav...))
	}
	return cls("section", "paper", rows...)
}

func (w workspacePage) scoutCard(a ProjectDocument, editable bool) gosx.Node {
	id := shotText(a, "id")
	_, valid := scoutPath(a)
	src := "/scouted-media?id=" + url.QueryEscape(id)
	info := shotText(a, "original_name")
	preview := cls("p", "needs-work", txt("Preview unavailable"))
	if valid && shotText(a, "kind") == "clip" {
		n, d := number(a, "fps_num"), number(a, "fps_den")
		start, end := number(a, "in_frame"), number(a, "out_frame")
		valid = validScoutFrames(a)
		if valid {
			info += fmt.Sprintf(" · frames %.0f–%.0f · %.0f/%.0f fps", start, end, n, d)
			preview = el("video", attrs("controls", "controls", "preload", "none", "playsinline", "", "src", fmt.Sprintf("%s#t=%.9f,%.9f", src, start*d/n, end*d/n)))
		}
	} else if valid {
		preview = el("a", attrs("href", src, "target", "_blank", "rel", "noopener"), el("img", attrs("src", src+"&preview=grid", "loading", "lazy", "decoding", "async", "alt", shotText(a, "title"))))
	}
	body := []any{preview, el("h3", txt(shotText(a, "title"))), cls("p", "fine", txt(shotText(a, "source"))), el("p", txt(shotText(a, "notes"))), cls("p", "fine", txt(info))}
	if message, checked := w.scoutChecks[id]; checked {
		if message == "" {
			body = append(body, cls("p", "status", txt("Contents verified")))
		} else {
			body = append(body, cls("p", "needs-work", txt(message)))
			editable = false
		}
	}
	uses := w.scoutUsage[id]
	for _, binned := range []bool{false, true} {
		var links []any
		for _, use := range uses {
			if use.binned == binned {
				links = append(links, el("p", link(use.label, use.url, "ready-link")))
			}
		}
		if len(links) == 0 {
			continue
		}
		label := "Used in " + countLabel(len(links), "shot placement")
		if binned {
			label = fmt.Sprintf("In bin (%d) · Open to review", len(links))
		}
		body = append(body, el("details", append([]any{el("summary", txt(label))}, links...)...))
	}
	if editable && valid {
		body = append(body, el("button", attrs("name", "moment", "value", id, "type", "submit"), txt("Copy to shot")))
	}
	return cls("article", "scout-card", body...)
}

func shotPicker(shots []ProjectDocument, selected string) gosx.Node {
	opts := []any{attrs("name", "target_shot", "required", "required")}
	for i, s := range shots {
		a := attrs("value", shotText(s, "id"))
		if shotText(s, "id") == selected {
			a = append(a, attrs("selected", "selected")...)
		}
		opts = append(opts, el("option", a, txt(fmt.Sprintf("%03d · %s", (i+1)*10, shotText(s, "title")))))
	}
	return el("label", txt("Copy destination"), el("select", opts...))
}
