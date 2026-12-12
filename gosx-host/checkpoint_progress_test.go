package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func largeTransferFixture(t *testing.T, size int64) (*ProjectStore, string) {
	t.Helper()
	s := testStore(t)
	id := shotText(createTestProject(t, s), "id")
	dir := filepath.Join(s.path, id, "media")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(filepath.Join(dir, "test-clip.mp4"))
	if e != nil {
		t.Fatal(e)
	}
	if e = errors.Join(f.Truncate(size), f.Close()); e != nil {
		t.Fatal(e)
	}
	return s, id
}

type cancelTransferWhen struct {
	stage  string
	cancel context.CancelFunc
}

func (w cancelTransferWhen) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(w.stage)) {
		w.cancel()
	}
	return len(p), nil
}

func interruptTransfer(t *testing.T, stage string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return context.WithValue(ctx, transferOutput{}, cancelTransferWhen{stage, cancel})
}

func TestTransferProgressAndCancellation(t *testing.T) {
	s, id := largeTransferFixture(t, 17<<20)
	before := storeHashes(t, s.path)
	reader, err := openInspection(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	inv, err := inventoryProject(reader, id)
	if err != nil {
		t.Fatal(err)
	}
	trials := t.TempDir()
	for _, stage := range []string{"Copy and check project", "100%"} {
		trial, e := copyTrialContext(interruptTransfer(t, stage), reader, id, trials, io.Discard, "")
		if trial != nil {
			trial.Close()
		}
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("trial %s: %v", stage, e)
		}
		if files, e := os.ReadDir(trials); e != nil || len(files) != 0 {
			t.Fatalf("incomplete trial: %v %v", files, e)
		}
	}
	archives := t.TempDir()
	zipPath := filepath.Join(archives, "saved.zip")
	for _, stage := range []string{"Write checkpoint", "Verify checkpoint", "100%"} {
		if _, e := saveCheckpointContext(interruptTransfer(t, stage), reader, inv, zipPath); !errors.Is(e, context.Canceled) {
			t.Fatalf("%s: %v", stage, e)
		}
		if _, e := os.Stat(zipPath); !os.IsNotExist(e) {
			t.Fatal("incomplete checkpoint", e)
		}
	}
	var output strings.Builder
	report := context.WithValue(context.Background(), transferOutput{}, &output)
	if _, e := saveCheckpointContext(report, reader, inv, zipPath); e != nil {
		t.Fatal(e)
	}
	if strings.Count(output.String(), "100%") != 2 || strings.Contains(output.String(), id) || !strings.Contains(output.String(), "Control-C") {
		t.Fatal(output.String())
	}
	saved := storeHashes(t, archives)
	var reportText bytes.Buffer
	if e := reportWorkspace(interruptTransfer(t, "Check saved workspace"), &reportText, zipPath, s.path); !errors.Is(e, context.Canceled) || reportText.Len() > 0 {
		t.Fatalf("partial report %q, error %v", reportText.String(), e)
	}
	output.Reset()
	if e := reportWorkspace(report, &reportText, zipPath, s.path); e != nil || strings.Count(output.String(), "100%") != 2 || !strings.Contains(reportText.String(), "0 file changes") {
		t.Fatalf("comparison %v: %q, %q", e, output.String(), reportText.String())
	}
	for _, stage := range []string{"Verify checkpoint", "Restore and check files"} {
		dest := filepath.Join(t.TempDir(), "new")
		_, e := checkArchiveContext(interruptTransfer(t, stage), zipPath, dest)
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("%s: %v", stage, e)
		}
		if stage == "Verify checkpoint" {
			if _, e := os.Stat(dest); !os.IsNotExist(e) {
				t.Fatal("premature restore", e)
			}
		} else if !strings.Contains(e.Error(), "incomplete restore") || len(storeHashes(t, dest)) != 0 {
			t.Fatalf("restore: %v", e)
		}
	}
	output.Reset()
	if _, e := checkArchiveContext(report, zipPath, filepath.Join(t.TempDir(), "new")); e != nil {
		t.Fatal(e)
	}
	if strings.Count(output.String(), "100%") != 2 || strings.Contains(output.String(), "34.0 MiB") {
		t.Fatal(output.String())
	}
	if !reflect.DeepEqual(saved, storeHashes(t, archives)) || !reflect.DeepEqual(before, storeHashes(t, s.path)) {
		t.Fatal("source changed")
	}
	output.Reset()
	beginTransfer(report, "tiny", 512).add(512, 1)
	if output.Len() != 0 {
		t.Fatal("unexpected progress for small transfer")
	}
}

func TestStandaloneLabTransferInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sending os.Interrupt to a child is unsupported on Windows")
	}
	binary := labExecutable(t)
	s, id := largeTransferFixture(t, 64<<20)
	tmp := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-lab-project", id, "-data-dir", s.path, "-no-open")
	cmd.Env = append(withoutToolPath(), "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	scan := bufio.NewScanner(out)
	sent := false
	for scan.Scan() {
		if !sent && strings.Contains(scan.Text(), "Copy and check project") {
			if e = cmd.Process.Signal(os.Interrupt); e != nil {
				cancel()
				cmd.Wait()
				t.Fatal(e)
			}
			sent = true
		}
	}
	if e = cmd.Wait(); !sent || e == nil || !strings.Contains(stderr.String(), "context canceled") {
		t.Fatalf("interrupt sent=%t, error=%v, message=%q", sent, e, stderr.String())
	}
	if dirs, e := filepath.Glob(filepath.Join(tmp, "storyboard-lab-*")); e != nil || len(dirs) > 0 {
		t.Fatal("incomplete trial", dirs, e)
	}
	if _, e = s.Load(id); e != nil {
		t.Fatal(e)
	}
}
