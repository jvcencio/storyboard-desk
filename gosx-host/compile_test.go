package main

import (
	"bytes"
	"go/format"
	"os"
	"os/exec"
	"testing"

	"m31labs.dev/gosx/scene/selenabuild"
)

func TestSelenaArtifacts(t *testing.T) {
	if err := selenabuild.Check(".", selenabuild.Options{
		Targets: []string{"wgsl", "gles"},
		Modules: []string{"lighting"},
	}); err != nil {
		t.Fatal(err)
	}
}

func stripGeneratedHeaders(src []byte) []byte {
	for bytes.HasPrefix(src, []byte("// Code generated")) {
		_, rest, ok := bytes.Cut(src, []byte("\n"))
		if !ok {
			return nil
		}
		src = rest
	}
	return bytes.TrimLeft(src, "\n")
}

func TestGoSXGeneratedShotCard(t *testing.T) {
	if out, err := exec.Command("go", "tool", "gosx", "check", "components/board.gsx").CombinedOutput(); err != nil {
		t.Fatalf("gosx check failed: %v\n%s", err, out)
	}
	generated, err := exec.Command("go", "tool", "gosx", "compile", "components/board.gsx").Output()
	if err != nil {
		t.Fatal(err)
	}
	checked, err := os.ReadFile("board_generated.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(checked, []byte("// Code generated")) {
		t.Fatal("missing generated notice")
	}
	want, err := format.Source(stripGeneratedHeaders(generated))
	if err != nil {
		t.Fatal(err)
	}
	actual, err := format.Source(stripGeneratedHeaders(checked))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, want) {
		t.Fatal("board_generated.go differs from GoSX compiler output")
	}
}
