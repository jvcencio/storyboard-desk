package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"m31labs.dev/gosx"
	"m31labs.dev/gosx/action"
	"m31labs.dev/gosx/desktop"
	"m31labs.dev/gosx/game/audio/worklet"
)

//go:embed workspace.css blocking.css
var workspaceAssets embed.FS

type workspaceHandler struct {
	store             *ProjectStore
	csrf              string
	saveFile          func(desktop.SaveFileOptions) (string, error)
	saveMu            sync.Mutex
	labDownloadMu     sync.Mutex
	sheetMu           sync.Mutex
	takeUndoMu        sync.Mutex
	takeEdits         map[string]*takeEdit
	cutEdits          map[string]*cutUndo
	songEdits         map[string]*songUndo
	previews          gridPreviews
	onSave            func(int)
	liveRooms         *liveRoomManager
	runtime           *desktopRuntime
	skipLoopbackCheck bool
	mcp               *webmcpServer
}
type workspacePage struct {
	example                                             string
	shots                                               []ProjectDocument
	exportFiles                                         []exportFile
	store                                               *ProjectStore
	cloudState, quote                                   ProjectDocument
	cloudError, drawError, handoffClaude, handoffIntake string
	drawJobs, voiceQuotes                               []ProjectDocument
	quoteID                                             string
	projects                                            []ProjectDocument
	projectIssues                                       []string
	overview                                            map[string]*projectOverview
	space                                               *spaceEstimate
	lastTake                                            *takeEdit
	lastCut                                             *cutUndo
	lastSong                                            *songUndo
	switchSong, switchRevision                          string
	project, shot                                       ProjectDocument
	csrf, view, scene, message                          string
	promptProvider                                      string
	library                                             libraryQuery
	referenceFilter                                     referenceQuery
	showDrawing                                         bool
	readinessFilter                                     string
	auditionMaster                                      bool
	showActivity                                        bool
	pendingGeneration                                   []generationSummary
	sectionID, reviewFrom, cueID                        string
	gapQuery                                            url.Values
	moveTarget, moveSide                                string
	cutAt, cutRevision                                  string
	files                                               *fileReport
	options                                             *footageReport
	submission                                          action.View
	nativeSave                                          bool
	shared                                              bool
	liveRoom                                            liveRoomSnapshot
	planning                                            songPlanning
	backend                                             plannerSpec
	planningVerified                                    bool
	planningError, planningToken                        string
	scouts                                              []ProjectDocument
	scoutUsage                                          map[string][]scoutUse
	scout                                               scoutQuery
	scoutChecks                                         map[string]string
	comparison                                          *cutComparison
}

