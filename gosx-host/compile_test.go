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

func TestGoSXGeneratedShotCard(t *testing.T) {
	generated, err := exec.Command("go", "tool", "gosx", "compile", "components/board.gsx").Output()
	if err != nil {
		t.Fatal(err)
	}
	checked, err := os.ReadFile("board_generated.go")
	if err != nil {
		t.Fatal(err)
	}
	_, checked, ok := bytes.Cut(checked, []byte("\n"))
	if !ok {
		t.Fatal("missing generated notice")
	}
	want, err := format.Source(generated)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := format.Source(checked)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, want) {
		t.Fatal("board_generated.go differs from GoSX compiler output")
	}
}
