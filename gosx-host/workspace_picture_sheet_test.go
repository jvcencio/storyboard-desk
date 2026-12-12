package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"html"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"m31labs.dev/gosx/desktop"
)

func TestPictureSheetPrivacyAndFilters(t *testing.T) {
	s := testStore(t)
	s.lab = true
	p, e := seedLab(s, false)
	if e != nil {
		t.Fatal(e)
	}
	p = versionFixture(t, s, p)
	id := shotText(p, "id")
	p, e = s.MusicCue(id, documentRevision(p), "Cue on cut", 6, nil, "", false)
	if e != nil {
		t.Fatal(e)
	}
	shot := list(p, "shots")[2]
	p, e = s.UpdateShot(id, shotText(shot, "id"), documentRevision(p), ProjectDocument{"title": rawValue("<script>snow & sun</script>"), "purpose": rawValue("Find the bridge"), "local_prompt": rawValue("Secret treatment")})
	if e != nil {
		t.Fatal(e)
	}
	rev := strconv.Itoa(documentRevision(p))
	reader, e := openInspection(s.path)
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader}
	v := url.Values{"project": {id}, "revision": {rev}, "scene": {"Valley"}}
	export := func(status int) string { t.Helper(); return labPage(t, h, "/download/storyboard?"+v.Encode(), status) }
	before := storeHashes(t, s.path)
	body := export(200)
	for _, word := range []string{"&lt;script&gt;snow &amp; sun&lt;/script&gt;", "030 · Valley", "6.000–9.000 s", "040 · Valley", "2 shots", "data:image/jpeg;base64,"} {
		if !strings.Contains(body, word) {
			t.Errorf("missing %s", word)
		}
	}
	for _, word := range []string{"<script", "First light", "Secret treatment", "Dawn first.wav", "Over the ridge", "Cue on cut", "Find the bridge", "Study 01.png", "/media/", id, "http://", "<a ", "<video", "<audio", "<form", "ZgotmplZ"} {
		if strings.Contains(body, word) {
			t.Errorf("unexpected %s", word)
		}
	}
	_, remainder, _ := strings.Cut(body, "data:image/jpeg;base64,")
	encoded, _, _ := strings.Cut(remainder, "\"")
	raw, e := base64.StdEncoding.DecodeString(html.UnescapeString(encoded))
	if e != nil {
		t.Fatal(e)
	}
	conf, e := jpeg.DecodeConfig(bytes.NewReader(raw))
	if e != nil || conf.Width != 480 || conf.Height != 270 {
		t.Fatal("picture size", conf, e)
	}
	v.Set("purpose", "yes")
	v.Set("cues", "yes")
	body = export(200)
	if !strings.Contains(body, "Find the bridge") || !strings.Contains(body, "6.000 s · Cue on cut") || strings.Contains(body, "Over the ridge") || strings.Contains(body, "4.500 s · Crossing") {
		t.Fatal("scope or cue timing")
	}
	v.Set("show", "starter")
	body = export(200)
	if strings.Count(body, "<article>") != 1 || strings.Contains(body, "030 ·") || !strings.Contains(body, "040 · Valley") {
		t.Fatal("different subset than readiness")
	}
	v.Set("show", "fake")
	export(400)
	v.Del("show")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, e = h.storyboardSheet(ctx, v); e != context.Canceled {
		t.Fatal("cancellation ignored", e)
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("export changed source")
	}
	// Damage the image in the temporary test project, without changing its size.
	a := selectedAsset(shot, "keyframe")
	path := filepath.Join(s.path, id, shotText(a, "path"))
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	data[len(data)-1] ^= 1
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	body = export(200)
	if strings.Count(body, "<img ") != 1 || strings.Count(body, "Preview unavailable") != 1 {
		t.Fatal("changed picture shown")
	}
	v.Set("revision", "1")
	export(409)
}

func TestPictureSheetDownload(t *testing.T) {
	s := testStore(t)
	p := episodeFixture(t, s)
	id := shotText(p, "id")
	v := url.Values{"project": {id}, "revision": {strconv.Itoa(documentRevision(p))}, "kind": {"storyboard"}, "cues": {"yes"}}
	h := &workspaceHandler{store: s}
	path := "/download/storyboard?" + v.Encode()
	labPage(t, h, path, 404)
	s.lab = true
	req := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || !strings.Contains(w.Body.String(), "3.125 s · First refrain") || strings.Contains(w.Body.String(), "Last chord") {
		t.Fatal("unsafe or mistimed download", w.Code)
	}
	out := filepath.Join(t.TempDir(), "board.html")
	h.saveFile = func(o desktop.SaveFileOptions) (string, error) {
		if o.DefaultExt != "html" {
			t.Fatal("wrong extension")
		}
		return out, nil
	}
	if e := h.downloadSaved(httptest.NewRecorder(), req, id, v); e != nil {
		t.Fatal(e)
	}
	got, e := os.ReadFile(out)
	if e != nil || !bytes.Equal(got, w.Body.Bytes()) {
		t.Fatal("different native download", e)
	}
}
