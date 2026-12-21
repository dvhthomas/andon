package main

import (
	"io"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/tracker"
)

func failed(names ...string) []tracker.CheckRun {
	var out []tracker.CheckRun
	for _, n := range names {
		out = append(out, tracker.CheckRun{Name: n, Status: "completed", Conclusion: "failure"})
	}
	return out
}

func rework(t *testing.T, f *fakePRs) (string, error) {
	t.Helper()
	chdir(t, t.TempDir())
	useFakePRs(t, f)
	var err error
	out := captureStdout(t, func() error {
		err = cmdRework([]string{"--pr", "40", "--repo", "acme/app", "--person", "dvhthomas"})
		return nil
	})
	return out, err
}

// spec: B-REWORK-01
func TestARedPullRequestGoesBackToAnAgent(t *testing.T) {
	t.Run("green does nothing", func(t *testing.T) {
		f := &fakePRs{checks: []tracker.CheckRun{{Name: "test", Status: "completed", Conclusion: "success"}}}
		out, err := rework(t, f)
		if err != nil || len(f.posted) != 0 || !strings.Contains(out, "nothing to rework") {
			t.Fatalf("err=%v posted=%v out=%q", err, f.posted, out)
		}
	})
	t.Run("the first red comments and prints the instructions", func(t *testing.T) {
		f := &fakePRs{checks: failed("test", "e2e")}
		out, err := rework(t, f)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.posted) != 1 || !strings.Contains(f.posted[0], "andon: checks failed: test, e2e. Sending it back to an agent (try 1 of 3).") {
			t.Fatalf("posted = %q", f.posted)
		}
		for _, want := range []string{"#40", "test, e2e", "failing test", "flaky", "push"} {
			if !strings.Contains(out, want) {
				t.Errorf("the agent's instructions lack %q:\n%s", want, out)
			}
		}
	})
	t.Run("the third try is the last", func(t *testing.T) {
		f := &fakePRs{checks: failed("test")}
		f.pr.Comments = reworkComments(2)
		if _, err := rework(t, f); err != nil {
			t.Fatal(err)
		}
		if len(f.posted) != 1 || !strings.Contains(f.posted[0], "(try 3 of 3)") {
			t.Fatalf("posted = %q", f.posted)
		}
	})
	t.Run("the fourth red stops and names the person, once", func(t *testing.T) {
		f := &fakePRs{checks: failed("test")}
		f.pr.Comments = reworkComments(3)
		_, err := rework(t, f)
		if code := exitCode(err); code != reworkStopCode {
			t.Fatalf("exit %d (%v), want %d", code, err, reworkStopCode)
		}
		if len(f.posted) != 1 || !strings.Contains(f.posted[0], "@dvhthomas: the checks on this pull request failed 3 times. andon has stopped; it is yours to decide.") {
			t.Fatalf("posted = %q", f.posted)
		}
		f.pr.Comments = append(f.pr.Comments, tracker.PRComment{Body: f.posted[0]})
		f.posted = nil
		if _, err := rework(t, f); exitCode(err) != reworkStopCode || len(f.posted) != 0 {
			t.Fatalf("the stop was announced twice: %q (%v)", f.posted, err)
		}
	})
}

func reworkComments(n int) []tracker.PRComment {
	var out []tracker.PRComment
	for range n {
		out = append(out, tracker.PRComment{Login: "github-actions[bot]", Body: reworkMarker + "\nandon: checks failed: test."})
	}
	return out
}

// spec: B-REWORK-01
func TestTheWatcherSendsRedPullRequestsBack(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	mustWrite(t, ".github/workflows/ci.yml", "name: CI\non:\n  pull_request:\n")
	mustWrite(t, ".github/workflows/deploy.yml", "name: Deploy\non:\n  push:\n    branches: [main]\n")
	secretsSet(t, "", nil)
	captureStdout(t, func() error { return cmdWatch(nil) })
	wf := mustRead(t, watchWorkflow)
	for _, want := range []string{"workflow_run:", `"CI"`, "andon rework --pr", "conclusion == 'failure'"} {
		if !strings.Contains(wf, want) {
			t.Errorf("the workflow lacks %q:\n%s", want, wf)
		}
	}
	if strings.Contains(wf, `"Deploy"`) {
		t.Errorf("a workflow that never runs on pull requests is watched:\n%s", wf)
	}
}

func exitCode(err error) int { return describe(io.Discard, err) }
