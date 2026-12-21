package main

import (
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/prpolicy"
	"github.com/dvhthomas/andon/internal/tracker"
)

// fakePRs is GitHub as pr-check and fails-first --pr see it: one pull
// request, and the statuses set on it.
type fakePRs struct {
	pr       prpolicy.PR
	statuses []string // "state: description"
	checks   []tracker.CheckRun
	posted   []string // comments posted on the pull request
}

func (f *fakePRs) HeadChecks(sha string) ([]tracker.CheckRun, error) { return f.checks, nil }
func (f *fakePRs) Comment(n int, body string) error {
	f.posted = append(f.posted, body)
	return nil
}

func (f *fakePRs) PullRequest(n int) (prpolicy.PR, error) { return f.pr, nil }
func (f *fakePRs) SetStatus(sha, state, description string) error {
	f.statuses = append(f.statuses, state+": "+description)
	return nil
}

func useFakePRs(t *testing.T, f *fakePRs) {
	t.Helper()
	was := openPRs
	openPRs = func(string) prSource { return f }
	t.Cleanup(func() { openPRs = was })
}

// spec: B-PR-02
func TestPRCheckWantsThePersonForTheFactorysRules(t *testing.T) {
	chdir(t, t.TempDir()) // no andon.yaml: --repo and --person say it all
	f := &fakePRs{pr: prpolicy.PR{Number: 40, Head: "abc", PushedAt: "2026-12-21T10:00:00Z",
		Files: []string{"web/app.go", ".github/workflows/ci.yml"}}}
	useFakePRs(t, f)
	args := []string{"--pr", "40", "--repo", "acme/app", "--person", "dvhthomas", "--status"}

	err := cmdPRCheck(args)
	if err == nil || !strings.Contains(err.Error(), ".github/workflows/ci.yml is one of the person's files") {
		t.Fatalf("err = %v", err)
	}
	if len(f.statuses) != 1 || !strings.HasPrefix(f.statuses[0], "failure: ") {
		t.Fatalf("statuses = %v, want one failure", f.statuses)
	}

	f.pr.Comments = []prpolicy.Comment{{Login: "dvhthomas", Body: "/approve", CreatedAt: "2026-12-21T11:00:00Z"}}
	if err := cmdPRCheck(args); err != nil {
		t.Fatalf("refused with the person's approval: %v", err)
	}
	if len(f.statuses) != 2 || !strings.HasPrefix(f.statuses[1], "success: ") {
		t.Fatalf("statuses = %v, want a success after the approval", f.statuses)
	}
}

// spec: B-PR-01
func TestWithAPullRequestOnlyThePersonSkipsFailsFirst(t *testing.T) {
	run := func(t *testing.T, body string, comments ...prpolicy.Comment) error {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo 105\n"})
		useFakePRs(t, &fakePRs{pr: prpolicy.PR{Number: 40, Head: "abc", PushedAt: "2026-12-21T10:00:00Z", Comments: comments}})
		t.Setenv("PR_BODY", body)
		var err error
		captureStdout(t, func() error {
			err = cmdFailsFirst([]string{"--base", "main", "--code", "*.sh", "--pr", "40", "--repo", "acme/app", "--person", "dvhthomas",
				"--prove", `test/*.sh=for f in {files}; do sh "$f" || exit 1; done`})
			return nil
		})
		return err
	}
	t.Run("the author's line alone", func(t *testing.T) {
		err := run(t, "No failing test needed: refactor only")
		if err == nil || !strings.Contains(err.Error(), "/skip fails-first <why>") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("the person's typed skip", func(t *testing.T) {
		if err := run(t, "", prpolicy.Comment{Login: "dvhthomas", Body: "/skip fails-first renames a private helper only", CreatedAt: "2026-12-21T11:00:00Z"}); err != nil {
			t.Fatalf("refused: %v", err)
		}
	})
	t.Run("a skip posted through an app", func(t *testing.T) {
		if err := run(t, "", prpolicy.Comment{Login: "dvhthomas", App: "claude", Body: "/skip fails-first renames a private helper only", CreatedAt: "2026-12-21T11:00:00Z"}); err == nil {
			t.Fatal("a relayed skip was accepted")
		}
	})
}
