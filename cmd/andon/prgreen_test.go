package main

import (
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/tracker"
)

// prStore is a tracker that reports one pull request run.
type prStore struct {
	tracker.Backend
	run tracker.PRRun
}

func (p prStore) PRRun(branch string) (tracker.PRRun, error) { return p.run, nil }

// spec: B-WORKFLOW-05
func TestAMoveWaitsForACleanPullRequestRun(t *testing.T) {
	red := prStore{run: tracker.PRRun{Found: true, Number: 290, Head: "abc", Checks: []tracker.CheckRun{{Name: "test", Status: "completed", Conclusion: "failure"}}}}
	if err := prGreen(red, "feat", "abc"); err == nil || !strings.Contains(err.Error(), "pr-green: failed: test") {
		t.Fatalf("a red run was let through: %v", err)
	}
	green := prStore{run: tracker.PRRun{Found: true, Number: 290, Head: "abc", Checks: []tracker.CheckRun{{Name: "test", Status: "completed", Conclusion: "success"}}}}
	if err := prGreen(green, "feat", "abc"); err != nil {
		t.Fatalf("a green run was refused: %v", err)
	}
	out := captureStdout(t, func() error { return prGreen(commentLog{}.Backend, "feat", "abc") })
	if !strings.Contains(out, "skipped") {
		t.Errorf("a tracker that cannot see pull requests should say the check was skipped; got %q", out)
	}
}

// spec: B-WORKFLOW-05
func TestTheBuiltInWorkflowChecksThePullRequestBeforeMergeReady(t *testing.T) {
	e, err := tracker.Default().Edge("reviewing", "merge-ready")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(e.Checks, " "), tracker.CheckPRGreen) {
		t.Errorf("reviewing → merge-ready checks %v, want pr-green", e.Checks)
	}
}
