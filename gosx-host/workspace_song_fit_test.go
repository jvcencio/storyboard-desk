package main

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jvcencio/storyboard-desk/gosx-host/internal/audition"
)

func TestSongFitReportReadOnly(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	h := &workspaceHandler{store: s, csrf: "token"}
	before := storeHashes(t, s.path)
	id := shotText(p, "id")
	rev := strconv.Itoa(documentRevision(p))
	send := func(status int, file string, extra ...string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		fields := map[string]string{"project": id, "revision": rev, "csrf": "token"}
		for i := 0; i < len(extra); i += 2 {
			fields[extra[i]] = extra[i+1]
		}
		for k, v := range fields {
			if err := m.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		if file != "" {
			part, err := m.CreateFormFile("sheet", "example.csv")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = part.Write([]byte(file)); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "http://127.0.0.1:4444/song-fit", &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		if fields["origin"] != "" {
			r.Header.Set("Origin", fields["origin"])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("got %d want %d %.120s", w.Code, status, w.Body.String())
		}
		return w
	}
	w := send(200, fitExample, "save", "yes")
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Content-Security-Policy") != fitPolicy() || !strings.Contains(w.Body.String(), "4 / 4 on cue") || !strings.Contains(w.Body.String(), "Crossing at Dawn") || strings.Contains(w.Body.String(), s.path) {
		t.Fatal("bad offline report")
	}
	w = send(200, "", "timings", strings.Replace(fitExample, "Late refrain", "<script>evil</script>", 1), "tolerance", "500")
	if !strings.Contains(w.Body.String(), "&lt;script&gt;") || strings.Contains(w.Body.String(), "<script>") || !strings.Contains(w.Body.String(), "±0.500") {
		t.Fatal("unsafe report or wrong tolerance")
	}
	send(403, fitExample, "csrf", "other")
	send(403, fitExample, "origin", "https://invalid.example")
	send(409, fitExample, "revision", "-1")
	send(400, fitExample, "tolerance", "750")
	send(400, fitExample, "timings", fitExample)
	send(400, "bad")
	send(400, "")
	send(400, strings.Repeat("x", audition.MaxSheetBytes+1))
	s.lab = false
	send(404, fitExample)
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("comparison mutated the store")
	}
}

func TestSongFitWrongMaster(t *testing.T) {
	s, e := audition.ReadFit([]byte(fitExample))
	if e != nil {
		t.Fatal(e)
	}
	s.Hash = strings.Repeat("a", 64)
	snap := projectSnapshot{document: ProjectDocument{"soundtrack": rawValue(ProjectDocument{"sha256": rawValue(strings.Repeat("b", 64))})}, shots: []ProjectDocument{{"duration": rawValue(18)}}}
	if _, err := fitHTML(snap, s, 250); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatal("accepted mismatched reference", err)
	}
}
