package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func gridSample(t testing.TB, w, h int, transparent bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{byte((13*x + y) % 256), byte(255 * y / h), byte(255 * x / w), 255}
			if transparent && x < w/2 {
				c = color.RGBA{}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	var e error
	if transparent {
		e = png.Encode(&b, img)
	} else {
		e = jpeg.Encode(&b, img, &jpeg.Options{Quality: 92})
	}
	if e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestGridPreviewIsolationAndRefresh(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id, sid := shotText(p, "id"), shotText(list(p, "shots")[0], "id")
	data := gridSample(t, 1600, 900, false)
	p, err := s.ImportMedia(id, sid, "keyframe", "source.jpg", int64(len(data)), bytes.NewReader(data), documentRevision(p), "", "")
	if err != nil {
		t.Fatal(err)
	}
	img := list(list(p, "shots")[0], "assets")[0]
	p, err = s.Choose(id, sid, "keyframe", shotText(img, "id"), false, documentRevision(p))
	if err != nil {
		t.Fatal(err)
	}
	before := storeHashes(t, s.path)
	reader, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	h := &workspaceHandler{store: reader}
	rel := shotText(img, "path")
	path := mediaURL(id, rel)
	grid := path + "?preview=grid"
	for _, page := range []string{pageURL(id, "board", sid, ""), pageURL(id, "library", sid, "") + "&layout=sheet"} {
		if !strings.Contains(labPage(t, h, page, 200), grid) {
			t.Fatal("grid did not request a thumbnail")
		}
	}
	if strings.Contains(labPage(t, h, pageURL(id, "library", sid, ""), 200), grid) {
		t.Fatal("take detail should use the original")
	}
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	results := make([]*httptest.ResponseRecorder, 10)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() { results[i] = get(grid) })
	}
	wg.Wait()
	thumb := results[0].Body.Bytes()
	for _, r := range results {
		if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(thumb, r.Body.Bytes()) {
			t.Fatal("inconsistent preview")
		}
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || config.Width != 768 || config.Height != 432 || len(thumb) >= len(data) {
		t.Fatalf("preview %v, %d vs %d bytes: %v", config, len(thumb), len(data), err)
	}
	if len(h.previews.entries) != 1 || h.previews.size != len(thumb) || len(h.previews.pending) != 0 {
		t.Fatal("duplicate cache entry or pending request")
	}
	if !bytes.Equal(get(path).Body.Bytes(), data) || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("preview changed original or wrote to project")
	}
	t.Logf("1600×900 source %d bytes, 768×432 preview %d bytes", len(data), len(thumb))
	// Replace the file even with the original timestamp. A cached entry must
	// never hide its disappearance or a new inode.
	original := filepath.Join(s.path, id, filepath.FromSlash(rel))
	info, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(original, original+".saved"); err != nil {
		t.Fatal(err)
	}
	if get(grid).Code != 404 {
		t.Fatal("served a missing file from cache")
	}
	other := gridSample(t, 900, 1600, false)
	if err = os.WriteFile(original, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(original, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	config, err = jpeg.DecodeConfig(get(grid).Body)
	if err != nil || config.Width != 432 || config.Height != 768 {
		t.Fatal("replacement hidden by stale preview")
	}
	if !bytes.Equal(get(path).Body.Bytes(), other) {
		t.Fatal("original download changed")
	}
}

func TestGridPreviewLimitsAndFallback(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name  string
		data  []byte
		alpha bool
	}{
		{"alpha.png", gridSample(t, 900, 900, true), true},
		{"tiny.jpg", gridSample(t, 48, 80, false), false},
		{"wide.jpg", gridSample(t, 9000, 2, false), false},
		{"bad.png", []byte("bad data"), false},
		{"movie.mp4", gridSample(t, 1024, 800, false), false},
		{"exif.jpg", append(gridSample(t, 800, 1, false), []byte("Exif\x00\x00")...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name)
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			p := makeGridPreview(t.Context(), f, info)
			if tc.alpha {
				img, err := png.Decode(bytes.NewReader(p.data))
				if err != nil || p.mime != "image/png" {
					t.Fatalf("alpha %v", err)
				}
				if _, _, _, a := img.At(10, 15).RGBA(); a != 0 {
					t.Fatal("lost transparency")
				}
			} else if p.data != nil {
				t.Fatal("expected fallback")
			}
			if offset, e := f.Seek(0, 1); e != nil || offset != 0 {
				t.Fatal("fallback would start at wrong offset")
			}
		})
	}
	f, err := os.Open(filepath.Join(root, "tiny.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, _ := f.Stat()
	var c gridPreviews
	for i := range previewMaxEntries + 10 {
		c.get(t.Context(), fmt.Sprint(i), f, info)
	}
	if len(c.entries) != previewMaxEntries || c.size != 0 {
		t.Fatal("cache is unbounded")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	cancel()
	c.get(ctx, "cancel", f, info)
	if len(c.pending) != 0 {
		t.Fatal("leaked cancelled request")
	}
}

func BenchmarkGridPreview(b *testing.B) {
	data := gridSample(b, 3840, 2160, false)
	path := filepath.Join(b.TempDir(), "4k.jpg")
	if e := os.WriteFile(path, data, 0600); e != nil {
		b.Fatal(e)
	}
	f, e := os.Open(path)
	if e != nil {
		b.Fatal(e)
	}
	defer f.Close()
	info, _ := f.Stat()
	var c gridPreviews
	p := c.get(b.Context(), path, f, info)
	if len(p.data) == 0 {
		b.Fatal("missing preview")
	}
	for _, name := range []string{"cold", "cached"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(len(data)), "source-bytes")
			b.ReportMetric(float64(len(p.data)), "preview-bytes")
			for i := 0; i < b.N; i++ {
				if name == "cached" {
					c.get(b.Context(), path, f, info)
				} else {
					makeGridPreview(b.Context(), f, info)
				}
			}
		})
	}
}
