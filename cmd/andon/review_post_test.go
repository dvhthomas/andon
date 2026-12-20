package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/tracker"
)

// commentLog is a tracker that records the comments andon posts.
type commentLog struct {
	tracker.Backend
	posted []string
}

func (c *commentLog) Comment(issue int, body string) error {
	c.posted = append(c.posted, body)
	return nil
}

// spec: B-SPECQ-03
func TestTheSpecIsPostedWhereThePersonApprovesIt(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.md")
	text := "# Tax\n\n### B-TAX-01 Tax per line\nExample: 2 × 1.05 → 2.10\n"
	if err := os.WriteFile(spec, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	w := tracker.Default()
	log := &commentLog{}

	postForApproval(log, 12, "spec-review", "feat-tax", tracker.Proof{Kind: tracker.FileEv, Ref: spec}, w)
	if len(log.posted) != 1 {
		t.Fatalf("posted %d comments, want 1", len(log.posted))
	}
	got := log.posted[0]
	for _, want := range []string{"### Spec for review", text, "feat-tax", "/approve", "/revise"} {
		if !strings.Contains(got, want) {
			t.Errorf("the comment lacks %q:\n%s", want, got)
		}
	}

	log.posted = nil
	postForApproval(log, 12, "approved", "feat-tax", tracker.Proof{Kind: tracker.FileEv, Ref: spec}, w)
	postForApproval(log, 12, "spec-review", "feat-tax", tracker.Proof{Kind: tracker.ReasonEv, Ref: "no file here"}, w)
	if len(log.posted) != 0 {
		t.Errorf("posted on a move that is not an approval with a file: %q", log.posted)
	}

	long := strings.Repeat("x", maxPostedSpec+10)
	if err := os.WriteFile(spec, []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	postForApproval(log, 12, "spec-review", "feat-tax", tracker.Proof{Kind: tracker.FileEv, Ref: spec}, w)
	if len(log.posted) != 1 || strings.Contains(log.posted[0], long) || !strings.Contains(log.posted[0], "cut at") {
		t.Errorf("a long spec was not cut with a note")
	}
}
