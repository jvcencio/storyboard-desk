package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m31labs.dev/gosx"
)

const scoutIndex = "media/scouting/index.json"

func (s *ProjectStore) scoutRowsLocked() ([]ProjectDocument, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if err := safeProjectPath(s.root, scoutIndex, false); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	b, err := s.root.ReadFile(scoutIndex)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []ProjectDocument
	err = json.Unmarshal(b, &rows)
	return rows, err
}
func (s *ProjectStore) scoutRows() ([]ProjectDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scoutRowsLocked()
}
func sourceFrames(path string) (num, den, frames int, err error) {
	b, err := runMedia(40*time.Second, "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=r_frame_rate,avg_frame_rate,nb_frames,duration", "-of", "json", path)
	if err != nil {
		return 0, 0, 0, err
	}
	var d struct {
		Streams []struct {
			Rate     string `json:"r_frame_rate"`
			Avg      string `json:"avg_frame_rate"`
			Count    string `json:"nb_frames"`
			Duration string
		}
	}
	if json.Unmarshal(b, &d) != nil || len(d.Streams) != 1 {
		return 0, 0, 0, fmt.Errorf("could not read the source frame clock")
	}
	v := d.Streams[0]
	if _, err = fmt.Sscanf(v.Rate, "%d/%d", &num, &den); err != nil || num < 1 || den < 1 || float64(num)/float64(den) > 240 {
		return 0, 0, 0, fmt.Errorf("unsupported source frame clock")
	}
	var avgNum, avgDen int64
	if v.Avg != "" && v.Avg != "0/0" {
		_, err = fmt.Sscanf(v.Avg, "%d/%d", &avgNum, &avgDen)
	}
	if err != nil || avgDen != 0 && avgNum*int64(den) != int64(num)*avgDen {
		return 0, 0, 0, fmt.Errorf("this source has a variable frame rate; import a constant-frame-rate copy to mark exact frames")
	}
	frames, _ = strconv.Atoi(v.Count)
	if frames <= 0 {
		duration, _ := strconv.ParseFloat(v.Duration, 64)
		frames = int(math.Round(duration * float64(num) / float64(den)))
	}
	if frames <= 0 {
		return 0, 0, 0, fmt.Errorf("source frame count unavailable")
	}
	return
}
func (s *ProjectStore) saveScout(v url.Values, filename string, size int64, file io.Reader) error {
	title, source, why := strings.TrimSpace(v.Get("title")), strings.TrimSpace(v.Get("source")), strings.TrimSpace(v.Get("notes"))
	if title == "" || source == "" || why == "" {
		return fmt.Errorf("enter a title, source, and reason to keep this moment")
	}
	for _, value := range []string{title, source, why} {
		if e := validateText(rawValue(value)); e != nil {
			return e
		}
	}
	kind := "clip"
	ext, err := assetExtension(kind, filename)
	if err != nil {
		kind = "keyframe"
		ext, err = assetExtension(kind, filename)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.scoutRowsLocked()
	if err != nil {
		return err
	}
	uid, err := newStorageID()
	if err != nil {
		return err
	}
	rel := "media/scouting/" + uid + ext
	hash, err := copyImportedFile(s.root, rel, file, size)
	if err != nil {
		return err
	}
	row := ProjectDocument{"id": rawValue(uid), "title": rawValue(title), "source": rawValue(source), "notes": rawValue(why), "kind": rawValue(kind), "path": rawValue(rel), "sha256": rawValue(hash), "original_name": rawValue(filepath.Base(filename)), "at": rawValue(stamp())}
	if kind == "clip" {
		n, d, l, e := sourceFrames(filepath.Join(s.path, rel))
		if e != nil {
			s.root.Remove(rel)
			return e
		}
		in, out := 0, l
		if v.Get("in_frame") != "" {
			in, e = strconv.Atoi(v.Get("in_frame"))
			if e != nil {
				in = -1
			}
		}
		if v.Get("out_frame") != "" {
			out, e = strconv.Atoi(v.Get("out_frame"))
			if e != nil {
				out = -1
			}
		}
		if in < 0 || out > l || out <= in {
			s.root.Remove(rel)
			return fmt.Errorf("choose source frames between 0 and %d, with an exclusive end", l)
		}
		row["fps_num"], row["fps_den"], row["in_frame"], row["out_frame"] = rawValue(n), rawValue(d), rawValue(in), rawValue(out)
	}
	for _, r := range rows {
		if shotText(r, "sha256") == hash && shotText(r, "title") == title && shotText(r, "source") == source && shotText(r, "notes") == why && number(r, "in_frame") == number(row, "in_frame") && number(r, "out_frame") == number(row, "out_frame") {
			s.root.Remove(rel)
			return nil
		}
	}
	return atomicStoredBytes(s.root, scoutIndex, rawValue(append(rows, row)))
}
func (s *ProjectStore) openScout(iid string) (ProjectDocument, *os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.scoutRowsLocked()
	if err != nil {
		return nil, nil, err
	}
	for _, a := range rows {
		if shotText(a, "id") == iid && preparedJobID.MatchString(iid) {
			rel := shotText(a, "path")
			if !strings.HasPrefix(rel, "media/scouting/"+iid+".") {
				return nil, nil, fmt.Errorf("invalid scouting source")
			}
			if err = safeProjectPath(s.root, rel, false); err != nil {
				return nil, nil, err
			}
			f, e := s.root.Open(rel)
			return a, f, e
		}
	}
	return nil, nil, ErrNotFound
}
func (s *ProjectStore) promoteScout(id, sid, iid string, rev int) (ProjectDocument, error) {
	row, f, err := s.openScout(iid)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err = verifiedFile(f, shotText(row, "sha256")); err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return s.copyAsset(id, sid, shotText(row, "kind"), shotText(row, "original_name"), st.Size(), f, rev, shotText(row, "title"), shotText(row, "notes"), nil, row)
}

type scoutUse struct{ label, url string }

func indexScoutUses(usage map[string][]scoutUse, p projectSnapshot) {
	for _, shot := range p.shots {
		for _, a := range list(shot, "assets") {
			moment := object(a, "scouted_moment")
			key := shotText(moment, "id")
			if key == "" || shotText(a, "binned_at") != "" {
				continue
			}
			label := shotText(p.document, "title") + " / " + shotText(shot, "title")
			if number(moment, "fps_den") > 0 {
				rate := number(moment, "fps_num") / number(moment, "fps_den")
				label += fmt.Sprintf(" · frames %.0f–%.0f", math.Round(number(a, "in_seconds")*rate), math.Round(rangeEnd(a)*rate))
			}
			usage[key] = append(usage[key], scoutUse{label, pageURL(shotText(p.document, "id"), "library", shotText(shot, "id"), "")})
		}
	}
}
func (w workspacePage) scoutShelf() gosx.Node {
	f := w.form("/upload")
	fields := append(f.controls(), attrs("enctype", "multipart/form-data"), hidden("kind", "scouting"), f.field("Moment", "title", "", "text"), f.field("Source or URL", "source", "", "text"), f.field("Why keep it?", "notes", "", "text"), f.field("First source frame", "in_frame", "0", "number"), f.field("End frame (exclusive, blank for whole clip)", "out_frame", "", "number"), el("label", txt("Clip or reference image"), el("input", attrs("type", "file", "name", "file", "required", "required", "accept", ".mp4,.mov,.webm,.jpg,.jpeg,.png,.webp"))), button("Save found moment"))
	rows := []any{el("h2", txt("Scouting library")), el("p", txt("Keep source footage here before assigning it to a project.")), el("details", el("summary", txt("Save a found moment")), el("form", fields...))}
	rows = append(rows, el("form", attrs("method", "get"), hidden("view", "scouting"), hidden("project", shotText(w.project, "id")), hidden("shot", shotText(w.shot, "id")), el("label", txt("Search titles, sources and notes"), el("input", attrs("type", "search", "name", "q", "value", w.scoutSearch))), button("Search")))
	for _, a := range w.scouts {
		if !strings.Contains(strings.ToLower(shotText(a, "title")+" "+shotText(a, "source")+" "+shotText(a, "notes")), strings.ToLower(w.scoutSearch)) {
			continue
		}
		url := "/scouted-media?id=" + shotText(a, "id")
		info := shotText(a, "source")
		var preview gosx.Node
		if shotText(a, "kind") == "clip" {
			n, d := number(a, "fps_num"), number(a, "fps_den")
			start, end := number(a, "in_frame"), number(a, "out_frame")
			info += fmt.Sprintf(" · frames %.0f–%.0f · %.0f/%.0f fps", start, end, n, d)
			preview = el("video", attrs("controls", "controls", "preload", "none", "src", fmt.Sprintf("%s#t=%.9f,%.9f", url, start*d/n, end*d/n)))
		} else {
			preview = el("img", attrs("src", url, "loading", "lazy", "alt", shotText(a, "title")))
		}
		card := []any{el("h3", txt(shotText(a, "title"))), el("p", txt(info)), el("p", txt(shotText(a, "notes"))), preview}
		if uses := w.scoutUsage[shotText(a, "id")]; len(uses) > 0 {
			label := "Used in 1 shot placement"
			if len(uses) > 1 {
				label = fmt.Sprintf("Used in %d shot placements", len(uses))
			}
			links := []any{el("summary", txt(label))}
			for _, use := range uses {
				links = append(links, el("p", link(use.label, use.url, "")))
			}
			card = append(card, el("details", links...))
		}
		if w.project != nil {
			f := w.controls("/scout-promote")
			f = append(f, hidden("moment", shotText(a, "id")), shotPicker(w.shots, shotText(w.shot, "id")), button("Copy to shot"))
			card = append(card, el("form", f...))
		}
		rows = append(rows, cls("article", "paper", card...))
	}
	return cls("section", "paper", rows...)
}
func shotPicker(shots []ProjectDocument, selected string) gosx.Node {
	opts := []any{attrs("name", "target_shot")}
	for _, s := range shots {
		a := attrs("value", shotText(s, "id"))
		if shotText(s, "id") == selected {
			a = append(a, attrs("selected", "selected")...)
		}
		opts = append(opts, el("option", a, txt(shotText(s, "title"))))
	}
	return el("label", txt("Shot"), el("select", opts...))
}
