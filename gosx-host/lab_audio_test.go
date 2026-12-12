package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLabDemoAudio(t *testing.T) {
	s := testStore(t)
	h := &workspaceHandler{store: s, csrf: "test"}
	first := "/lab-audio/first-light.wav"
	second := "/lab-audio/river-pulse.wav"
	labPage(t, h, first, 404)
	s.lab = true
	labPage(t, h, first, 404)
	if _, e := seedLab(s, false); e != nil {
		t.Fatal(e)
	}
	labPage(t, h, "/lab-audio/unlisted.wav", 404)
	before := storeHashes(t, s.path)
	for path, seconds := range map[string]float64{first: 18, second: 19.5} {
		data := []byte(labPage(t, h, path, 200))
		file := filepath.Join(t.TempDir(), "score.wav")
		if e := os.WriteFile(file, data, 0600); e != nil {
			t.Fatal(e)
		}
		meta, e := probePCM(file)
		if e != nil || number(meta, "duration_seconds") != seconds {
			t.Fatal(meta, e)
		}
		req := httptest.NewRequest("GET", "http://127.0.0.1:4444"+path, nil)
		req.Header.Set("Range", "bytes=46000-46255")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 206 || rec.Header().Get("Content-Type") != "audio/wav" || !bytes.Equal(rec.Body.Bytes(), data[46000:46256]) {
			t.Fatal("example did not seek correctly")
		}
		sum, peak := 0.0, 0.0
		for i := 44; i < len(data); i += 2 {
			sample := float64(int16(binary.LittleEndian.Uint16(data[i:]))) / 32768
			sum += sample * sample
			peak = max(peak, math.Abs(sample))
		}
		rms := math.Sqrt(2 * sum / float64(len(data)-44))
		t.Logf("%s · %.1f s · peak %.3f · rms %.3f", path, seconds, peak, rms)
		if peak > .95 || rms < .025 || rms > .3 {
			t.Fatal("unexpected audio levels")
		}
	}
	if !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("example audio wrote files")
	}
}
