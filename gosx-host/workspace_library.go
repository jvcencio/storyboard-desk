package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"m31labs.dev/gosx"
)

const libraryPageSize = 12
const contactSheetSize = 36

type libraryQuery struct {
	origin, scope, search, state, pin, pair string
	layout, focus, kind                     string
	page                                    int
}

var libraryScopes = []string{"This shot", "This scene", "Whole project"}
var libraryKinds = []string{"All media", "clip", "keyframe", "sketch"}
var libraryStates = []string{"All takes", "Selected", "Candidates", "Avoid", "Pending review", "Approved", "Needs approval", "Binned"}

func readLibraryQuery(q url.Values) libraryQuery {
	f := libraryQuery{scope: q.Get("scope"), search: strings.TrimSpace(q.Get("q")), state: q.Get("state"), pin: q.Get("pin"), pair: q.Get("pair")}
	if !containsField(libraryScopes, f.scope) {
		f.scope = libraryScopes[0]
	}
	if !containsField(libraryStates, f.state) {
		f.state = libraryStates[0]
	}
	f.page, _ = strconv.Atoi(q.Get("page"))
	f.focus = q.Get("focus")
	if q.Get("layout") == "sheet" {
		f.layout = "sheet"
	}
	if containsField(libraryKinds, q.Get("type")) {
		f.kind = q.Get("type")
	} else {
		f.kind = libraryKinds[0]
	}
	f.page = max(1, f.page)
	return f
}

func (f libraryQuery) limit() int {
	if f.layout == "sheet" {
		return contactSheetSize
	}
	return libraryPageSize
}

func (f libraryQuery) params() url.Values {
	q := url.Values{"scope": {f.scope}, "state": {f.state}}
	for k, v := range map[string]string{"q": f.search, "pin": f.pin, "pair": f.pair, "layout": f.layout, "type": f.kind, "focus": f.focus} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if f.page > 1 {
		q.Set("page", strconv.Itoa(f.page))
	}
	return q
}

func (f libraryQuery) href(project, shot, scene, provider string) string {
	q := f.params()
	q.Set("provider", provider)
	anchor := "#takes"
	if f.focus != "" {
		anchor = "#take-" + url.PathEscape(f.focus)
	}
	return pageURL(project, "library", shot, scene) + "&" + q.Encode() + anchor
}

type libraryTake struct{ shot, asset ProjectDocument }

func libraryAction(endpoint string) bool {
	switch endpoint {
	case "/select", "/bin", "/place", "/clip-range", "/review-clip", "/undo-placement", "/coverage-add", "/section-edit":
		return true
	}
	return false
}

// Derive navigation only from the library's filter fields. Submitted values
// cannot override the project or change the action's source shot and asset.
func libraryReturnQuery(id string, values url.Values) url.Values {
	raw, _ := url.ParseQuery(values.Get("library_query"))
	q := readLibraryQuery(raw).params()
	q.Set("project", id)
	q.Set("view", "library")
	q.Set("shot", values.Get("browse_shot"))
	q.Set("scene", values.Get("scene_filter"))
	q.Set("provider", values.Get("browse_provider"))
	return q
}

func (w workspacePage) takeDetails(endpoint, label string, forms ...gosx.Node) gosx.Node {
	children := []any{}
	if w.form(endpoint).Rejected != nil || endpoint == "/coverage-add" && w.form("/section-edit").Rejected != nil {
		children = append(children, attrs("open", "open"))
	}
	children = append(children, el("summary", txt(label)))
	for _, form := range forms {
		children = append(children, form)
	}
	return el("details", children...)
}

func (w workspacePage) rejectedTake() string {
	if !w.submission.Submitted() || !libraryAction(w.submission.Name) {
		return ""
	}
	v := w.submission.Result.Values
	if v["asset"] != "" {
		return v["shot"] + ":" + v["asset"]
	}
	if v["source_asset"] != "" {
		return v["source_shot"] + ":" + v["source_asset"]
	}
	return ""
}

func (t libraryTake) key() string {
	return shotText(t.shot, "id") + ":" + shotText(t.asset, "id")
}
func (t libraryTake) label() string {
	return fmt.Sprintf("%s · %s %g", shotText(t.shot, "title"), shotText(t.asset, "kind"), number(t.asset, "take"))
}

