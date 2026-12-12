package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLabFilms(t *testing.T) {
	capture := os.Getenv("STORYBOARD_LAB_ART_CAPTURE")
	if capture != "" {
		for _, i := range []int{0, 1, 2, 3, 4, 8} {
			data, e := labArtwork(i)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(filepath.Join(capture, fmt.Sprintf("study-%d.png", i)), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	if _, e := exec.LookPath("ffmpeg"); e != nil && os.Getenv("STORYBOARD_REQUIRE_FFMPEG") != "1" {
		t.Skip("requires FFmpeg")
	}
	for i, movie := range labMovies {
		data, err := movie()
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if capture != "" {
			dir = capture
		}
		path := filepath.Join(dir, fmt.Sprintf("study-%d.mp4", i))
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		meta, err := probeVideo(path)
		if err != nil || number(meta, "duration_seconds") != float64(2+i*2) {
			t.Fatal(meta, err)
		}
		// Check the actual encoded result, independent of any cached project metadata.
		frame := func(timestamp string) []byte {
			b, e := runMedia(10*time.Second, "ffmpeg", "-v", "error", "-ss", timestamp, "-i", path, "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1")
			if e != nil || len(b) != labWidth*labHeight {
				t.Fatal(e, len(b))
			}
			return b
		}
		first, later := frame("0"), frame("1.5")
		changed := 0
		for j, a := range first {
			if absLab(int(a)-int(later[j])) >= 16 {
				changed++
			}
		}
		t.Logf("%d encoded bytes, %.1f%% pixels changed", len(data), 100*float64(changed)/float64(len(first)))
		if bytes.Equal(first, later) || changed < len(first)/20 {
			t.Fatal("timing study lacks visible motion")
		}
	}
}
