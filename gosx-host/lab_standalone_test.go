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
	"runtime"
	"strings"
	"testing"
	"time"
)

func labExecutable(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("STORYBOARD_TEST_LAB_EXECUTABLE"); path != "" {
		abs, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		return abs
	}
	if os.Getenv("STORYBOARD_TEST_EXECUTABLE") != "" {
		t.Skip("testing a regular app package without a lab executable")
	}
	name := "storyboard-lab"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-X main.labBuild=1", "-o", path, ".")
	cmd.Env = childEnvironment()
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("build standalone lab: %v %s", e, out)
	}
	return path
}

func TestStandaloneLabAndInspection(t *testing.T) {
	binary := labExecutable(t)
	root, id := legacyFixtureCopy(t)
	s, e := OpenProjectStore(root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Load(id)
	if e != nil {
		t.Fatal(e)
	}
	before := storeHashes(t, root)
	tmp := t.TempDir()
	env := append(withoutToolPath(), "STORYBOARD_DATA_DIR="+root, "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp, "STORYBOARD_MEDIA_BACKEND=invalid")
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = env
		out, e := cmd.CombinedOutput()
		return string(out), e
	}
	browse := func(label, want string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append(args, "-no-open")...)
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { cancel(); _ = cmd.Wait() }()
		scanner := bufio.NewScanner(stdout)
		var target string
		for scanner.Scan() {
			if address, ok := strings.CutPrefix(scanner.Text(), label+": "); ok {
				target = address
				break
			}
		}
		if _, e := validateURL(target); e != nil {
			t.Fatalf("startup failed: %s %v", label, e)
		}
		client := http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 5 * time.Second}
		r, e := client.Get(target + "?view=readiness&check=files")
		if e != nil {
			t.Fatal(e)
		}
		body, e := io.ReadAll(r.Body)
		r.Body.Close()
		if e != nil || r.StatusCode != 200 || !bytes.Contains(body, []byte(want)) || !bytes.Contains(body, []byte("Production readiness")) {
			t.Fatalf("wrong workspace %s: %v %d %.120s", label, e, r.StatusCode, body)
		}
		if label == "Read-only inspection" && bytes.Contains(body, []byte(`method="post"`)) {
			t.Fatal("inspector showed edit controls")
		}
		if label == "Storyboard Lab" && !bytes.Contains(body, []byte("Temporary workspace")) {
			t.Fatal("missing isolation notice")
		}
	}
	t.Run("verify_release", func(t *testing.T) {
		releaseStore := testStore(t)
		project, rel := releaseFixture(t, releaseStore)
		release := filepath.Join(releaseStore.path, shotText(project, "id"), rel)
		damaged := filepath.Join(tmp, "changed.zip")
		changedRelease(t, release, damaged)
		if out, err := run("-verify-release", release); err != nil || !strings.Contains(out, "4 files matched") {
			t.Fatalf("release %v %s", err, out)
		}
		if out, err := run("-verify-release", damaged); err == nil || !strings.Contains(out, "Captions fingerprint changed") {
			t.Fatalf("damaged release %v %s", err, out)
		}
		if _, err := run("-verify-release", release, "-data-dir", root); err == nil {
			t.Fatal("mixed release verification with workspace open")
		}
	})
	browse("Storyboard Lab", "Crossing at Dawn")
	browse("Read-only inspection", shotText(p, "title"), "-inspect", "-data-dir", root)
	browse("Storyboard Lab", "Independent copy from revision", "-lab-project", id, "-data-dir", root)
	browse("Storyboard Lab", "0 files recovered in this trial", "-lab-project", id, "-data-dir", root, "-recover-media", ":local")
	for _, args := range [][]string{{"-recover-media", ":local"}, {"-lab-project", id, "-data-dir", root, "-recover-media", ""}, {"-recover-media", ":local", "-inspect", "-data-dir", root}} {
		if _, e = run(args...); e == nil {
			t.Fatal("recovery was not restricted to project trials")
		}
	}
	for _, args := range [][]string{{"-lab-project", id}, {"-lab-project", "../invalid", "-data-dir", root}, {"-lab-project", id, "-data-dir", root, "-lab"}, {"-lab-project", id, "-data-dir", root, "-checkpoint", filepath.Join(tmp, "invalid.zip")}} {
		if _, err := run(args...); err == nil {
			t.Fatal("accepted invalid project copy command")
		}
	}
	if _, e = run("-data-dir", root, "-no-open"); e == nil {
		t.Fatal("lab build allowed an arbitrary data folder")
	}
	archive := filepath.Join(tmp, "copy.zip")
	single := filepath.Join(tmp, "single.zip")
	if _, e = run("-checkpoint-project", id, "-checkpoint", single); e == nil {
		t.Fatal("accepted implicit workspace")
	}
	if _, e = run("-checkpoint-project", id, "-data-dir", root, "-checkpoint", single, "-lab"); e == nil {
		t.Fatal("accepted mixed arguments")
	}
	if out, e := run("-checkpoint-project", id, "-data-dir", root, "-checkpoint", single); e != nil || !strings.Contains(out, "Verified project checkpoint") {
		t.Fatal(e, out)
	}
	if out, e := run("-verify-checkpoint", single); e != nil || !strings.Contains(out, "One project only") {
		t.Fatal(e, out)
	}
	if out, e := run("-compare-workspace", single, "-data-dir", root); e != nil || !strings.Contains(out, "0 file changes") {
		t.Fatal(e, out)
	}
	browse("Storyboard Lab", shotText(p, "title"), "-lab-checkpoint", single)
	if _, e = run("-data-dir", root, "-checkpoint", archive); e == nil {
		t.Fatal("checkpoint bypassed writer")
	}
	if !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("active test project changed")
	}
	s.Close()
	if out, e := run("-data-dir", root, "-checkpoint", archive); e != nil {
		t.Fatalf("create: %v %s", e, out)
	}
	if out, e := run("-verify-checkpoint", archive); e != nil || !strings.Contains(out, "Verified checkpoint") {
		t.Fatalf("verify: %v %s", e, out)
	}
	if out, e := run("-compare-checkpoints", archive, archive); e != nil || !strings.Contains(out, "0 file changes") {
		t.Fatalf("compare: %v %s", e, out)
	}
	if out, e := run("-compare-workspace", archive, "-data-dir", root); e != nil || !strings.Contains(out, "0 file changes") {
		t.Fatalf("inspect comparison: %v %s", e, out)
	}
	if _, e := run("-compare-workspace", archive); e == nil {
		t.Fatal("compared a default workspace")
	}
	browse("Storyboard Lab", shotText(p, "title"), "-lab-checkpoint", archive)
	browse("Storyboard Lab", "0 files recovered in this trial", "-lab-project", id, "-data-dir", root, "-recover-media", archive)
	dest := filepath.Join(tmp, "restored")
	if out, e := run("-restore-checkpoint", archive, "-data-dir", dest); e != nil {
		t.Fatalf("restore: %v %s", e, out)
	}
	if !reflect.DeepEqual(before, storeHashes(t, dest)) || !reflect.DeepEqual(before, storeHashes(t, root)) {
		t.Fatal("standalone round trip changed project bytes")
	}
}