func (w workspacePage) libraryMatches(t libraryTake, needle string) bool {
	s, a := t.shot, t.asset
	if shotText(a, "binned_at") != "" && w.library.state != "Binned" && w.library.state != "All takes" {
		return false
	}
	kind := shotText(a, "kind")
	if w.library.kind != "" && w.library.kind != libraryKinds[0] && w.library.kind != kind {
		return false
	}
	selected := shotText(s, "selected_"+kind) == shotText(a, "id")
	review := object(a, "editorial_review")
	status := shotText(review, "status")
	if needle != "" {
		fields := []string{t.label(), shotText(s, "scene"), shotText(a, "original_name"), shotText(a, "id"), shotText(review, "setup"), shotText(review, "phase"), shotText(review, "note"), fmt.Sprintf("take %g", number(a, "take"))}
		if !strings.Contains(strings.ToLower(strings.Join(fields, " ")), needle) {
			return false
		}
	}
	switch w.library.state {
	case "Selected":
		return selected
	case "Binned":
		return shotText(a, "binned_at") != ""
	case "Candidates":
		return status == "candidate"
	case "Avoid":
		return status == "avoid"
	case "Pending review":
		return kind == "clip" && object(a, "source_ref") == nil && (status == "" || status == "pending")
	case "Approved", "Needs approval":
		return kind == "keyframe" && selected && imageApproved(w.project, s) == (w.library.state == "Approved")
	}
	return true
}

func (w workspacePage) libraryRows() ([]libraryTake, int) {
	rows := []libraryTake{}
	needle := strings.ToLower(w.library.search)
	focus := -1
	rejected := w.rejectedTake()
	for _, s := range w.shots {
		outside := w.library.scope == "This shot" && shotText(s, "id") != w.library.origin || w.library.scope == "This scene" && shotText(s, "scene") != shotText(w.shot, "scene")
		if outside && !strings.HasPrefix(rejected, shotText(s, "id")+":") {
			continue
		}
		assets := list(s, "assets")
		for i := len(assets) - 1; i >= 0; i-- {
			t := libraryTake{s, assets[i]}
			draft := rejected != "" && rejected == t.key()
			if !draft && (outside || !w.libraryMatches(t, needle)) {
				continue
			}
			if draft || rejected == "" && w.library.focus != "" && w.library.focus == t.key() {
				focus = len(rows)
			}
			rows = append(rows, t)
		}
	}
	page := min(max(1, w.library.page), 1+max(0, len(rows)-1)/w.library.limit())
	if focus >= 0 {
		page = 1 + focus/w.library.limit()
	}
	return rows, page
}

func (w workspacePage) browseLink(label string, f libraryQuery) gosx.Node {
	return link(label, f.href(shotText(w.project, "id"), w.library.origin, w.scene, w.promptProvider), "button secondary")
}

func (w workspacePage) compareTakeLink(a ProjectDocument) gosx.Node {
	f := w.library
	key := (libraryTake{w.shot, a}).key()
	label := "Pin for comparison"
	switch {
	case f.pin == key:
		label = "Unpin take"
		f.pin, f.pair = "", ""
	case f.pin != "":
		label = "Compare with pinned take"
		f.pair = key
		href := f.href(shotText(w.project, "id"), w.library.origin, w.scene, w.promptProvider)
		return link(label, strings.TrimSuffix(href, "#takes")+"#compare-takes", "button secondary")
	default:
		f.pin = key
		f.pair = ""
	}
	return w.browseLink(label, f)
}

func (w workspacePage) pinnedTake(key string) (libraryTake, bool) {
	sid, aid, ok := strings.Cut(key, ":")
	if !ok {
		return libraryTake{}, false
	}
	for _, s := range w.shots {
		if shotText(s, "id") == sid {
			a, err := findAsset(s, aid)
			return libraryTake{s, a}, err == nil && a != nil
		}
	}
	return libraryTake{}, false
}

