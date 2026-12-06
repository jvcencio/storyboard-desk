package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestComparisonDecisionBindsCutRangeAndMedia(t *testing.T) {
	s := testStore(t)
	p := createTestProject(t, s)
	id := shotText(p, "id")
	if c, err := s.loadCutComparison(id); err != nil || c != nil {
		t.Fatalf("unprepared project: %v, %v", c, err)
	}
	clip := []byte("test screening")
	c := cutComparison{
		Title: "Test cut", Before: cutVersion{"Old", fmt.Sprintf("%x", sha256.Sum256([]byte("a")))}, After: cutVersion{"New", fmt.Sprintf("%x", sha256.Sum256([]byte("b")))},
		AudioSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("audio"))), PreviewSHA256: fmt.Sprintf("%x", sha256.Sum256(clip)), FPS: 24, StartFrame: 3642, EndFrame: 3816,
	}
	root := filepath.Join(s.path, id)
	if err := os.MkdirAll(filepath.Join(root, comparisonFolder), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(rel string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(comparisonFolder+"passage.json", rawValue(c))
	write(c.previewPath(), clip)
	rev := documentRevision(p)
	saved, err := s.saveComparisonDecision(id, rev, c.basis(), "Request another pass", "Check the settle.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.saveComparisonDecision(id, rev, c.basis(), "Approve revised cut", ""); !errors.Is(err, ErrRevision) {
		t.Fatalf("stale revision: %v", err)
	}
	p, err = s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	d := list(p, "cut_review_history")
	if len(d) != 1 || shotText(d[0], "note") != "Check the settle." || shotText(d[0], "basis") != c.basis() {
		t.Fatal("decision lost its identity or note")
	}
	revised := c
	revised.StartFrame++
	write(comparisonFolder+"passage.json", rawValue(revised))
	if _, err = s.saveComparisonDecision(id, documentRevision(saved), c.basis(), "Approve revised cut", ""); err == nil {
		t.Fatal("accepted another passage's verdict")
	}
	write(revised.previewPath(), []byte("changed clip"))
	if _, err = s.saveComparisonDecision(id, documentRevision(saved), revised.basis(), "Approve revised cut", ""); err == nil {
		t.Fatal("accepted changed media")
	}
	if comparisonTime(3751, 24) != "2:36.292" {
		t.Fatal("wrong crib cue")
	}
}
