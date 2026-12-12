package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"unicode/utf8"

	jsonv2 "github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
)

// Cache only sidebar text. Editing, active project reads, and cross-project
// scouting always use freshly validated data, never cached project contents.
type sidebarEntry struct {
	file    os.FileInfo
	summary ProjectDocument
}

func sidebarSummary(p ProjectDocument) ProjectDocument {
	return ProjectDocument{"id": p["id"], "title": p["title"], "created_at": p["created_at"]}
}

func (s *ProjectStore) loadSidebar(id string) (ProjectDocument, error) {
	dir, err := projectDirectory(s.root, id)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, err := readProjectBytes(dir)
	if err != nil {
		return nil, err
	}
	return decodeSidebar(data, id)
}

// Decode shots directly for inactive boards. Keep the validation performed by
// the normal reader, without copying and then decoding the entire shots array
// a second time. Legacy JSON (including duplicate keys) uses the full reader.
func decodeSidebar(data []byte, id string) (ProjectDocument, error) {
	if len(data) <= maxProjectBytes && utf8.Valid(data) {
		if fields, shots := sidebarRows(data); fields != nil && shots != nil {
			if _, err := validateProjectRows(fields, id, shots); err == nil {
				return sidebarSummary(fields), nil
			}
		}
	}
	p, err := decodeProjectSnapshot(data, id)
	if err != nil {
		return nil, err
	}
	return sidebarSummary(p.document), nil
}

func sidebarRows(data []byte) (ProjectDocument, []ProjectDocument) {
	dec := jsontext.NewDecoder(bytes.NewBuffer(data))
	if tok, e := dec.ReadToken(); e != nil || tok.Kind() != '{' {
		return nil, nil
	}
	fields := ProjectDocument{}
	var shots []ProjectDocument
	for dec.PeekKind() != '}' {
		key, e := dec.ReadToken()
		if e != nil || key.Kind() != '"' {
			return nil, nil
		}
		name := key.String()
		if name == "shots" {
			if jsonv2.UnmarshalDecode(dec, &shots) != nil {
				return nil, nil
			}
			continue
		}
		v, e := dec.ReadValue()
		if e != nil {
			return nil, nil
		}
		fields[name] = bytes.Clone(v)
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, nil
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, nil
	}
	return fields, shots
}

func sameRegularFile(previous, current os.FileInfo) bool {
	return current.Mode().IsRegular() && os.SameFile(previous, current) && previous.Size() == current.Size() && previous.ModTime().Equal(current.ModTime()) && previous.Mode() == current.Mode()
}

type workspaceIndex struct {
	id        string
	usage     map[string][]scoutUse
	next      map[string]sidebarEntry
	selected  projectSnapshot
	issues    []string
	overview  map[string]*projectOverview
	cancelled func() error
}

func (b *workspaceIndex) skip(id string, err error) {
	b.issues = append(b.issues, fmt.Sprintf("%s · %v", id, err))
}

func (b *workspaceIndex) record(p projectSnapshot, info os.FileInfo) {
	d := p.document
	id := shotText(d, "id")
	b.next[id] = sidebarEntry{info, sidebarSummary(d)}
	if b.overview != nil {
		b.overview[id] = summarizeBoard(p)
	}
	if b.usage != nil {
		indexScoutUses(b.usage, p)
	}
	if id == b.id || b.id == "" && (b.selected.document == nil || projectBefore(d, b.selected.document)) {
		b.selected = p
	}
}

func (s *ProjectStore) workspaceProjects(b *workspaceIndex) ([]ProjectDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b.next = map[string]sidebarEntry{}
	projects, err := s.scanProjects(b)
	if err != nil {
		return nil, err
	}
	for b.id == "" && len(projects) > 0 && shotText(projects[0], "id") != shotText(b.selected.document, "id") {
		id := shotText(projects[0], "id")
		selected, e := s.loadSnapshot(id)
		if e == nil {
			b.selected = selected
			break
		}
		delete(b.next, id)
		b.skip(id, e)
		projects = projects[1:]
	}
	if err = s.checkReader(); err != nil {
		return nil, err
	}
	s.sidebar = b.next
	return projects, nil
}