func (w workspacePage) libraryCompare() gosx.Node {
	f := w.library
	clear := f
	clear.pin, clear.pair = "", ""
	remove := w.browseLink("Clear comparison", clear)
	a, ok := w.pinnedTake(f.pin)
	if !ok {
		return cls("div", "library-count", attrs("id", "compare-takes"), txt("Pinned take unavailable."), remove)
	}
	if f.pair == "" {
		return cls("div", "library-count", txt("Pinned · "+a.label()), remove)
	}
	b, ok := w.pinnedTake(f.pair)
	if !ok || a.key() == b.key() {
		return cls("div", "library-count", attrs("id", "compare-takes"), txt("Choose a different take."), remove)
	}
	if shotText(a.asset, "kind") != "clip" && shotText(b.asset, "kind") != "clip" {
		return w.compareStills(a, b, remove)
	}
	linked := shotText(a.asset, "kind") == "clip" && shotText(b.asset, "kind") == "clip"
	card := func(t libraryTake) gosx.Node {
		preview := w
		if linked {
			preview.view = "compare"
		}
		return cls("figure", "take-card", attrs("data-start", fmt.Sprint(number(t.asset, "in_seconds")), "data-end", fmt.Sprint(rangeEnd(t.asset))), preview.assetPreview(t.asset), el("figcaption", txt(t.label()+" · "+shotText(t.asset, "original_name"))))
	}
	children := []any{attrs("id", "compare-takes"), cls("div", "library-count", el("h2", txt("Compare takes")), remove), cls("div", "media-grid", card(a), card(b))}
	if linked {
		children = append(children, attrs("data-take-pair", "true"),
			cls("div", "pair-controls", el("button", attrs("type", "button", "data-pair-play", "", "disabled", "disabled"), txt("Play together")), el("button", attrs("type", "button", "data-pair-reset", "", "disabled", "disabled"), txt("Restart")), el("input", attrs("type", "range", "min", "0", "value", "0", "max", "1", "step", ".01", "aria-label", "Compare clip positions", "data-pair-time", "", "disabled", "disabled")), el("output", attrs("data-pair-clock", "", "aria-live", "off"))),
			cls("p", "fine", attrs("data-pair-status", "", "role", "status"), txt("Loading both clips…")))
	}
	return cls("section", "paper", children...)
}

func (w workspacePage) compareStills(a, b libraryTake, remove gosx.Node) gosx.Node {
	mode := func(key, label string) gosx.Node {
		return el("button", attrs("type", "button", "data-still-mode", key, "aria-pressed", strconv.FormatBool(key == "side")), txt(label))
	}
	caption := func(letter string, t libraryTake) gosx.Node {
		return el("div", el("strong", txt(letter+" · ")), link(t.label(), w.takeLink(shotText(t.shot, "id"), shotText(t.asset, "id")), "ready-link"),
			cls("div", "fine", txt(shotText(t.asset, "original_name")), el("span", attrs("data-still-size", letter))))
	}
	figure := func(letter string, t libraryTake) gosx.Node {
		return cls("figure", "take-card", attrs("aria-label", letter+" · "+t.label()), w.assetPreview(t.asset))
	}
	return cls("section", "paper still-compare", attrs("data-still-pair", "side", "id", "compare-takes"),
		cls("div", "library-count", el("h2", txt("Compare takes")), remove),
		cls("div", "pair-controls",
			mode("side", "Side by side"), mode("split", "Split view"), mode("a", "A only"), mode("b", "B only"),
			el("label", txt("Zoom"), el("select", attrs("data-still-zoom", "true"),
				el("option", attrs("value", "1"), txt("Fit")), el("option", attrs("value", "2"), txt("2×")), el("option", attrs("value", "4"), txt("4×"))))),
		cls("div", "still-labels", caption("A", a), caption("B", b)),
		cls("div", "still-viewport", attrs("tabindex", "0", "role", "region", "aria-label", "Take images. Scroll to pan when zoomed."),
			cls("div", "still-frame", figure("A", a), figure("B", b))),
		cls("div", "still-divider", el("span", txt("A")), el("input", attrs("type", "range", "min", "0", "max", "100", "step", "1", "value", "50", "aria-label", "Percentage showing take A", "data-still-slider", "true")), el("span", txt("B"))),
		el("p", attrs("class", "fine", "role", "status", "data-still-status", "true"), txt("Loading the original stills…")))
}

