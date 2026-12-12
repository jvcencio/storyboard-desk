package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Run an actual .command from outside its directory, with only system
// folders on PATH. Never launch a browser or invoke the Finder pickers.
func TestStandaloneLabMacLaunch(t *testing.T) {
	binary := labExecutable(t)
	const name = "Start Storyboard Lab.command"
	launcher := filepath.Join(filepath.Dir(binary), "..", "..", name)
	if _, err := os.Stat(launcher); err != nil || os.Getenv("STORYBOARD_TEST_LAB_EXECUTABLE") == "" {
		root := filepath.Join(t.TempDir(), "Storyboard Lab")
		if err := os.MkdirAll(filepath.Join(root, "build", "lab"), 0700); err != nil {
			t.Fatal(err)
		}
		launcher = filepath.Join(root, name)
		data, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(launcher, data, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.Symlink(binary, filepath.Join(root, "build", "lab", "storyboard-lab")); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := legacyFixtureCopy(t)
	before := storeHashes(t, data)
	tmp := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, launcher, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + tmp, "TMPDIR=" + tmp, "STORYBOARD_DATA_DIR=" + data}
		cmd.Dir = tmp
		return cmd
	}
	if out, err := command("-no-open", "-data-dir", data).CombinedOutput(); err == nil || !bytes.Contains(out, []byte("Use Start Storyboard Lab.command")) {
		t.Fatalf("accepted extra arguments: %v %.160s", err, out)
	}
	cmd := command("-no-open")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	scan := bufio.NewScanner(stdout)
	var url string
	for scan.Scan() {
		if addr, ok := strings.CutPrefix(scan.Text(), "Storyboard Lab: "); ok {
			url = addr
			break
		}
	}
	if _, err := validateURL(url); err != nil {
		t.Fatal("missing local address", err)
	}
	client := http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 5 * time.Second}
	r, err := client.Get(url + "?view=audition")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil || r.StatusCode != 200 || !bytes.Contains(body, []byte("Crossing at Dawn")) || !bytes.Contains(body, []byte("Song auditions")) {
		t.Fatal("sample failed to open", err)
	}
	n := bytes.Count(body, []byte(`data-motion="`))
	t.Logf("Sample motion clips with system-only launch path: %d", n)
	if os.Getenv("STORYBOARD_TEST_HOMEBREW_MEDIA") == "1" && n != 2 {
		t.Fatal("Homebrew tools unavailable from launcher")
	}
	if !reflect.DeepEqual(before, storeHashes(t, data)) {
		t.Fatal("launcher changed the configured workspace")
	}
}
