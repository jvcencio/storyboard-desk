package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	jsonv2 "github.com/go-json-experiment/json"
	"m31labs.dev/gosx"
)

const libraryPageSize = 12
const contactSheetSize = 36

type libraryQuery struct {
	origin, scope, search, state, pin, pair string
	layout, focus, kind                     string
	page, shotNumber                        int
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
	case "/select", "/bin", "/place", "/clip-range", "/review-clip", "/undo-placement", "/undo-take", "/coverage-add", "/section-edit":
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

// Filter the lightweight fields across all shots, then materialize only
// assets belonging to the requested page. Preserve full documents on cards
// so edit controls, source references and rejected drafts use the same data.
type libraryReview struct {
	Status string `json:"status"`
	Setup  string `json:"setup"`
	Phase  string `json:"phase"`
	Note   string `json:"note"`
}
type libraryEntry struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`
	Take     float64       `json:"take"`
	Binned   string        `json:"binned_at"`
	Original string        `json:"original_name"`
	Review   libraryReview `json:"editorial_review"`
	Source   *struct{}     `json:"source_ref"`
}

func libraryEntries(raw []byte, buf []libraryEntry) []libraryEntry {
	if len(raw) == 0 {
		return buf[:0]
	}
	buf = buf[:0]
	if jsonv2.Unmarshal(raw, &buf) == nil {
		return buf
	}
	// Older documents may use duplicate keys or non-string fields. Read
	// those shots with the same permissive decoder as the detail cards.
	buf = buf[:0]
	for _, a := range list(ProjectDocument{"assets": raw}, "assets") {
		review := object(a, "editorial_review")
		t := libraryEntry{ID: shotText(a, "id"), Kind: shotText(a, "kind"), Take: number(a, "take"), Binned: shotText(a, "binned_at"), Original: shotText(a, "original_name"),
			Review: libraryReview{shotText(review, "status"), shotText(review, "setup"), shotText(review, "phase"), shotText(review, "note")}}
		if object(a, "source_ref") != nil {
			t.Source = &struct{}{}
		}
		buf = append(buf, t)
	}
	return buf
}

func (w workspacePage) libraryMatches(s ProjectDocument, a *libraryEntry, needle string) bool {
	kind := a.Kind
	if a.Binned != "" && w.library.state != "Binned" && w.library.state != "All takes" {
		return false
	}
	if w.library.kind != "" && w.library.kind != libraryKinds[0] && w.library.kind != kind {
		return false
	}
	status := a.Review.Status
	switch w.library.state {
	case "Selected":
		if shotText(s, "selected_"+kind) != a.ID {
			return false
		}
	case "Binned":
		if a.Binned == "" {
			return false
		}
	case "Candidates":
		if status != "candidate" {
			return false
		}
	case "Avoid":
		if status != "avoid" {
			return false
		}
	case "Pending review":
		if kind != "clip" || a.Source != nil || (status != "" && status != "pending") {
			return false
		}
	case "Approved", "Needs approval":
		if kind != "keyframe" || shotText(s, "selected_keyframe") != a.ID || imageApproved(w.project, s) != (w.library.state == "Approved") {
			return false
		}
	}
	if needle == "" {
		return true
	}
	take := strconv.FormatFloat(a.Take, 'g', -1, 64)
	fields := []string{shotText(s, "title"), "·", kind, take, shotText(s, "scene"), a.Original, a.ID, a.Review.Setup, a.Review.Phase, a.Review.Note, "take", take}
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), needle)
}

// Only treat a leading # followed by a number as a shot lookup.
// Ordinary hashtags remain searchable in filenames and notes.
func librarySearch(search string) (int, string) {
	needle := strings.ToLower(strings.TrimSpace(search))
	if tail, ok := strings.CutPrefix(needle, "#"); ok {
		token, rest, _ := strings.Cut(tail, " ")
		if n, err := strconv.Atoi(token); err == nil && token[0] >= '0' && token[0] <= '9' {
			return n, strings.TrimSpace(rest)
		}
	}
	return -1, needle
}

func (w workspacePage) libraryRows() ([]libraryTake, int, int) {
	type position struct{ shot, asset int }
	var matches []position
	exact, needle := librarySearch(w.library.search)
	focus := -1
	rejected := w.rejectedTake()
	var entries []libraryEntry
	for n, s := range w.shots {
		sid := shotText(s, "id")
		outside := w.library.scope == "This shot" && sid != w.library.origin || w.library.scope == "This scene" && shotText(s, "scene") != shotText(w.shot, "scene")
		outside = outside || exact >= 0 && (n+1)*10 != exact
		if outside && !strings.HasPrefix(rejected, sid+":") {
			continue
		}
		entries = libraryEntries(s["assets"], entries)
		for i := len(entries) - 1; i >= 0; i-- {
			t := &entries[i]
			draft := rejected != "" && rejected == sid+":"+t.ID
			if !draft && (outside || !w.libraryMatches(s, t, needle)) {
				continue
			}
			if draft || rejected == "" && w.library.focus != "" && w.library.focus == sid+":"+t.ID {
				focus = len(matches)
			}
			matches = append(matches, position{n, i})
		}
	}
	total, limit := len(matches), w.library.limit()
	page := min(max(1, w.library.page), 1+max(0, total-1)/limit)
	if focus >= 0 {
		page = 1 + focus/limit
	}
	start := (page - 1) * limit
	var assets []ProjectDocument
	prior := -1
	rows := make([]libraryTake, 0, min(limit, total))
	for _, pos := range matches[start:min(total, start+limit)] {
		shot := w.shots[pos.shot]
		if prior != pos.shot {
			assets = list(shot, "assets")
			prior = pos.shot
		}
		if pos.asset < len(assets) {
			rows = append(rows, libraryTake{shot, assets[pos.asset]})
		}
	}
	return rows, page, total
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
	return cls("section", "paper", append(children, w.pairChoice(a, b))...)
}

type comparisonStill struct {
	asset       ProjectDocument
	title, href string
}

func (w workspacePage) compareStills(a, b libraryTake, remove gosx.Node) gosx.Node {
	still := func(t libraryTake) comparisonStill {
		return comparisonStill{t.asset, t.label(), w.takeLink(shotText(t.shot, "id"), shotText(t.asset, "id"))}
	}
	return w.stillPair("Compare takes", still(a), still(b), remove, w.pairChoice(a, b))
}

func (w workspacePage) stillPair(heading string, a, b comparisonStill, remove, choice gosx.Node) gosx.Node {
	mode := func(key, label string) gosx.Node {
		return el("button", attrs("type", "button", "data-still-mode", key, "aria-pressed", strconv.FormatBool(key == "side")), txt(label))
	}
	caption := func(letter string, t comparisonStill) gosx.Node {
		return el("div", el("strong", txt(letter+" · ")), link(t.title, t.href, "ready-link"),
			cls("div", "fine", txt(shotText(t.asset, "original_name")), el("span", attrs("data-still-size", letter))))
	}
	figure := func(letter string, t comparisonStill) gosx.Node {
		return cls("figure", "take-card", attrs("aria-label", letter+" · "+t.title), w.assetPreview(t.asset))
	}
	return cls("section", "paper still-compare", attrs("data-still-pair", "side", "id", "compare-takes"),
		cls("div", "library-count", el("h2", txt(heading)), remove),
		cls("div", "pair-controls",
			mode("side", "Side by side"), mode("split", "Split view"), mode("a", "A only"), mode("b", "B only"),
			el("label", txt("Zoom"), el("select", attrs("data-still-zoom", "true"),
				el("option", attrs("value", "1"), txt("Fit")), el("option", attrs("value", "2"), txt("2×")), el("option", attrs("value", "4"), txt("4×"))))),
		cls("div", "still-labels", caption("A", a), caption("B", b)),
		cls("div", "still-viewport", attrs("tabindex", "0", "role", "region", "aria-label", "Take images. Scroll to pan when zoomed."),
			cls("div", "still-frame", figure("A", a), figure("B", b))),
		cls("div", "still-divider", el("span", txt("A")), el("input", attrs("type", "range", "min", "0", "max", "100", "step", "1", "value", "50", "aria-label", "Percentage showing take A", "data-still-slider", "true")), el("span", txt("B"))),
		el("p", attrs("class", "fine", "role", "status", "data-still-status", "true"), txt("Loading the original stills…")), choice)
}

func (w workspacePage) libraryPagePicker(pages int) gosx.Node {
	f := w.library
	nodes := []any{attrs("method", "get", "action", "/#takes", "class", "library-page"),
		hidden("project", shotText(w.project, "id")), hidden("view", "library"), hidden("shot", f.origin),
		hidden("scene", w.scene), hidden("provider", w.promptProvider)}
	params := f.params()
	for _, key := range []string{"scope", "state", "q", "pin", "pair", "layout", "type"} {
		if value := params.Get(key); value != "" {
			nodes = append(nodes, hidden(key, value))
		}
	}
	nodes = append(nodes, el("label", txt("Page"), el("input", attrs("name", "page", "type", "number", "min", "1", "max", strconv.Itoa(pages), "value", strconv.Itoa(f.page), "required", "required")), txt(fmt.Sprintf("of %d", pages))), button("Go"))
	return el("form", nodes...)
}

func (w workspacePage) mediaLibrary() gosx.Node {
	w.library.origin = shotText(w.shot, "id")
	if w.rejectedTake() != "" {
		w.library.layout = ""
	}
	rows, page, total := w.libraryRows()
	w.library.page = page
	w.library.focus = ""
	f := w.library
	options := []any{attrs("method", "get", "action", "/#takes", "class", "library-filters"), hidden("project", shotText(w.project, "id")), hidden("view", "library"), hidden("pin", f.pin),
		hidden("layout", f.layout), hidden("pair", f.pair), hidden("scene", w.scene), w.shotSelector("shot", f.origin), w.selectField("", "Show", "scope", f.scope, libraryScopes), w.selectField("", "Type", "type", f.kind, libraryKinds), w.selectField("", "Status", "state", f.state, libraryStates),
		el("label", txt("Search"), el("input", attrs("type", "search", "name", "q", "value", f.search, "placeholder", "File, #030, take or note"))),
	}
	if !w.inspection() {
		options = append(options, w.selectField("", "Prompt destination", "provider", w.promptProvider, []string{"grok", "flow", "gemini", "other"}))
	}
	options = append(options, button("Apply filters"))
	tools := []any{el("h2", txt("Media Library")), el("form", options...)}
	if w.lastTake != nil && w.labMode() {
		tools = append(tools, w.undoTakeForm())
	}
	if !w.inspection() {
		importBox := cls("div", "library-import", el("h3", txt("Import to "+shotText(w.shot, "title"))), w.uploadForm(""), cls("p", "fine", txt("Originals stay in place. New takes arrive unselected.")))
		tools = append(tools, importBox)
	}
	panels := []any{cls("div", "paper library-tools", tools...)}
	if f.pin != "" {
		panels = append(panels, w.libraryCompare())
	}
	start := (page - 1) * f.limit()
	end := min(total, start+f.limit())
	count := "No matching takes"
	if total == 1 {
		count = "1 take"
	} else if total > 0 {
		count = fmt.Sprintf("%d–%d of %d takes", start+1, end, total)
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
	if total == 0 && f.search != "" && f.scope != "Whole project" {
		wide := f
		wide.scope = "Whole project"
		nav = append(nav, w.browseLink("Search whole project", wide))
	}
	if f.search != "" || f.state != libraryStates[0] || f.scope != libraryScopes[0] || f.kind != libraryKinds[0] {
		reset := readLibraryQuery(nil)
		reset.pin, reset.pair, reset.layout = f.pin, f.pair, f.layout
		nav = append(nav, w.browseLink("Reset filters", reset))
	}
	if page > 1 {
		prev := f
		prev.page--
		nav = append(nav, w.browseLink("Previous", prev))
	}
	if total > 2*f.limit() {
		nav = append(nav, w.libraryPagePicker(1+(total-1)/f.limit()))
	}
	if end < total {
		next := f
		next.page++
		nav = append(nav, w.browseLink("Next", next))
	}
	panels = append(panels, el("nav", nav...))
	cards := []any{}
	var uses map[string][]takeUse
	if f.layout != "sheet" {
		uses = w.linkedUses(rows)
	}
	numbers := make(map[string]int, len(w.shots))
	for i, shot := range w.shots {
		numbers[shotText(shot, "id")] = (i + 1) * 10
	}
	for _, t := range rows {
		c := w
		c.shot = t.shot
		c.library.shotNumber = numbers[shotText(t.shot, "id")]
		if f.layout == "sheet" {
			cards = append(cards, c.thumbnail(t))
		} else {
			cards = append(cards, c.takeCard(t.asset, uses[t.key()]))
		}
	}
	panels = append(panels, cls("div", grid, fragment(cards...)))
	if total > f.limit() {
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
	return cls("article", "sheet-take", el("a", attrs("href", href, "class", "open-take"), preview, el("strong", txt(w.takeHeading(t.label()))), cls("span", "fine", txt(shotText(t.asset, "original_name"))), cls("span", "sheet-tags", txt(strings.Join(tags, " · ")))), w.compareSelection(t), w.compareTakeLink(t.asset))
}

func (w workspacePage) takeHeading(label string) string {
	if w.library.shotNumber > 0 {
		return fmt.Sprintf("#%03d · %s", w.library.shotNumber, label)
	}
	return label
}