func (w workspacePage) mediaLibrary() gosx.Node {
	w.library.origin = shotText(w.shot, "id")
	if w.rejectedTake() != "" {
		w.library.layout = ""
	}
	rows, page := w.libraryRows()
	w.library.page = page
	w.library.focus = ""
	f := w.library
	options := []any{attrs("method", "get", "action", "/#takes", "class", "library-filters"), hidden("project", shotText(w.project, "id")), hidden("view", "library"), hidden("pin", f.pin),
		hidden("layout", f.layout), w.shotSelector("shot", f.origin), w.selectField("", "Show", "scope", f.scope, libraryScopes), w.selectField("", "Type", "type", f.kind, libraryKinds), w.selectField("", "Status", "state", f.state, libraryStates),
		el("label", txt("Search"), el("input", attrs("type", "search", "name", "q", "value", f.search, "placeholder", "File, shot, take or note"))),
	}
	if !w.inspection() {
		options = append(options, w.selectField("", "Prompt destination", "provider", w.promptProvider, []string{"grok", "flow", "gemini", "other"}))
	}
	options = append(options, button("Apply filters"))
	tools := []any{el("h2", txt("Media Library")), el("form", options...)}
	if !w.inspection() {
		importBox := cls("div", "library-import", el("h3", txt("Import to "+shotText(w.shot, "title"))), w.uploadForm(""), cls("p", "fine", txt("Originals stay in place. New takes arrive unselected.")))
		tools = append(tools, importBox)
	}
	panels := []any{cls("div", "paper library-tools", tools...)}
	if f.pin != "" {
		panels = append(panels, w.libraryCompare())
	}
	start := (page - 1) * f.limit()
	end := min(len(rows), start+f.limit())
	count := "No matching takes"
	if len(rows) == 1 {
		count = "1 take"
	} else if len(rows) > 0 {
		count = fmt.Sprintf("%d–%d of %d takes", start+1, end, len(rows))
	}
	nav := []any{attrs("class", "library-count", "aria-label", "Take pages"), el("strong", txt(count))}
	toggle := f
	switchName := "Contact sheet"
	grid := "media-grid"
	toggle.layout = "sheet"
	if f.layout == "sheet" {
		toggle.layout = ""
		switchName = "Detailed cards"
		grid = "contact-sheet"
	}
	toggle.page = 1 + start/toggle.limit()
	nav = append(nav, w.browseLink(switchName, toggle))
	if f.search != "" || f.state != libraryStates[0] || f.scope != libraryScopes[0] || f.kind != libraryKinds[0] {
		reset := readLibraryQuery(nil)
		reset.pin, reset.layout = f.pin, f.layout
		nav = append(nav, w.browseLink("Reset filters", reset))
	}
	if page > 1 {
		prev := f
		prev.page--
		nav = append(nav, w.browseLink("Previous", prev))
	}
	if end < len(rows) {
		next := f
		next.page++
		nav = append(nav, w.browseLink("Next", next))
	}
	panels = append(panels, el("nav", nav...))
	cards := []any{}
	var uses map[string][]takeUse
	if f.layout != "sheet" {
		uses = w.linkedUses(rows[start:end])
	}
	for _, t := range rows[start:end] {
		c := w
		c.shot = t.shot
		if f.layout == "sheet" {
			cards = append(cards, c.thumbnail(t))
		} else {
			cards = append(cards, c.takeCard(t.asset, uses[t.key()]))
		}
	}
	panels = append(panels, cls("div", grid, fragment(cards...)))
	if len(rows) > f.limit() {
		panels = append(panels, el("nav", nav...))
	}
	if !w.inspection() {
		undo := append(w.controls("/undo-placement"), button("Undo last footage placement"))
		panels = append(panels, el("form", undo...), w.prompts())
		if !w.labMode() {
			panels = append(panels, w.localDrawing(), w.localJobs())
		}
	}
	return el("section", append([]any{attrs("id", "takes")}, panels...)...)
}

func (w workspacePage) thumbnail(t libraryTake) gosx.Node {
	f := w.library
	f.layout, f.focus = "", t.key()
	href := f.href(shotText(w.project, "id"), f.origin, w.scene, w.promptProvider)
	kind := shotText(t.asset, "kind")
	path := previewPath(kind, shotText(t.asset, "path"), shotText(t.asset, "poster_path"))
	preview := cls("span", "thumb-empty", txt("Open "+kind))
	if path != "" {
		preview = el("img", attrs("src", mediaURL(shotText(w.project, "id"), path)+"?preview=grid", "alt", "", "loading", "lazy", "decoding", "async"))
	}
	var tags []string
	if shotText(t.asset, "binned_at") != "" {
		tags = append(tags, "Binned")
	} else if shotText(t.shot, "selected_"+kind) == shotText(t.asset, "id") {
		tags = append(tags, "Selected")
		if kind == "keyframe" && imageApproved(w.project, t.shot) {
			tags = append(tags, "Approved")
		}
	}
	if review := shotText(object(t.asset, "editorial_review"), "status"); review != "" {
		tags = append(tags, review)
	}
	if kind == "clip" && rangeEnd(t.asset) > 0 {
		tags = append(tags, fmt.Sprintf("%.2f s", max(0, rangeEnd(t.asset)-number(t.asset, "in_seconds"))))
	}
	return cls("article", "sheet-take", el("a", attrs("href", href, "class", "open-take"), preview, el("strong", txt(t.label())), cls("span", "fine", txt(shotText(t.asset, "original_name"))), cls("span", "sheet-tags", txt(strings.Join(tags, " · ")))), w.compareTakeLink(t.asset))
}