func (w *workspacePage) selectShot(id string) {
	if id != "" {
		for _, shot := range w.shots {
			if shotText(shot, "id") == id {
				w.shot = shot
				return
			}
		}
	}
	for _, shot := range w.shots {
		if w.scene == "" || shotText(shot, "scene") == w.scene {
			w.shot = shot
			return
		}
	}
}

func (h *workspaceHandler) loadPageFeatures(w *workspacePage) {
	if w.project == nil {
		return
	}
	id := shotText(w.project, "id")
	switch w.view {
	case "review", "compare":
		if w.view == "compare" {
			cs, e := h.store.Cloud()
			if e == nil {
				w.cloudState, e = cs.Status(id)
			}
			if e != nil {
				w.cloudError = e.Error()
			}
		}
		comparison, err := h.store.loadCutComparison(id)
		if err != nil {
			w.message = err.Error()
		} else {
			w.comparison = comparison
		}
	case "planning":
		service, err := h.store.Planning()
		if err == nil {
			var p ProjectDocument
			p, w.planning, err = service.preview(id)
			if err == nil {
				w.project = p
			}
			w.planningVerified = service.providers[w.backend.Name].verified.Load()
			w.planningError = service.saveError(id)
		}
		if err == nil {
			w.planningToken, err = newStorageID()
		}
		if err != nil {
			w.planningError = err.Error()
		}
	case "generate", "scene-audio":
		if w.view == "generate" && w.labMode() {
			jobs := w.savedGenerationReceipts()
			sort.SliceStable(jobs, func(i, j int) bool { return shotText(jobs[i], "created_at") > shotText(jobs[j], "created_at") })
			w.cloudState = ProjectDocument{"jobs": rawValue(jobs)}
			return
		}
		cloud, err := h.store.Cloud()
		if err != nil {
			w.cloudError = err.Error()
			return
		}
		w.cloudState, err = cloud.Status(id)
		if err != nil {
			w.cloudError = err.Error()
			return
		}
		if w.quoteID != "" && preparedJobID.MatchString(w.quoteID) {
			w.quote, err = h.store.auxJSON("", "cloud/quotes/"+w.quoteID+".json", nil)
			if err != nil {
				w.cloudError = err.Error()
			} else if w.quote != nil && (shotText(w.quote, "project_id") != id || voiceModel(shotText(w.quote, "model")) != (w.view == "scene-audio")) {
				w.quote = nil
				w.cloudError = "Prepared request belongs to another project"
			}
		}
		if w.view == "scene-audio" && w.quote != nil && w.shot != nil && shotText(w.quote, "scene") == shotText(w.shot, "scene") {
			w.voiceQuotes = []ProjectDocument{w.quote}
			if peer := shotText(w.quote, "paired_quote"); preparedJobID.MatchString(peer) {
				other, err := h.store.auxJSON("", "cloud/quotes/"+peer+".json", nil)
				if err != nil || other == nil || shotText(other, "project_id") != id || shotText(other, "paired_quote") != w.quoteID || shotText(other, "scene") != shotText(w.shot, "scene") {
					w.cloudError = "The paired estimate could not be loaded. Price the reads again."
				} else if shotText(w.quote, "model") == falVoiceChange {
					w.voiceQuotes = append(w.voiceQuotes, other)
				} else {
					w.voiceQuotes = []ProjectDocument{other, w.quote}
				}
			}
		}
	case "library":
		if w.labMode() {
			return
		}
		d, err := h.store.Drawing(id)
		if err != nil {
			w.drawError = err.Error()
		} else {
			w.drawJobs = d.Status(id)
		}
	case "handoff":
		text, err := claudeHandoff(w.project, w.scene, shotText(w.shot, "id"), cacheAttachments(h.store.cachedReferences(w.project))...)
		if err != nil {
			w.handoffClaude = fmt.Sprint(err)
		} else {
			w.handoffClaude = text
		}
		w.handoffIntake = planningHandoff(w.project, w.scene, shotText(w.shot, "id"))
	}
}
