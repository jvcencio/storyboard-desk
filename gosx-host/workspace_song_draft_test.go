package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCreateSongBoard(t *testing.T) {
	s := testStore(t)
	original := createTestProject(t, s)
	id := shotText(original, "id")
	before := storeHashes(t, s.path)
	h := &workspaceHandler{store: s, csrf: "local"}
	file := fixtureWAV(8)
	sum := fmt.Sprintf("%x", sha256.Sum256(file))
	send := func(code int, opts map[string]string, filename string, data []byte) string {
		t.Helper()
		v := map[string]string{
			"csrf": "local", "duration_ms": "8000", "minimum_ms": "3000", "aspect": "1:1", "sha256": sum, "project": id,
			"markers": `[{"At":0,"Label":"Private line"},{"At":1250,"Label":"Quiet"},{"At":3125,"Label":"Chorus"}]`,
		}
		for k, val := range opts {
			v[k] = val
		}
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		for k, val := range v {
			if e := m.WriteField(k, val); e != nil {
				t.Fatal(e)
			}
		}
		if filename != "" {
			f, e := m.CreateFormFile("recording", filename)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.Write(data); e != nil {
				t.Fatal(e)
			}
		}
		if e := m.Close(); e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "http://127.0.0.1:4444/create-song", &buf)
		r.Header.Set("Content-Type", m.FormDataContentType())
		if v["cancel"] != "" {
			ctx, cancel := context.WithCancel(r.Context())
			cancel()
			r = r.WithContext(ctx)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("got %d, want %d: %.160s", w.Code, code, w.Body.String())
		}
		if code != 303 {
			if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
				t.Fatal("failed attempt changed workspace")
			}
			entries, e := os.ReadDir(s.path)
			if e != nil {
				t.Fatal(e)
			}
			for _, child := range entries {
				if strings.HasPrefix(child.Name(), ".new-") {
					t.Fatal("abandoned stage", child.Name())
				}
			}
			return ""
		}
		loc, e := url.Parse(w.Header().Get("Location"))
		if e != nil || loc.Query().Get("view") != "music" || loc.Fragment != "song-cues" {
			t.Fatal("wrong destination", loc, e)
		}
		return loc.Query().Get("project")
	}
	send(404, nil, "demo.wav", file)
	s.inspect = true
	send(403, nil, "demo.wav", file)
	s.inspect = false
	s.lab = true
	send(403, map[string]string{"csrf": "wrong"}, "demo.wav", file)
	send(400, map[string]string{"example": "/media/" + id + "/media/soundtrack/a.wav"}, "", nil)
	send(400, nil, "x.mp3", file)
	send(400, map[string]string{"markers": `[{"At":8000}]`}, "demo.wav", file)
	send(400, map[string]string{"labels": "true", "markers": `[{"At":0,"Label":"` + strings.Repeat("界", 101) + `"}]`}, "demo.wav", file)
	send(400, map[string]string{"duration_ms": "7999"}, "demo.wav", file)
	send(400, map[string]string{"cancel": "yes"}, "demo.wav", file)
	changed := bytes.Clone(file)
	changed[len(file)-1] ^= 1
	send(400, nil, "demo.wav", changed)
	changed[20] = 3
	send(400, map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(changed))}, "demo.wav", changed)
	next := send(303, nil, "My take.wav", file)
	board, e := s.Load(next)
	if e != nil || next == id || documentRevision(board) != 1 || shotText(board, "aspect") != "1:1" || strings.Contains(string(rawValue(board)), "Private line") {
		t.Fatal("unexpected board", e)
	}
	shots, cues, track := list(board, "shots"), list(board, "music_cues"), object(board, "soundtrack")
	if len(shots) != 2 || number(shots[0], "duration") != 3.125 || len(cues) != 3 || shotText(cues[1], "label") != "Cue 002" || number(cues[1], "seconds") != 1.25 || shotText(cues[1], "track_sha256") != sum || shotText(track, "sha256") != sum || shotText(track, "original_name") != "My take.wav" {
		t.Fatal("wrong shot plan or cue attachment")
	}
	stored, e := os.ReadFile(filepath.Join(s.path, next, shotText(track, "path")))
	if e != nil || !bytes.Equal(stored, file) {
		t.Fatal("different WAV", e)
	}
	second := send(303, map[string]string{"labels": "true"}, "My take.wav", file)
	board, e = s.Load(second)
	if e != nil || second == next || shotText(list(board, "music_cues")[1], "label") != "Quiet" || shotText(list(board, "shots")[1], "title") != "Chorus" {
		t.Fatal("missing opted-in labels", e)
	}
	after := storeHashes(t, s.path)
	for key, hash := range before {
		if after[key] != hash {
			t.Fatal("changed original", key)
		}
	}
}