func el(tag string, children ...any) gosx.Node { return gosx.El(tag, children...) }
func fragment(children ...any) gosx.Node {
	nodes := []gosx.Node{}
	for _, child := range children {
		nodes = append(nodes, child.(gosx.Node))
	}
	return gosx.Fragment(nodes...)
}
func txt(s string) gosx.Node { return gosx.Text(s) }
func countLabel(n int, singular string) string {
	if n != 1 {
		singular += "s"
	}
	return fmt.Sprintf("%d %s", n, singular)
}
func attrs(pairs ...string) gosx.AttrList {
	if len(pairs) < 2 {
		return nil
	}
	nodes := make(gosx.AttrList, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		nodes = append(nodes, gosx.Attr(pairs[i], pairs[i+1]))
	}
	return nodes
}
func cls(tag, class string, children ...any) gosx.Node {
	return el(tag, append([]any{attrs("class", class)}, children...)...)
}
func link(label, href, class string) gosx.Node {
	if parsed, err := url.Parse(strings.TrimSpace(href)); err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") || strings.HasPrefix(href, "//") {
		href = "#"
	}
	a := attrs("href", href, "class", class)
	if strings.HasPrefix(href, "/download/") || (strings.HasPrefix(href, "/media/") && strings.Contains(href, "/exports/")) {
		return el("a", a, attrs("download", "download"), txt(label))
	}
	return el("a", a, txt(label))
}
func hidden(name, value string) gosx.Node {
	return el("input", attrs("type", "hidden", "name", name, "value", value))
}
func jsonFileField(target string) gosx.Node {
	return el("label", txt("Read a JSON file into the form"), el("input", attrs("type", "file", "accept", ".json,application/json", "data-json-file", target)), el("span", attrs("role", "status", "class", "fine")))
}
func button(label string) gosx.Node {
	return el("button", attrs("type", "submit", "class", "button primary"), txt(label))
}
func jsonText(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
func number(p ProjectDocument, k string) float64 {
	var n float64
	_ = json.Unmarshal(p[k], &n)
	return n
}
func boolean(p ProjectDocument, k string) bool { var b bool; _ = json.Unmarshal(p[k], &b); return b }
func list(p ProjectDocument, k string) []ProjectDocument {
	var rows []ProjectDocument
	_ = json.Unmarshal(p[k], &rows)
	return rows
}
func object(p ProjectDocument, k string) ProjectDocument {
	var doc ProjectDocument
	_ = json.Unmarshal(p[k], &doc)
	return doc
}
func pageURL(id, view, shot, scene string) string {
	q := url.Values{}
	if id != "" {
		q.Set("project", id)
	}
	if view != "" {
		q.Set("view", view)
	}
	if shot != "" {
		q.Set("shot", shot)
	}
	if scene != "" {
		q.Set("scene", scene)
	}
	return "/?" + q.Encode()
}
func (w workspacePage) href(view, shot string) string {
	return pageURL(shotText(w.project, "id"), view, shot, w.scene)
}
func (h *workspaceHandler) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	var err error
	if !h.skipLoopbackCheck {
		host, port, splitErr := net.SplitHostPort(r.Host)
		if splitErr != nil || host != "127.0.0.1" || port == "" {
			http.Error(rw, "Use the local workspace address", 403)
			return
		}
		workspaceHeaders(rw, "'self'")
	}
	if h.store != nil && h.store.inspect && !inspectionRequest(r) {
		http.Error(rw, "Read-only inspection", http.StatusForbidden)
		return
	}
	if h.store != nil && h.store.lab && r.Method == http.MethodPost && !labAction(r.URL.Path) {
		http.Error(rw, "Provider requests and local drawing are disabled in the lab. Return to the example project to keep working.", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/file-events" {
		h.fileEvents(rw, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/planning-events" {
		h.planningEvents(rw, r)
		return
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(r.URL.Path, "/lab-audio/") {
		h.labAudio(rw, r)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, "/client/assets/") {
		h.clientAsset(rw, r)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, "/gosx/assets/runtime/") {
		if !serveRuntimeHostAsset(rw, r) {
			http.NotFound(rw, r)
		}
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, "/audio/worklet/") {
		http.StripPrefix("/audio/worklet/", worklet.Handler()).ServeHTTP(rw, r)
		return
	}
	if r.Method == "GET" && (r.URL.Path == "/workspace.css" || r.URL.Path == "/blocking.css") {
		data, err := workspaceAssets.ReadFile(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "text/css; charset=utf-8")
		rw.Write(data)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/webmcp/tools" {
		h.handleWebMCPTools(rw, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/health" {
		h.serveHealth(rw)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/download/script" {
		p, err := h.store.Load(r.URL.Query().Get("project"))
		if err != nil {
			http.Error(rw, err.Error(), 400)
			return
		}
		rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
		rw.Header().Set("Content-Disposition", `attachment; filename="storyboard.txt"`)
		fmt.Fprint(rw, scriptText(p))
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/download/recovered" {
		h.recoveredDownload(rw, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/download/trial" {
		h.trialReport(rw, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/download/storyboard" {
		h.downloadSheet(rw, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/download/readiness" {
		values := r.URL.Query()
		name, contents, e := h.store.shotListCSV(values.Get("project"), values)
		if e != nil {
			status := http.StatusBadRequest
			if errors.Is(e, ErrRevision) {
				status = http.StatusConflict
			}
			http.Error(rw, e.Error(), status)
			return
		}
		rw.Header().Set("Content-Type", "text/csv; charset=utf-8")
		rw.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		rw.Write(contents)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && r.URL.Path == "/fal-dialogue.wav" {
		h.falDialoguePreview(rw, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		h.render(rw, r, 200, action.View{})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/music/waveform" {
		h.musicWaveform(rw, r)
		return
	}
	if (r.Method == "GET" || r.Method == "HEAD") && r.URL.Path == "/scouted-media" {
		h.scoutMedia(rw, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/download/plan" {
		p, err := h.store.Load(r.URL.Query().Get("project"))
		if err != nil {
			http.Error(rw, err.Error(), 400)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.Header().Set("Content-Disposition", `attachment; filename="storyboard-plan.json"`)
		fmt.Fprint(rw, jsonText(projectPlan(p)))
		return
	}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/media/") {
		h.media(rw, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/blocking/headless-preview" {
		h.blockingHeadlessPreview(rw, r)
		return
	}
	if r.Method != "POST" {
		http.NotFound(rw, r)
		return
	}
	if !h.skipLoopbackCheck {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(rw, "Invalid origin", 403)
			return
		}
	}
	if r.URL.Path == "/mcp" {
		h.handleLocalMCP(rw, r)
		return
	}
	if r.URL.Path == "/song-fit" {
		h.songFit(rw, r)
		return
	}
	if r.URL.Path == "/create-song" {
		h.createSongBoard(rw, r)
		return
	}
	if r.URL.Path == "/upload" || r.URL.Path == "/recording-copy" {
		h.upload(rw, r)
		return
	}
	bodyLimit := int64(2 << 20)
	if r.URL.Path == "/blocking/poster" || r.URL.Path == "/blocking/end-poster" || r.URL.Path == "/sketch/save" {
		// Base64 expands by 4/3 and form encoding can triple it again.
		bodyLimit = 4*blockingPosterLimit + 1<<20
	}
	if h.store.lab && (r.URL.Path == "/preview/plan" || r.URL.Path == "/plan") {
		bodyLimit = 4 << 20 // A 1 MiB plan can triple in size after form encoding.
	}
	r.Body = http.MaxBytesReader(rw, r.Body, bodyLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "Invalid form", 400)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(h.csrf)) != 1 {
		http.Error(rw, "Invalid token", 403)
		return
	}
	if r.URL.Path == "/blocking/preview" || r.URL.Path == "/blocking/poster" || r.URL.Path == "/blocking/end-poster" || r.URL.Path == "/blocking/frame" {
		h.runtime.RecordBlockingPreview()
		h.blockingRequest(rw, r)
		return
	}
	if r.URL.Path == "/blocking/end-sketch" {
		h.serveCoreAction(rw, r, h.useBlockingEndPosterAction)
		return
	}
	if r.URL.Path == "/sketch/save" {
		h.sketchSaveRequest(rw, r)
		return
	}
	if r.URL.Path == "/room/start" || r.URL.Path == "/room/stop" {
		h.liveRoomCommand(rw, r)
		return
	}
	if r.URL.Path == "/match-import" {
		h.checkImport(rw, r)
		return
	}
	if r.URL.Path == "/keep-project" {
		h.keepLabProject(rw, r)
		return
	}
	if r.URL.Path == "/review-cues" || r.URL.Path == "/add-cues" {
		h.reviewSongCues(rw, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/preview/") {
		h.previewChanges(rw, r)
		return
	}
	if handler := h.coreAction(r.URL.Path); handler != nil {
		h.serveCoreAction(rw, r, handler)
		return
	}
	values := r.PostForm
	id, sid := values.Get("project"), values.Get("shot")
	view := values.Get("view")
	if view == "" {
		view = "board"
	}
	var updated ProjectDocument
	if r.URL.Path == "/create" {
		raw := ProjectDocument{"title": rawValue(values.Get("title")), "brief": rawValue(values.Get("brief")), "lyrics": rawValue(values.Get("lyrics")), "aspect": rawValue(values.Get("aspect")), "music_video": rawValue(values.Get("music_video") == "true" || values.Get("start") == "planning"), "shots": rawValue([]ProjectDocument{{"title": rawValue("The opening"), "purpose": rawValue("Establish the story.")}})}
		if values.Get("template") != "" {
			raw, err = decodeDocument(values.Get("template"))
			if err == nil && shotText(raw, "template_kind") != "storyboard-project-v1" {
				err = fmt.Errorf("choose a storyboard-project-v1 template")
			}
		}
		if err == nil {
			if values.Get("start") == "drama" {
				raw["audio_first"] = rawValue(true)
				raw["music_video"] = rawValue(false)
			}
			updated, err = h.store.CreateTemplate(raw)
		}
	} else {
		var rev int
		rev, err = strconv.Atoi(values.Get("revision"))
		if err == nil {
			var previous *takeEdit
			if h.store.lab {
				previous = h.captureTake(r.URL.Path, id, sid, values.Get("asset"), rev)
			}
			switch r.URL.Path {
			case "/switch-song", "/undo-song":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				view = "music"
				updated, err = h.changeSong(r.Context(), id, rev, values, r.URL.Path == "/undo-song")
			case "/scene-audio-lock":
				updated, err = h.store.lockSceneAudio(id, sid, values.Get("asset"), rev)
			case "/scene-audio-cuts":
				updated, err = h.store.setSceneCuts(id, sid, rev, formValues(values))
			case "/scene-audio-mode":
				updated, err = h.store.UpdateProject(id, rev, ProjectDocument{"audio_first": rawValue(values.Get("enabled") == "true")})
			case "/production-receipt":
				var cs *CloudService
				cs, err = h.store.Cloud()
				if err == nil {
					err = cs.recordReceipt(id, sid, values)
				}
			case "/release-link":
				updated, err = h.store.linkRelease(id, rev, values.Get("release"), values.Get("upload_url"))
			case "/release-save":
				updated, err = h.store.saveRelease(id, rev, values)
			case "/release-package":
				_, err = h.store.releasePackage(id, values.Get("release"))
			case "/scout-promote":
				updated, err = h.store.promoteScout(id, values.Get("target_shot"), values.Get("moment"), rev)
			case "/passage-review":
				var cloud *CloudService
				cloud, err = h.store.Cloud()
				if err == nil {
					err = cloud.reviewPassage(id, values.Get("model"), values.Get("basis"), values.Get("confirmed") == "true", h.screenPassage)
				}
			case "/comparison-note":
				updated, err = h.store.saveCutNote(id, rev, values)
			case "/comparison-create":
				updated, err = h.store.preparePassage(id, sid, rev, values)
			case "/comparison-open":
				updated, err = h.store.switchPassage(id, rev, values.Get("basis"))
			case "/comparison-decision":
				updated, err = h.store.saveComparisonDecision(id, rev, values.Get("basis"), values.Get("decision"), values.Get("note"))
			case "/planning-check", "/planning-budget", "/planning-note", "/planning-decide", "/planning-send", "/planning-apply", "/planning-stop", "/planning-reconcile":
				err = h.planningCommand(r, id, rev)
			case "/download":
				err = h.downloadSaved(rw, r, id, values)
				if err == nil {
					return
				}
			case "/references":
				var refs []ProjectDocument
				if json.Unmarshal([]byte(values.Get("references")), &refs) != nil || refs == nil {
					err = fmt.Errorf("references must be a JSON array")
				} else {
					updated, err = h.store.UpdateProject(id, rev, ProjectDocument{"references": rawValue(refs)})
				}
			case "/color-script-lock":
				updated, err = h.store.LockColorScript(id, rev)
			case "/color-script-clear":
				updated, err = h.store.ClearColorScriptLock(id, rev)
			case "/draw", "/draw-cancel", "/draw-recover":
				err = h.drawingCommand(r.URL.Path, id, sid, rev, values)
			case "/claude":
				scene, shot := "", ""
				scope := values.Get("scope")
				if !containsField([]string{"shot", "scene", "episode"}, scope) {
					err = fmt.Errorf("choose a review scope")
				} else {
					if scope == "shot" {
						shot = sid
					}
					if scope == "scene" {
						scene = values.Get("scene_filter")
						if scene == "" {
							p, e := h.store.Load(id)
							if e != nil {
								err = e
							} else {
								target, e := findShot(p, sid)
								if e != nil {
									err = e
								} else {
									scene = shotText(target, "scene")
								}
							}
						}
						if scene == "" && err == nil {
							err = fmt.Errorf("choose a scene before exporting a scene review")
						}
					}
					if err == nil {
						var rel string
						rel, err = h.store.ExportClaude(id, scene, shot)
						if err == nil {
							h.runtime.RecordExport()
							err = h.finishExport(rw, r, id, rel)
							if err == nil {
								return
							}
						}
					}
				}

			case "/cloud-prepare", "/scene-voice-price":
				_, err = h.cloudCommand(rw, r, id, rev, values)
				if err == nil {
					return
				}
			case "/fal-connect", "/fal-bill", "/cloud-connect", "/cloud-allowance", "/cloud-brief", "/cloud-approve-brief", "/cloud-submit", "/cloud-resume", "/cloud-reconcile":
				updated, err = h.cloudCommand(rw, r, id, rev, values)
			case "/plan-sections":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				view = "sections"
				updated, err = h.store.saveGapPlan(r.Context(), id, rev, values)
			case "/edit-cue":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				updated, err = h.store.editCue(r.Context(), id, rev, values)
			case "/music-cue", "/section-save", "/section-split", "/coverage-add", "/coverage-edit", "/section-edit", "/section-undo", "/section-reel", "/section-export", "/cicada-save", "/cicada-sync", "/cicada-render":
				var rel string
				updated, rel, err = h.musicCommand(r.URL.Path, id, rev, values)
				if err == nil && rel != "" {
					h.runtime.RecordExport()
					err = h.finishExport(rw, r, id, rel)
					if err == nil {
						return
					}
				}
			case "/export":
				var rel string
				rel, err = h.store.ExportReview(id)
				if err == nil {
					h.runtime.RecordExport()
					err = h.finishExport(rw, r, id, rel)
					if err == nil {
						return
					}
				}
			case "/adjust-cut", "/undo-cut":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				view = "cut"
				updated, err = h.changeCut(id, sid, rev, values, r.URL.Path == "/undo-cut")
			case "/move-to":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				updated, err = h.store.mutate(id, rev, relocateShot(sid, values.Get("target"), values.Get("side")))
				view = "board"
				if err != nil {
					view = "order"
				}
			case "/select":
				updated, err = h.store.Choose(id, sid, values.Get("kind"), values.Get("asset"), values.Get("approve") == "true", rev)
			case "/bin":
				updated, err = h.store.Bin(id, sid, values.Get("asset"), values.Get("reason"), values.Get("restore") == "true", rev)
			case "/clip-range", "/place":
				var start, end, measured float64
				start, err = strconv.ParseFloat(values.Get("start"), 64)
				if err == nil {
					end, err = strconv.ParseFloat(values.Get("end"), 64)
				}
				if err == nil {
					measured, err = strconv.ParseFloat(values.Get("measured"), 64)
				}
				if err == nil {
					if r.URL.Path == "/place" {
						updated, err = h.store.PlaceClip(id, sid, values.Get("asset"), values.Get("target"), rev, start, end, measured)
					} else {
						updated, err = h.store.TrimClip(id, sid, values.Get("asset"), rev, start, end, measured)
					}
				}
			case "/undo-placement":
				updated, err = h.store.UndoPlacement(id, rev)
			case "/undo-take":
				if !h.store.lab {
					http.NotFound(rw, r)
					return
				}
				updated, err = h.undoTake(id, rev, values.Get("edit"))
			case "/review-clip":
				updated, err = h.store.ReviewClip(id, sid, values.Get("asset"), rev, values.Get("status"), values.Get("setup"), values.Get("phase"), values.Get("note"))
			case "/plan":
				if h.store.lab {
					view = "handoff"
					updated, err = h.store.applyLabPlan(formValues(values))
					break
				}
				var plan ProjectDocument
				plan, err = decodeDocument(values.Get("plan"))
				if err == nil {
					updated, err = h.store.ApplyPlan(id, rev, plan)
				}
			default:
				http.NotFound(rw, r)
				return
			}
			if err == nil && previous != nil && updated != nil {
				h.rememberTake(previous, updated)
			}
		}
	}
	if err != nil {
		status := 400
		if errors.Is(err, ErrRevision) {
			status = 409
		}
		if h.saveFile != nil && r.Header.Get("Accept") == "application/json" {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(status)
			json.NewEncoder(rw).Encode(map[string]string{"error": err.Error()})
			return
		}
		q := r.URL.Query()
		q.Set("project", id)
		q.Set("shot", sid)
		q.Set("view", view)
		if view == "library" && values.Get("library_query") != "" {
			q = libraryReturnQuery(id, values)
		}
		if view == "scouting" && r.URL.Path == "/scout-promote" {
			q = scoutReturnQuery(id, values)
		}
		if view == "cut" {
			q.Set("scene", values.Get("scene_filter"))
		}
		if view == "sections" {
			q.Set("section", values.Get("section"))
			q.Set("scene", values.Get("scene_filter"))
		}
		if view == "scene-audio" {
			q.Set("quote", values.Get("comparison_quote"))
		}
		if values.Get("planner") == openAISpec.Name {
			q.Set("planner", openAISpec.Name)
		}
		r.URL.RawQuery = q.Encode()
		draft := formValues(values)
		if r.URL.Path == "/coverage-edit" && values.Get("operation") == "update" {
			for _, field := range []string{"include_in_handoff", "exclusive"} {
				draft[field] = strconv.FormatBool(values.Get(field) == "true")
			}
		}
		h.render(rw, r, status, formFailure(r.URL.Path, draft, err))
		return
	}
	if updated != nil {
		id = shotText(updated, "id")
		h.notifyHostSave(id, updated, r.URL.Path)
	}
	if r.URL.Path == "/create" {
		view = "board"
		if values.Get("start") == "drama" {
			view = "scene-audio"
		}
		if values.Get("start") == "planning" && values.Get("template") == "" {
			view = "planning"
		}
		sid = ""
	}
	// Keep a root redirect for original form clients; richer navigation supplies view.
	target := "/"
	if values.Has("view") {
		target = pageURL(id, view, sid, values.Get("scene_filter"))
	}
	if r.URL.Path == "/move-to" {
		target = pageURL(id, "board", sid, "") + "#active-shot"
	}
	if r.URL.Path == "/switch-song" || r.URL.Path == "/undo-song" {
		target = pageURL(id, "music", sid, values.Get("scene_filter")) + "#music-editor"
	}
	if r.URL.Path == "/adjust-cut" || r.URL.Path == "/undo-cut" {
		target = pageURL(id, "cut", sid, values.Get("scene_filter")) + "#adjust-cut"
	}
	if h.store.lab && view == "music" && (r.URL.Path == "/edit-cue" || r.URL.Path == "/music-cue") {
		target += "#song-cues"
	}
	if view == "library" && values.Get("library_query") != "" {
		target = "/?" + libraryReturnQuery(id, values).Encode() + "#takes"
	}
	if view == "scouting" && r.URL.Path == "/scout-promote" {
		target = "/?" + scoutReturnQuery(id, values).Encode() + "#scouting"
	}
	if view == "sections" {
		if section := sectionReturnID(updated, r.URL.Path, values); section != "" {
			target = sectionURL(id, sid, values.Get("scene_filter"), section)
		}
	}
	if view == "scene-audio" && preparedJobID.MatchString(values.Get("comparison_quote")) {
		target += "&quote=" + url.QueryEscape(values.Get("comparison_quote")) + "#scene-voice"
	}
	if strings.HasPrefix(r.URL.Path, "/planning-") {
		if values.Has("view") && values.Get("planner") == openAISpec.Name {
			target += "&planner=" + openAISpec.Name
		}
		switch r.URL.Path {
		case "/planning-budget", "/planning-check":
			target += "#planning-settings"
		case "/planning-send", "/planning-stop", "/planning-reconcile", "/planning-apply":
			target += "#planning-activity"
		case "/planning-note":
			target += "#planning-notes"
		case "/planning-decide":
			target += "#planning-direction"
		}
	}
	http.Redirect(rw, r, target, 303)
}

func workspaceHeaders(w http.ResponseWriter, connectSources string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self' 'wasm-unsafe-eval'; img-src 'self' data:; media-src 'self' blob:; connect-src "+connectSources+"; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
}

func (h *workspaceHandler) render(rw http.ResponseWriter, r *http.Request, status int, submission action.View) {
	runtime, err := editorRuntime()
	if err != nil {
		http.Error(rw, err.Error(), 503)
		return
	}
	query := r.URL.Query()
	id := query.Get("project")
	var scoutUsage map[string][]scoutUse
	if query.Get("view") == "scouting" {
		scoutUsage = map[string][]scoutUse{}
	}
	index := workspaceIndex{id: id, usage: scoutUsage}
	if scoutUsage != nil {
		index.cancelled = r.Context().Err
	}
	if query.Get("view") == "overview" {
		if !(h.store.inspect || h.store.lab) || r.Method != http.MethodGet || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.NotFound(rw, r)
			return
		}
		index.overview = map[string]*projectOverview{}
		index.cancelled = r.Context().Err
	}
	projects, err := h.store.workspaceProjects(&index)
	project := index.selected
	if err != nil {
		http.Error(rw, err.Error(), 500)
		return
	}
	if project.document == nil && id != "" {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.WriteHeader(http.StatusNotFound)
		fmt.Fprint(rw, gosx.RenderHTML(el("main", el("h1", txt("Project unavailable")), el("p", txt("The project could not be opened. Its files have been left in place.")), link("Open other projects", "/", "button"))))
		return
	}
	w := workspacePage{store: h.store, nativeSave: h.saveFile != nil, quoteID: query.Get("quote"),
		projects: projects, projectIssues: index.issues, project: project.document, shots: project.shots, csrf: h.csrf,
		view: query.Get("view"), scene: query.Get("scene"), message: submission.Message(), submission: submission}
	if w.view == "music" && w.canReviewDraft("/project") {
		// A stale lyrics-only submission needs the full editor to resolve
		// the music-mode flag as well as any competing text.
		w.view = "direction"
	}
	if (w.view == "trial" && !w.hasTrial()) || (w.view == "audition" && !w.labMode()) {
		http.NotFound(rw, r)
		return
	}
	if w.view == "scouting" {
		w.scout = readScoutQuery(query)
		if w.project == nil && w.scout.state == "Used in this project" {
			w.scout.state = scoutStates[0]
		}
	}
	w.readinessFilter = query.Get("show")
	w.showActivity = query.Get("open") == "activity"
	w.sectionID = query.Get("section")
	if w.labMode() && w.view == "sections" {
		if submission.Name == "/plan-sections" {
			v := submission.Result.Values
			w.gapQuery = url.Values{"gap": {v["gap"]}, "preview": {"1"}, "split": gapMarks(v["marks"])}
		} else if query.Get("gap") != "" {
			w.gapQuery = query
		}
	}
	w.cueID = query.Get("cue")
	if w.labMode() && w.view == "music" && w.project != nil {
		w.lastSong = h.previousSong(w.project)
		if r.Method == http.MethodGet {
			w.switchSong, w.switchRevision = query.Get("switch"), query.Get("revision")
		}
		if submission.Name == "/switch-song" || submission.Name == "/undo-song" {
			w.submission = action.View{}
			w.message += ". The saved soundtrack was left alone."
		}
	}
	if submission.Name == "/edit-cue" {
		w.cueID = submission.Result.Values["cue"]
	}
	if query.Get("start") == "here" {
		w.reviewFrom = query.Get("shot")
	}
	if w.view == "references" {
		w.referenceFilter = readReferenceQuery(query)
	}
	if w.view == "library" {
		w.library = readLibraryQuery(query)
		if w.labMode() {
			w.lastTake = h.lastTake(shotText(w.project, "id"), documentRevision(w.project))
		}
		w.showDrawing = query.Get("drawing") == "1" || submission.Name == "/draw"
	}
	w.scoutUsage = scoutUsage
	if w.view == "scouting" {
		w.scouts, err = h.store.scoutRows()
		if err != nil {
			w.message = err.Error()
			w.scouts = nil
		} else if r.Method == http.MethodGet && query.Get("check") == "hashes" && r.Header.Get("Sec-Fetch-Site") != "cross-site" {
			w.checkScoutPage(r.Context())
			if r.Context().Err() != nil {
				return
			}
		}
	}
	w.promptProvider = query.Get("provider")
	w.backend, _ = choosePlanner(query.Get("planner"))
	if w.backend.Name == "" {
		w.backend = claudeSpec
	}
	if !containsField([]string{"grok", "flow", "gemini", "other"}, w.promptProvider) {
		w.promptProvider = "grok"
	}
	if w.view == "" {
		w.view = "board"
	}
	if w.view == "audition" && r.Method == http.MethodGet && query.Get("listen") == "master" && w.canAuditionMaster() {
		w.auditionMaster = true
	} else if w.view == "audition" && w.sampleBoard() && r.Method == http.MethodGet {
		if query.Get("example") == "songs" && object(w.project, "soundtrack") == nil {
			w.example = "songs"
		}
		if query.Get("example") == "tempo" {
			w.example = "tempo"
		}
	}
	w.selectShot(query.Get("shot"))
	if !h.store.inspect && !h.store.lab {
		w.liveRoom = h.roomStatus(shotText(w.project, "id"))
	}
	if w.view == "cut" {
		if !w.labMode() || w.shared || w.shot == nil || shotText(w.shot, "id") != query.Get("shot") {
			http.NotFound(rw, r)
			return
		}
		w.lastCut = h.previousCut(id, query.Get("shot"), documentRevision(w.project))
		if submission.Submitted() {
			w.submission = action.View{}
			w.message += ". No timing changed. Preview the cut again."
		} else {
			w.cutAt, w.cutRevision = query.Get("at"), query.Get("revision")
		}
	}
	if w.view == "order" {
		if !w.labMode() || w.shared || w.shot == nil || shotText(w.shot, "id") != query.Get("shot") {
			http.NotFound(rw, r)
			return
		}
		if submission.Name == "/move-to" {
			w.submission = action.View{}
			w.message += ". No shots moved. Preview again against the latest board."
		} else {
			w.moveTarget, w.moveSide = query.Get("target"), query.Get("side")
		}
	}
	if w.view == "exports" && w.project != nil {
		verify := ""
		if r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Site") != "cross-site" {
			verify = query.Get("verify_release")
		}
		w.loadExports(r.Context(), verify)
		if r.Context().Err() != nil {
			return
		}
	}
	if w.view == "readiness" && w.project != nil && r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Site") != "cross-site" {
		if mode := query.Get("check"); mode == "files" || mode == "hashes" {
			w.files = w.checkFiles(r.Context(), mode == "hashes")
		} else if mode == "options" && (w.inspection() || w.labMode()) {
			w.options = w.findFootage(r.Context())
		}
		if r.Context().Err() != nil {
			return
		}
	}
	if index.overview != nil {
		w.overview = index.overview
		w.countGenerationJobs()
		if query.Get("sizes") == "1" {
			w.space = estimateWorkspace(r.Context(), h.store, w.overview)
			if r.Context().Err() != nil {
				return
			}
		}
	} else if w.view == "readiness" && w.project != nil {
		w.readGenerationActivity()
	} else if !w.inspection() {
		h.loadPageFeatures(&w)
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.WriteHeader(status)
	fmt.Fprint(rw, gosx.RenderHTML(editorDocument(runtime, w, r, status)))
}

func (w workspacePage) render() gosx.Node {
	nav := []any{}
	var names map[string]projectLabel
	finder := gosx.Fragment()
	if w.inspection() || w.labMode() {
		names = projectNames(w.projects)
		if w.view != "overview" && len(w.projects) >= 6 {
			finder = projectFinder(false)
		}
		class := "project-link"
		if w.view == "overview" {
			class += " active"
		}
		nav = append(nav, link("All projects · Overview", "/?view=overview", class))
	}
	for _, p := range w.projects {
		class := "project-link"
		if w.view != "overview" && shotText(p, "id") == shotText(w.project, "id") {
			class += " active"
		}
		view := "board"
		if w.view == "planning" {
			view = "planning"
		}
		name := projectLabel{title: shotText(p, "title")}
		if names != nil {
			name = names[shotText(p, "id")]
		}
		nav = append(nav, name.link(pageURL(shotText(p, "id"), view, "", ""), class))
	}
	side := []any{link("▤  STORYBOARD DESK", "/", "brand"), cls("p", "eyebrow", txt("YOUR PROJECTS")), finder, el("nav", attrs("aria-label", "Projects"), fragment(nav...))}
	saveStatus := "Saved locally"
	if w.inspection() {
		saveStatus = "Read only"
		side = append(side, link("Scouting library", w.href("scouting", shotText(w.shot, "id")), "project-link"), cls("p", "local-status", txt("Read-only inspection")))
	} else {
		status := "● Saved on your computer"
		if w.labMode() {
			status = "● Temporary lab workspace"
		}
		side = append(side, link("＋ New project", "#new-project", "button secondary"), link("Scouting library", w.href("scouting", shotText(w.shot, "id")), "project-link"), cls("p", "local-status", txt(status)))
	}
	sidebar := cls("aside", "sidebar", side...)
	if w.submission.Submitted() && !downloadForm(w.submission.Name) {
		saveStatus = "Unsaved changes"
	}
	title := shotText(w.project, "title")
	if w.overview != nil {
		title = "All projects"
	}
	main := []any{cls("header", "topbar", txt("WORKBENCH / "+title), cls("span", "fine", attrs("id", "download-status", "role", "status")), cls("span", "status", attrs("id", "save-status"), txt(saveStatus)))}
	if !w.labMode() && !w.inspection() {
		main = []any{w.workbenchTopbar(saveStatus), w.workbenchShortcutsDrawer()}
	}
	if w.labMode() {
		note := "Temporary workspace · provider requests disabled"
		banner := []any{el("strong", txt("Storyboard Lab"))}
		if w.hasTrial() {
			note += " · " + w.store.labNote
			banner = append(banner, txt(note), link("Review trial changes", w.href("trial", "")+"#trial", "ready-link"))
		} else {
			banner = append(banner, txt(note))
		}
		if w.project != nil && w.overview == nil {
			banner = append(banner, w.keepProjectForm())
		}
		main = append(main, cls("div", "lab-notice", banner...))
		if w.sampleBoard() && w.view == "board" && !w.submission.Submitted() {
			main = append(main, w.sampleShortcuts())
		}
	}
	if len(w.projectIssues) > 0 {
		issues := []any{el("summary", txt(fmt.Sprintf("Unavailable projects (%d)", len(w.projectIssues)))), el("p", txt("These items could not be opened. Check the original folder or restore a verified copy to a separate location."))}
		for _, issue := range w.projectIssues {
			issues = append(issues, el("p", txt(issue)))
		}
		main = append(main, cls("details", "error", issues...))
	}
	if len(w.submission.Result.Data) > 0 {
		var impact changeImpact
		if json.Unmarshal(w.submission.Result.Data, &impact) == nil {
			main = append(main, impact.panel(w))
		}
	}
	if w.canReviewShot() || w.canReviewProject() {
		main = append(main, cls("div", "error", attrs("id", "revision-alert", "role", "alert"), txt("The board changed before this brief could be saved. "), link("Review your draft", "#review-brief", "ready-link")))
	} else if w.view == "handoff" && w.canReviewDraft("/plan") {
		main = append(main, cls("div", "error", attrs("role", "alert"), txt("The board changed. Your plan is still in the form. "), link("Compare against the latest save", "#refine-plan", "ready-link")))
	} else if w.message != "" {
		message := w.message
		if w.submission.Submitted() {
			message += ". Your submitted values remain below."
		}
		main = append(main, cls("div", "error", attrs("role", "alert"), txt(message)))
	}
	if w.overview != nil {
		main = append(main, w.projectOverview(names))
	} else if w.view == "scouting" && w.project == nil {
		main = append(main, w.scoutShelf())
	} else if w.inspection() && w.project == nil {
		main = append(main, cls("section", "paper", el("h1", txt("No readable projects found"))))
	} else if w.project == nil {
		if !w.labMode() {
			main = append(main, w.welcomeOnboarding())
		}
		main = append(main, w.songKickoff())
	} else {
		seconds := 0.0
		for _, s := range w.shots {
			seconds += number(s, "duration")
		}
		if w.labMode() || w.inspection() {
			heading := cls("section", "project-heading", cls("p", "eyebrow", txt("FROM AN IDEA TO A SEQUENCE")), el("h1", txt(shotText(w.project, "title"))), el("p", txt(shotText(w.project, "brief"))))
			stats := fmt.Sprintf("%s · %s seconds · %s · revision %d", countLabel(len(w.shots), "shot"), timingNumber(seconds), shotText(w.project, "aspect"), documentRevision(w.project))
			main = append(main, heading)
			if w.view != "planning" {
				bar := []any{el("span", txt(stats))}
				if !w.inspection() {
					export := append(w.controls("/export"), button("Export review package ↓"))
					bar = append(bar, el("form", export...))
				}
				main = append(main, cls("div", "project-bar", bar...))
			}
			tabs := []any{}
			for _, tab := range [][2]string{{"board", "Storyboard"}, {"readiness", "Readiness"}, {"audition", "Song auditions"}, {"planning", "Song planning"}, {"episode", "Episode map"}, {"scene-audio", "Scene audio"}, {"review", "Review sequence"}, {"compare", "Compare cuts"}, {"library", "Media Library"}, {"generate", "Generate"}, {"music", "Music & lyrics"}, {"sections", "Song sections"}, {"direction", "Brief & appearance"}, {"references", "References"}, {"handoff", "Plans & handoffs"}, {"exports", "Exports"}} {
				if tab[0] == "audition" && !w.labMode() {
					continue
				}
				if w.inspection() && !inspectionView(tab[0]) {
					continue
				}
				class := "tab"
				if w.labMode() && tab[0] == "generate" {
					tab[1] = "Generation history"
				}
				if w.view == tab[0] {
					class += " active"
				}
				href := w.href(tab[0], shotText(w.shot, "id"))
				if w.view == tab[0] && (w.labMode() || w.inspection()) {
					tabs = append(tabs, el("a", attrs("href", href, "class", class, "aria-current", "page"), txt(tab[1])))
				} else {
					tabs = append(tabs, link(tab[1], href, class))
				}
			}
			if w.labMode() || w.inspection() {
				main = append(main, cls("div", "view-picker", attrs("data-view-picker", ""),
					el("button", attrs("type", "button", "hidden", "", "aria-expanded", "false", "aria-controls", "workspace-views"), txt("All views")),
					cls("span", "eyebrow", txt(fmt.Sprintf("%d project views", len(tabs)))),
					cls("nav", "tabs", attrs("id", "workspace-views", "aria-label", "Workspace views"), fragment(tabs...))))
			} else {
				main = append(main, cls("nav", "tabs", attrs("aria-label", "Workspace views"), fragment(tabs...)))
			}
		} else {
			stats := fmt.Sprintf("%d shots · %.1f seconds · %s · revision %d", len(w.shots), seconds, shotText(w.project, "aspect"), documentRevision(w.project))
			headerStats := stats
			if w.view == "planning" {
				headerStats = ""
			}
			main = append(main, ProjectHeader(ProjectHeaderProps{Eyebrow: "FROM AN IDEA TO A SEQUENCE", Title: shotText(w.project, "title"), Brief: shotText(w.project, "brief"), Stats: headerStats}))
			if w.view != "planning" {
				export := w.controls("/export")
				export = append(export, button("Export review package ↓"))
				main = append(main, el("form", export...), w.liveRoomCard())
			}
			main = append(main, w.studioStageNav())
		}
		switch w.view {
		case "canvas":
			main = append(main, w.canvasBoardView())
		case "sketch":
			main = append(main, w.sketchPad())

		case "cut":
			main = append(main, w.cutView())
		case "order":
			main = append(main, w.orderView())
		case "audition":
			main = append(main, w.auditionView())
		case "trial":
			main = append(main, w.trialView())
		case "readiness":
			main = append(main, w.readiness())
		case "planning":
			main = append(main, w.planningWorkspace())
		case "scouting":
			main = append(main, w.scoutShelf())
		case "exports":
			if w.inspection() {
				main = append(main, w.releaseHistory())
			} else {
				main = append(main, w.releasePanel())
			}
			main = append(main, w.exports())
		case "review":
			if w.comparison != nil {
				main = append(main, link("Compare cuts · "+w.comparison.Title, w.href("compare", ""), "button secondary"))
			}
			main = append(main, w.review())
		case "scene-audio":
			main = append(main, w.sceneAudioView())
		case "compare":
			main = append(main, w.compareCuts())
		case "generate":
			main = append(main, w.generation())
		case "music":
			main = append(main, w.music())
		case "sections":
			main = append(main, w.sections())
		case "library":
			main = append(main, w.mediaLibrary())
		case "direction":
			main = append(main, w.direction())
		case "references":
			main = append(main, w.references())
		case "handoff":
			main = append(main, w.handoffs())
		case "episode":
			main = append(main, w.episode())
		default:
			main = append(main, w.board())
		}
	}
	if !w.inspection() {
		main = append(main, w.createForm())
	}
	main = append(main, cls("footer", "fine", txt("Local project files · Storyboard Desk")))
	if !w.labMode() && !w.inspection() {
		return w.workbenchShell(sidebar, cls("main", "workspace", fragment(main...)))
	}
	return gosx.Fragment(sidebar, cls("main", "workspace", fragment(main...)))
}

func (w workspacePage) createForm() gosx.Node {
	children := []any{w.formAttrs("/create"), webmcpFormAttrs("storyboard_create_project", "Create a new storyboard project with a title, brief, and aspect ratio"), hidden("csrf", w.csrf), hidden("view", "board"), w.field("/create", "Project title", "title", "", "text"), w.field("/create", "Your idea", "brief", "", "textarea"), w.selectField("/create", "Format", "aspect", "9:16", []string{"9:16", "16:9", "1:1"}), w.field("/create", "Music video", "music_video", "false", "checkbox"),
		cls("div", "button-row", button("Create storyboard"), el("button", attrs("type", "submit", "name", "start", "value", "drama", "class", "button secondary"), txt("Start audio-first drama")), el("button", attrs("type", "submit", "name", "start", "value", "planning", "class", "button secondary"), txt("Start song planning"))),
		el("details", el("summary", txt("Start from a template")), jsonFileField("template"), w.field("/create", "Project template JSON", "template", "", "textarea"), el("p", attrs("class", "fine"), txt("A template creates a new project with fresh shot identities and no media or approvals.")))}
	return cls("details", "paper new-project", attrs("id", "new-project"), el("summary", txt("＋ A new story")), el("form", children...))
}

func (w workspacePage) references() gosx.Node {
	if w.inspection() || w.labMode() && !w.referenceFilter.manage && !w.submission.Submitted() {
		return w.referenceGallery()
	}
	refs := list(w.project, "references")
	cards := []any{}
	for i, r := range refs {
		index := strconv.Itoa(i)
		c := w.scoped("index", index)
		edit := c.scoped("operation", "update").form("/reference-note")
		f := append(edit.controls(), hidden("index", index), hidden("operation", "update"),
			edit.field("Title", "title", shotText(r, "title"), "text"), edit.field("Source URL", "url", shotText(r, "url"), "url"),
			edit.field("Notes", "notes", shotText(r, "notes"), "textarea"), button("Save reference note"))
		remove := c.scoped("operation", "remove").controls("/reference-note")
		remove = append(remove, hidden("index", index), hidden("operation", "remove"), button("Remove note"))
		cards = append(cards, cls("article", "paper", attrs("id", "reference-note-"+index), referenceSource(shotText(r, "url"), "button secondary"), el("form", f...), el("form", remove...)))
	}
	raw := w.project["references"]
	if len(raw) == 0 {
		raw = rawValue([]any{})
	}
	children := w.controls("/references")
	children = append(children, el("h2", txt("Reference notes")), el("p", txt("Keep source links, titles and notes together. Attach actual image references above for visual conditioning.")), w.field("/references", "References · JSON array of title, url and notes", "references", string(raw), "textarea"), button("Save reference notes"))
	if !w.labMode() {
		for _, ref := range list(w.project, "visual_references") {
			cards = append(cards, cls("article", "paper", el("img", attrs("src", mediaURL(shotText(w.project, "id"), shotText(ref, "path")), "alt", shotText(ref, "title"), "class", "reference-image")), el("h3", txt(shotText(ref, "title"))), el("p", txt(shotText(ref, "notes")))))
		}
	}
	add := w.scoped("operation", "add").form("/reference-note")
	addFields := append(add.controls(), hidden("operation", "add"), add.field("Title", "title", "", "text"),
		add.field("Source URL", "url", "", "url"), add.field("Notes", "notes", "", "textarea"), button("Add reference note"))
	addDetails := []any{el("summary", txt("Add a reference note")), el("form", addFields...)}
	if add.Rejected != nil {
		addDetails = append(addDetails, attrs("open", "open"))
	}
	top := []any{}
	if w.labMode() {
		top = append(top, link("Back to reference gallery", w.href("references", shotText(w.shot, "id"))+"#references", "ready-link"))
	}
	top = append(top, el("h2", txt("Appearance images")), w.referenceImpact(), w.uploadForm("reference"))
	return el("section", cls("div", "paper", top...), cls("div", "reference-grid", fragment(cards...)), cls("details", "paper", addDetails...), cls("details", "paper", el("summary", txt("Advanced reference JSON")), el("form", children...)))
}

func (w workspacePage) handoffs() gosx.Node {
	children := w.controls("/plan")
	children = append(children, el("h2", txt("Refine the plan")), el("p", txt("Import revisions to existing shots. Shot identities, saved media and selected takes stay with the project.")), link("Download plan JSON ↓", "/download/plan?project="+url.QueryEscape(shotText(w.project, "id")), "button secondary"), jsonFileField("plan"), w.field("/plan", "Revised plan JSON", "plan", "", "textarea"))
	if !w.labMode() {
		children = append(children, button("Apply reviewed plan"))
	}
	if w.canReviewDraft("/plan") {
		rev := w.formScope().Revision
		children = append(children, attrs("id", "refine-plan"), el("p", txt("Check this draft against the newer board. All proposed changes will start unchecked.")),
			el("button", attrs("type", "submit", "class", "button secondary", "formaction", "/preview/plan", "name", "compare_revision", "value", rev), txt("Compare with revision "+rev)))
	} else {
		children = append(children, previewButton("/plan"))
	}
	planForm := el("form", children...)
	if w.labMode() && w.submission.Name == "/plan" && len(w.submission.Result.Data) > 0 {
		planForm = link("Return to plan preview", "#plan-review", "ready-link")
	}
	pack := w.controls("/claude")
	pack = append(pack, w.selectField("/claude", "Review scope", "scope", "shot", []string{"shot", "scene", "episode"}), button("Download images & review brief ZIP"))
	return cls("section", "paper", el("h2", txt("Manual direction review")), copyArea("claude-brief", "Current-shot review brief", w.handoffClaude), copyArea("planning-intake", "Planning intake", w.handoffIntake), el("form", pack...), planForm)
}

var fieldLabels = map[string]string{"scene": "Scene / sequence", "story_status": "Story source", "title": "Shot title", "purpose": "Story purpose", "composition": "Composition & starting pose", "action": "Subject action & timing", "camera": "Camera behavior", "sound": "Sound", "continuity": "Continuity", "feedback": "Feedback for the next take", "transition": "Ending / cut", "dialogue": "Dialogue", "narration": "Narration / voiceover", "audience": "What the audience notices", "jorge": "Character’s interpretation", "anomaly": "Intentional anomaly", "start_state": "Start state", "end_state": "End state", "screen_direction": "Screen direction / eye line", "assets_needed": "Required assets / missing inputs", "reference_notes": "Reference application & source status", "blocking": "Blocking diagram", "local_prompt": "Local drawing prompt", "local_negative_prompt": "Drawing exclusions"}

func (w workspacePage) board() gosx.Node {
	cards := make([]gosx.Node, 0, len(w.shots))
	scenes := []string{""}
	seen := map[string]bool{}
	scope := w.formScope()
	moveControls := (FormView{Scope: scope, Action: "/move"}).sharedControls()
	rejectedMove := w.submission.Submitted() && w.submission.Name == "/move"
	filteredLab := w.labMode() && w.scene != "" && !w.shared
	moveButtons := [2]any{
		el("button", attrs("name", "delta", "value", "-1", "title", "Move earlier"), txt("←")),
		el("button", attrs("name", "delta", "value", "1", "title", "Move later"), txt("→")),
	}
	cardClass, selectedClass := attrs("class", "shot-card"), attrs("class", "shot-card selected", "id", "active-shot")
	cardTop, cardBody, cardFooter := attrs("class", "card-top"), attrs("class", "card-body"), attrs("class", "card-footer")
	eyebrow := attrs("class", "eyebrow")
	const moveFormID = "board-move"
	for i, s := range w.shots {
		scene := shotText(s, "scene")
		if scene != "" && !seen[scene] {
			scenes = append(scenes, scene)
			seen[scene] = true
		}
		if w.scene != "" && scene != w.scene {
			continue
		}
		shotID := shotText(s, "id")
		class := cardClass
		if shotID == scope.ShotID {
			class = selectedClass
		}
		editHref := pageURL(scope.ProjectID, "board", shotID, w.scene)
		artHref := editHref
		if !w.shared {
			artHref = pageURL(scope.ProjectID, "library", shotID, w.scene)
		}
		title := shotText(s, "title")
		if !w.shared {
			editHref += "#shot-editor"
		}
		edit := link("Edit shot ↗", editHref, "button secondary")
		var footer gosx.Node
		if w.inspection() {
			footer = el("div", cardFooter, link("View shot", editHref, "button secondary"))
		} else if filteredLab {
			footer = el("div", cardFooter, link("Move…", w.href("order", shotID)+"#move-shot", "ready-link"), edit)
		} else if rejectedMove {
			// Only the rejected shot's controls carry its submitted revision.
			controls := moveControls
			card := w.scoped("shot", shotID)
			if card.submission.Submitted() {
				card.shot = s
				controls = card.form("/move").sharedControls()
			}
			footer = el("form", controls.forShot(shotID, cardFooter, moveButtons[0], moveButtons[1], edit)...)
		} else {
			footer = el("div", cardFooter,
				el("button", attrs("form", moveFormID, "name", "move", "value", "-1:"+shotID, "title", "Move earlier"), txt("←")),
				el("button", attrs("form", moveFormID, "name", "move", "value", "1:"+shotID, "title", "Move later"), txt("→")), edit)
		}
		var identity gosx.AttrList
		if w.shared {
			identity = attrs("data-shot-id", shotID)
		}
		var cardAttrs gosx.AttrList
		var badges, quick gosx.Node
		if !w.labMode() && !w.inspection() {
			cardAttrs = w.shotCardAttrs(s, i)
			badges = w.shotCardBadges(s)
			quick = w.shotQuickActions(s)
		}
		cards = append(cards, el("article", class, identity, cardAttrs,
			el("div", cardTop, el("span", txt(fmt.Sprintf("SHOT %03d", (i+1)*10))), el("span", txt(sectionSeconds(number(s, "duration"))))),
			w.cardArt(s, scope.ProjectID, artHref, title),
			el("div", cardBody, el("p", eyebrow, txt(scene)), el("h2", txt(title)), el("p", txt(shotText(s, "purpose"))), badges, quick),
			footer))
	}
	filters := []any{attrs("method", "get", "action", "/", "class", "scene-filter"), hidden("project", shotText(w.project, "id")), hidden("view", "board"), w.selectField("", "Scene / sequence", "scene", w.scene, scenes), button("Filter")}
	var moveForm gosx.Node
	if !w.inspection() && !rejectedMove && !filteredLab && len(cards) != 0 {
		fields := []any{attrs("id", moveFormID, "hidden", "hidden")}
		fields = append(fields, moveControls.beforeShot[:]...)
		fields = append(fields, moveControls.afterShot[:]...)
		moveForm = el("form", fields...)
	}
	if w.labMode() || w.inspection() {
		return el("section", attrs("id", "storyboard"), w.boardTools(el("form", filters...), len(cards)), moveForm, cls("div", "board-layout", cls("div", "shot-grid", gosx.Fragment(cards...)), w.shotForm()))
	}
	filterBar := el("form", filters...)
	if len(cards) == 0 && w.scene != "" {
		filterBar = w.boardTools(filterBar, 0)
	}
	return el("section", w.readinessStrip(), filterBar, w.boardFilterBar(), moveForm, cls("div", "board-layout", cls("div", "shot-grid", gosx.Fragment(cards...)), w.shotForm()))
}
