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
)

const scoutIndex = "media/scouting/index.json"

func (s *ProjectStore) scoutRowsLocked() ([]ProjectDocument, error) {
	if err := s.checkReader(); err != nil {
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
	if err = s.check(); err != nil {
		return err
	}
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
			rel, valid := scoutPath(a)
			if !valid {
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
	if shotText(row, "kind") == "clip" && !validScoutFrames(row) {
		return nil, fmt.Errorf("invalid scouting frame range")
	}
	if sourceKey(row).checksum == "" {
		return nil, fmt.Errorf("cannot verify a scouting source without a saved checksum")
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return s.copyAsset(id, sid, shotText(row, "kind"), shotText(row, "original_name"), st.Size(), f, rev, shotText(row, "title"), shotText(row, "notes"), nil, row)
}

func validScoutFrames(row ProjectDocument) bool {
	n, d := number(row, "fps_num"), number(row, "fps_den")
	start, end := number(row, "in_frame"), number(row, "out_frame")
	for _, v := range []float64{n, d, start, end} {
		if v != math.Trunc(v) || v > 1<<53 {
			return false
		}
	}
	return n >= 1 && d >= 1 && n/d <= 240 && start >= 0 && end > start
}

// Each indexed moment owns exactly one local media file.
func scoutPath(row ProjectDocument) (string, bool) {
	id, kind, rel := shotText(row, "id"), shotText(row, "kind"), shotText(row, "path")
	ext, e := assetExtension(kind, rel)
	return rel, e == nil && (kind == "clip" || kind == "keyframe") && preparedJobID.MatchString(id) && rel == "media/scouting/"+id+ext
}
