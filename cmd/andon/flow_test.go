package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/tracker"
)

// commitMsg commits files with a whole message, bypassing the hooks, so a
// test can give a commit exactly the trailers it wants.
func commitMsg(t *testing.T, msg string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		mustWrite(t, name, body)
	}
	mustGit(t, ".", "add", "-A")
	if _, err := gitOut(".", "commit", "-q", "--no-verify", "-m", msg); err != nil {
		t.Fatal(err)
	}
}

// featureBranch makes branch name off main: a tester's test, then a
// developer's fix the test needs, with the trailers the branch rules ask for
// unless the developer's message is given.
func featureBranch(t *testing.T, name, devMsg string) {
	t.Helper()
	mustGit(t, ".", "switch", "-q", "-c", name, "main")
	commitMsg(t, "test\n\nRole: tester", map[string]string{name + "_test.go": "package x\n"})
	if devMsg == "" {
		devMsg = "fix\n\nSpec: none - a lab change with no new behaviour\nLearned: none - nothing new was learned here\nRole: developer"
	}
	commitMsg(t, devMsg, map[string]string{"impl.go": "package x\n\n// fixed by " + name + "\n"})
}

// reviewLab is a repo whose red check passes for any branch that touches
// impl.go, a tracker, and an issue in reviewing on branch name.
func reviewLab(t *testing.T, name, devMsg string) (tracker.Backend, tracker.Issue) {
	t.Helper()
	labRepo(t)
	cfg, _ := os.ReadFile(config.FileName)
	commitAs(t, "person", map[string]string{config.FileName: string(cfg) + "\nred: [\"grep -q fixed impl.go\"]\n"})
	featureBranch(t, name, devMsg)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: name, Type: "feature", Repo: "x", Dir: ".", State: "proposed", Branch: name}
	})
	if err != nil {
		t.Fatal(err)
	}
	putIn(t, s, is.ID, "reviewing")
	return s, is
}

// toMergeReady runs the gate, as the reviewer does (a pass is recorded on
// the issue only while building), and makes the move.
func toMergeReady(t *testing.T, s tracker.Backend, id int) error {
	t.Helper()
	ev := filepath.Join(t.TempDir(), "gate.txt")
	n := strconv.Itoa(id)
	captureStdout(t, func() error { return cmdGate([]string{"--out", ev}) })
	var err error
	captureStdout(t, func() error {
		err = issueMove(s, []string{n, "merge-ready", "--as", "reviewer", "--evidence", ev})
		return nil
	})
	return err
}

// spec: B-BRANCH-05
// spec: B-GRAPH-06
func TestMergeReadyChecksTheBranchAgainstMainAndOtherWork(t *testing.T) {
	t.Run("a branch that keeps the rules and contains main moves", func(t *testing.T) {
		s, is := reviewLab(t, "feat", "")
		if err := toMergeReady(t, s, is.ID); err != nil {
			t.Fatalf("refused: %v", err)
		}
		if got, _ := s.Get(is.ID); got.State != "merge-ready" {
			t.Fatalf("state is %s", got.State)
		}
	})
	t.Run("a branch behind main is sent to rebase", func(t *testing.T) {
		s, is := reviewLab(t, "feat", "")
		mustGit(t, ".", "switch", "-q", "main")
		commitAs(t, "person", map[string]string{"notes.txt": "main moved on\n"})
		mustGit(t, ".", "switch", "-q", "feat")
		err := toMergeReady(t, s, is.ID)
		if err == nil || !strings.Contains(err.Error(), "does not contain the tip of main") {
			t.Fatalf("want a rebase refusal, got %v", err)
		}
	})
	t.Run("a branch that breaks the branch rules stays in review", func(t *testing.T) {
		s, is := reviewLab(t, "feat", "fix\n\nRole: developer")
		err := toMergeReady(t, s, is.ID)
		if err == nil || !strings.Contains(err.Error(), "`andon branch` has") {
			t.Fatalf("want a branch-rules refusal, got %v", err)
		}
		if got, _ := s.Get(is.ID); got.State != "reviewing" {
			t.Fatalf("a refused move changed the state to %s", got.State)
		}
	})
	t.Run("a branch that changes what another waiting branch changes merges second", func(t *testing.T) {
		s, first := reviewLab(t, "first", "")
		if err := toMergeReady(t, s, first.ID); err != nil {
			t.Fatalf("first branch refused: %v", err)
		}
		featureBranch(t, "second", "")
		second, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "second", Type: "feature", Repo: "x", Dir: ".", State: "proposed", Branch: "second"}
		})
		if err != nil {
			t.Fatal(err)
		}
		putIn(t, s, second.ID, "reviewing")
		err = toMergeReady(t, s, second.ID)
		if err == nil || !strings.Contains(err.Error(), "also changes impl.go") || !strings.Contains(err.Error(), "merges first") {
			t.Fatalf("want an overlap refusal naming the shared file, got %v", err)
		}
	})
}

// spec: B-CHECK-04
// spec: B-CTX-01
// spec: B-AUDIT-02
func TestTheRepoCommandsReportOnARealRepo(t *testing.T) {
	labRepo(t)
	adoptHere(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	mustWrite(t, "SPEC.md", "# x\n## Behaviours\n### B-RUN-01 Runs\n### B-NEW-01 Not yet proven\n")
	mustWrite(t, "impl_test.go", "package x\n\n// spec: B-RUN-01\n")

	if out := captureStdout(t, func() error { return run([]string{"check"}) }); out != "check: ok\n" {
		t.Errorf("check on a healthy repo printed %q", out)
	}
	spec := captureStdout(t, func() error { return run([]string{"spec"}) })
	for _, want := range []string{"proven    B-RUN-01", "impl_test.go", "UNPROVEN  B-NEW-01", "1 of 2 proven"} {
		if !strings.Contains(spec, want) {
			t.Errorf("spec output lacks %q:\n%s", want, spec)
		}
	}
	if ctx := captureStdout(t, func() error { return run([]string{"context", "impl.go"}) }); !strings.Contains(ctx, "AGENTS.md") {
		t.Errorf("context for a path does not start from AGENTS.md:\n%s", ctx)
	}
	if out := captureStdout(t, func() error { return run([]string{"audit"}) }); out != "audit: ok\n" {
		t.Errorf("audit of a clean history printed %q", out)
	}
	commitAs(t, "", map[string]string{"impl.go": "package x\n\n// unsigned\n"})
	var err error
	out := captureStdout(t, func() error { err = run([]string{"audit"}); return nil })
	if err == nil || !strings.Contains(out, "no Role: trailer") {
		t.Errorf("audit passed a commit with no role (err %v):\n%s", err, out)
	}
}

// spec: B-BRANCH-01
// spec: B-BRANCH-02
// spec: B-AUDIT-03
func TestVerifyRunsTheGateOnlyOnABranchThatKeepsTheRules(t *testing.T) {
	labRepo(t)
	adoptHere(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	featureBranch(t, "good", "")
	if out := captureStdout(t, func() error { return run([]string{"verify"}) }); !strings.Contains(out, "gate: pass") {
		t.Fatalf("verify on a good branch did not pass the gate:\n%s", out)
	}
	featureBranch(t, "bad", "fix\n\nRole: developer")
	var err error
	out := captureStdout(t, func() error { err = run([]string{"verify"}); return nil })
	if err == nil {
		t.Fatalf("verify passed a branch with no spec decision or Compound line:\n%s", out)
	}
	for _, want := range []string{"changes code but no spec", "no `Learned:` line"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "gate:") {
		t.Errorf("verify ran the gate although the branch rules failed:\n%s", out)
	}
}

// spec: B-BRANCH-06
func TestRebaseRunsOnAnIssueBranchOnly(t *testing.T) {
	labRepo(t)
	if err := run([]string{"rebase"}); err == nil || !strings.Contains(err.Error(), "rebase runs on an issue's branch") {
		t.Fatalf("rebase on main: want a refusal, got %v", err)
	}
	featureBranch(t, "feat", "")
	mustGit(t, ".", "switch", "-q", "main")
	commitAs(t, "person", map[string]string{"notes.txt": "main moved on\n"})
	mustGit(t, ".", "switch", "-q", "feat")
	out := captureStdout(t, func() error { return run([]string{"rebase"}) })
	if !strings.Contains(out, "rebased onto main") {
		t.Fatalf("rebase printed %q", out)
	}
	if _, err := gitOut(".", "merge-base", "--is-ancestor", "main", "HEAD"); err != nil {
		t.Fatal("after rebase the branch does not contain main")
	}
}

// spec: B-GRAPH-03
func TestIssueListShowsEveryIssueAndReadyShowsWhoseTurn(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	if out := captureStdout(t, func() error { return run([]string{"issue", "ready"}) }); !strings.Contains(out, "nothing is ready") {
		t.Errorf("ready with no issues printed %q", out)
	}
	a := newIssue(t, s, "add the export button")
	b := newIssue(t, s, "fix the crash on save")
	putIn(t, s, b.ID, "approved")

	list := captureStdout(t, func() error { return run([]string{"issue", "list"}) })
	for _, want := range []string{"#" + strconv.Itoa(a.ID) + " [proposed]", "#" + strconv.Itoa(b.ID) + " [approved]"} {
		if !strings.Contains(list, want) {
			t.Errorf("list lacks %q:\n%s", want, list)
		}
	}
	ready := captureStdout(t, func() error { return run([]string{"issue", "ready"}) })
	for _, want := range []string{"pm:", "add the export button", "architect:", "fix the crash on save"} {
		if !strings.Contains(ready, want) {
			t.Errorf("ready lacks %q:\n%s", want, ready)
		}
	}
}

// spec: B-BUG-01
// spec: B-GRAPH-02
func TestEvidenceIsCheckedBeforeAMoveIsMade(t *testing.T) {
	labRepo(t)
	mustWrite(t, "SPEC.md", "# x\n## Behaviours\n### B-RUN-01 Runs\n")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	bug, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "crash on save", Type: "bug", Repo: "x", Dir: ".", State: "reported"}
	})
	if err != nil {
		t.Fatal(err)
	}
	n := strconv.Itoa(bug.ID)
	move := func(args ...string) error {
		var err error
		captureStdout(t, func() error { err = issueMove(s, append([]string{n}, args...)); return nil })
		return err
	}
	if err := move("reproducing", "--as", "tester"); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "empty.txt")
	mustWrite(t, empty, "  \n")
	if err := move("cited", "--as", "tester", "--evidence", empty); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("an empty evidence file: want a refusal, got %v", err)
	}
	failing := filepath.Join(t.TempDir(), "failing.txt")
	mustWrite(t, failing, "--- FAIL: TestSave\n")
	if err := move("cited", "--as", "tester", "--evidence", failing); err != nil {
		t.Fatal(err)
	}

	if err := move("approved", "--as", "pm", "--spec", "B-GONE-01"); err == nil || !strings.Contains(err.Error(), "B-GONE-01 is not in SPEC.md") {
		t.Fatalf("a spec item that does not exist: want a refusal, got %v", err)
	}
	lab, _ := os.Getwd()
	chdir(t, t.TempDir())
	mustGit(t, ".", "init", "-q", "-b", "main")
	mustWrite(t, config.FileName, "name: elsewhere\ngate: [\"true\"]\nimplementation: [\"*.go\"]\ntests: [\"*_test.go\"]\n")
	if err := move("approved", "--as", "pm", "--spec", "B-RUN-01"); err == nil || !strings.Contains(err.Error(), "is for x; this is elsewhere") {
		t.Fatalf("a spec item checked in another repo: want a refusal, got %v", err)
	}
	chdir(t, lab)
	if err := move("approved", "--as", "pm", "--spec", "B-RUN-01"); err != nil {
		t.Fatalf("the spec item the bug breaks was refused: %v", err)
	}
	got, _ := s.Get(bug.ID)
	if last := got.History[len(got.History)-1]; got.State != "approved" || last.EvidenceHash == "" {
		t.Fatalf("the move did not record the spec as evidence: state %s, %+v", got.State, last)
	}
}

// spec: B-BRIEF-01
func TestABriefSendsTheAgentToWhereTheBranchIs(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	lab, _ := os.Getwd()
	mustGit(t, ".", "branch", "feat")
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: lab, State: "proposed", Branch: "feat"}
	})
	if err != nil {
		t.Fatal(err)
	}
	n := strconv.Itoa(is.ID)

	// The branch exists but no checkout has it: the agent must switch to it.
	out := captureStdout(t, func() error { return issueBrief(s, []string{n}) })
	if strings.Contains(out, "already checked out") || !strings.Contains(out, "git switch feat") {
		t.Fatalf("the brief claims a branch is checked out when the checkout is on main:\n%s", out)
	}

	// Checked out in a worktree of its own: the brief points there.
	wt := filepath.Join(t.TempDir(), "feat-wt")
	mustGit(t, ".", "worktree", "add", "-q", wt, "feat")
	wt = resolve(wt)
	out = captureStdout(t, func() error { return issueBrief(s, []string{n}) })
	if !strings.Contains(out, "Work in: "+wt+"\n") || !strings.Contains(out, "already checked out there") {
		t.Fatalf("the brief does not send the agent to the worktree %s:\n%s", wt, out)
	}
}

// spec: B-CHECK-01
func TestADocMayNameWhatTheBuildMakes(t *testing.T) {
	labRepo(t)
	commit(t, map[string]string{
		".gitignore":      "docs/site/\n*.db\n",
		"docs/ops/run.md": "The build writes `docs/site/index.html` and `docs/site/`; the app keeps `docs/app.db`.\n",
	})
	if err := cmdCheck(); err != nil {
		t.Fatalf("a path the repo tells git to ignore was reported missing: %v", err)
	}
	commit(t, map[string]string{"docs/ops/run.md": "The handler is `docs/gone.go`.\n"})
	if err := cmdCheck(); err == nil {
		t.Fatal("a missing file that git does not ignore passed the check")
	}
}

// spec: B-INIT-05
func TestInitProposesTheSettingsAndWritesThemOnlyWithAYes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	mustWrite(t, "Taskfile.yml", "version: '3'\ntasks:\n  check:\n    cmds: [go test ./...]\n")
	mustWrite(t, "go.mod", "module shop\n")
	mustWrite(t, "a.go", "package shop\n")
	mustWrite(t, "a_test.go", "package shop\n")

	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = filepath.Join(dir, "no-terminal")
	var initErr error
	out := captureStdout(t, func() error {
		initErr = cmdInit(nil)
		return nil
	})
	if initErr == nil || !strings.Contains(initErr.Error(), "--yes") {
		t.Errorf("with no one to say yes, init should stop and name --yes; got %v", initErr)
	}
	if _, err := os.Stat("andon.yaml"); err == nil {
		t.Fatal("wrote andon.yaml without a yes")
	}
	for _, want := range []string{"task check", "Taskfile.yml has a check task", "shop"} {
		if !strings.Contains(out, want) {
			t.Errorf("the proposal shown should include %q:\n%s", want, out)
		}
	}

	if err := cmdInit([]string{"--yes", "--red", "go test ./..."}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "shop" || !slices.Equal(cfg.Gate, []string{"task check"}) {
		t.Errorf("proposed settings not written: name %q gate %q", cfg.Name, cfg.Gate)
	}
	if !slices.Equal(cfg.Red, []string{"go test ./..."}) {
		t.Errorf("a flag should replace the proposal: red %q", cfg.Red)
	}
}

// spec: B-INIT-05
func TestInitSaysWhatItCouldNotWorkOut(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	mustWrite(t, "notes.txt", "hi\n")
	err := cmdInit([]string{"--yes"})
	if err == nil || !strings.Contains(err.Error(), "--gate") {
		t.Fatalf("want a refusal naming the flag to give; got %v", err)
	}
}

// spec: B-BRANCH-07
func TestABranchMayNameTheSpecItemItsLessonBecame(t *testing.T) {
	for _, tc := range []struct {
		name, test string
		ok         bool
	}{
		{"proven by a test", "package x\n\n// spec: B-LAB-01\n", true},
		{"not proven", "package x\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labRepo(t)
			mustGit(t, ".", "switch", "-q", "-c", "lesson")
			spec, _ := os.ReadFile("SPEC.md")
			commitMsg(t, "spec\n\nRole: pm", map[string]string{"SPEC.md": string(spec) + "\n### B-LAB-01 A rule a return taught\nThe lab does the thing.\n"})
			commitMsg(t, "test\n\nRole: developer", map[string]string{"lab_test.go": tc.test})
			commitMsg(t, "fix\n\nLearned: B-LAB-01\nRole: developer", map[string]string{"impl.go": "package x\n\n// fixed\n"})
			err := run([]string{"branch"})
			if tc.ok && err != nil {
				t.Fatalf("a proven spec item the branch wrote should be accepted as its lesson: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("a spec item no test proves was accepted as the branch's lesson")
			}
		})
	}
}

// spec: B-INIT-06
func TestAndonRunsOnlyAtTheTopOfAGitRepo(t *testing.T) {
	plain := t.TempDir()
	chdir(t, plain)
	if got, code := say(t, "init", "--yes", "--gate", "true"); code != exitUsage || !strings.Contains(got, "git init") {
		t.Errorf("init outside a git repo: want a refusal saying to run git init, got (exit %d):\n%s", code, got)
	}
	if _, statErr := os.Stat("andon.yaml"); statErr == nil {
		t.Error("init outside a git repo wrote andon.yaml")
	}
	if got, code := say(t, "check"); code != exitUsage || !strings.Contains(got, "git init") {
		t.Errorf("check outside a git repo: want a refusal saying to run git init, got (exit %d):\n%s", code, got)
	}

	top := t.TempDir()
	mustGit(t, top, "init", "-q", "-b", "main")
	sub := filepath.Join(top, "web")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	chdir(t, sub)
	for _, cmd := range [][]string{{"init", "--yes", "--gate", "true"}, {"check"}} {
		err := run(cmd)
		if err == nil || !strings.Contains(err.Error(), "top folder") || !strings.Contains(err.Error(), filepath.Base(top)) {
			t.Errorf("%s in a subfolder: want a refusal naming the repo's top folder, got %v", cmd[0], err)
		}
	}
	if _, statErr := os.Stat("andon.yaml"); statErr == nil {
		t.Error("init in a subfolder wrote andon.yaml there")
	}
	for _, cmd := range []string{"version", "guide"} {
		if err := run([]string{cmd}); err != nil {
			t.Errorf("%s should work anywhere, got %v", cmd, err)
		}
	}
}

// spec: B-TRACK-04
// spec: B-TRACK-05
func TestIssuesAndEvidenceNeedNoSetupAndEveryWorktreeSharesThem(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", "")
	t.Setenv("ANDON_EVIDENCE", "")
	top, _ := os.Getwd()
	common := filepath.Join(top, ".git", "andon")
	where := func() (string, string) {
		t.Helper()
		s, err := store()
		if err != nil {
			t.Fatal(err)
		}
		l, ok := s.(tracker.Local)
		if !ok {
			return fmt.Sprintf("%#v", s), evStore().Dir
		}
		return l.Dir, evStore().Dir
	}
	resolved := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	issues, evidence := where()
	if resolved(issues) != resolved(filepath.Join(common, "issues")) || resolved(filepath.Dir(evidence)) != resolved(common) {
		t.Errorf("with nothing set, want issues and evidence in %s; got %s and %s", common, issues, evidence)
	}
	if err := run([]string{"issue", "list"}); err != nil {
		t.Errorf("issue commands should work with no tracker set: %v", err)
	}

	wt := filepath.Join(t.TempDir(), "task-folder")
	mustGit(t, ".", "worktree", "add", "-q", "-b", "task", wt)
	chdir(t, wt)
	wtIssues, wtEvidence := where()
	if resolved(wtIssues) != resolved(issues) || resolved(filepath.Dir(wtEvidence)) != resolved(filepath.Dir(evidence)) {
		t.Errorf("a worktree should share the clone's issues and evidence: %s and %s, want %s and %s", wtIssues, wtEvidence, issues, evidence)
	}

	chdir(t, top)
	cfg, _ := os.ReadFile("andon.yaml")
	mustWrite(t, "andon.yaml", string(cfg)+"tracker: \"github:lab/app\"\n")
	if s, _ := store(); fmt.Sprintf("%v", s.(tracker.GitHub).Repo) != "lab/app" {
		t.Errorf("andon.yaml's tracker should be used, got %#v", s)
	}
	t.Setenv("ANDON_TRACKER", t.TempDir())
	if _, ok := mustStore(t).(tracker.Local); !ok {
		t.Error("ANDON_TRACKER should override andon.yaml's tracker")
	}
}

func mustStore(t *testing.T) tracker.Backend {
	t.Helper()
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// spec: B-INIT-07
func TestInitInAWorktreeProposesTheReposSettingsNotTheWorktrees(t *testing.T) {
	top := filepath.Join(t.TempDir(), "cmw")
	if err := os.MkdirAll(top, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, top, "init", "-q", "-b", "main")
	mustGit(t, top, "config", "user.email", "lab@example.invalid")
	mustGit(t, top, "config", "user.name", "lab")
	mustGit(t, top, "remote", "add", "origin", "git@github.com:CalcMark/cmw.git")
	mustGit(t, top, "commit", "-q", "--allow-empty", "-m", "first")
	wt := filepath.Join(top, ".claude", "worktrees", "homebrew-postflight-x1")
	mustGit(t, top, "worktree", "add", "-q", "-b", "claude/andon-adopt", wt)
	chdir(t, wt)
	mustWrite(t, "go.mod", "module x\n")
	out := captureStdout(t, func() error { return run([]string{"init", "--yes"}) })
	cfg, _ := os.ReadFile("andon.yaml")
	for _, want := range []string{`name: "cmw"`, `tracker: "github:CalcMark/cmw"`} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("andon.yaml should have %s:\n%s", want, cfg)
		}
	}
	if strings.Contains(string(cfg), "claude/andon-adopt") || strings.Contains(string(cfg), "homebrew") {
		t.Errorf("andon.yaml names the worktree's branch or folder:\n%s", cfg)
	}
	for _, want := range []string{"the repository origin points at", "the repo has a main branch", "origin is github.com/CalcMark/cmw"} {
		if !strings.Contains(out, want) {
			t.Errorf("init should say why: want %q in:\n%s", want, out)
		}
	}
}

// spec: B-INIT-07
func TestInitSaysWhenAWorktreeOverridesItsHooks(t *testing.T) {
	labRepo(t)
	mustGit(t, ".", "config", "extensions.worktreeConfig", "true")
	mustGit(t, ".", "config", "--worktree", "core.hooksPath", "/somewhere/else")
	if err := os.Remove("andon.yaml"); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() error { return run([]string{"init", "--yes", "--gate", "true"}) })
	if !strings.Contains(out, "NOT active here") || !strings.Contains(out, "git config --worktree core.hooksPath .githooks") {
		t.Errorf("init should say the hooks are not active and how to fix it:\n%s", out)
	}
}

// spec: B-TRACK-04
func TestAnEmptyTrackerSaysSoAndWhereItLooked(t *testing.T) {
	labRepo(t)
	dir := t.TempDir()
	t.Setenv("ANDON_TRACKER", dir)
	out := captureStdout(t, func() error { return run([]string{"issue", "list"}) })
	if !strings.Contains(out, "no issues") || !strings.Contains(out, dir) || !strings.Contains(out, "andon issue new") {
		t.Errorf("an empty tracker should say it is empty, where it looked, and how to file one; got %q", out)
	}
}

// spec: B-BRIEF-02
func TestABriefSendsTheAgentToTheWorktreeItWasAskedFrom(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	lab, _ := os.Getwd()
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: lab, State: "proposed"}
	})
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "task-wt")
	mustGit(t, ".", "worktree", "add", "-q", "-b", "claude/task", wt)
	wt = resolve(wt)
	mustGit(t, ".", "config", "extensions.worktreeConfig", "true")
	chdir(t, wt)
	mustGit(t, ".", "config", "--worktree", "core.hooksPath", "/somewhere/else")

	out := captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(is.ID)}) })
	if !strings.Contains(out, "Work in: "+wt+"\n") {
		t.Errorf("asked from a worktree, the brief sends the agent elsewhere (want %s):\n%s", wt, out)
	}
	if !strings.Contains(out, "/somewhere/else") || !strings.Contains(out, "git config --worktree core.hooksPath .githooks") {
		t.Errorf("the brief does not say the git hooks are not active there, or how to fix it:\n%s", out)
	}
	mustGit(t, ".", "config", "--worktree", "core.hooksPath", ".githooks")
	out = captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(is.ID)}) })
	if strings.Contains(out, "core.hooksPath") {
		t.Errorf("the brief warns about hooks that are active:\n%s", out)
	}
}

// spec: B-CLI-02
func TestABranchFindingsHintNamesTheCommand(t *testing.T) {
	labRepo(t)
	got, code := say(t, "branch")
	if code != exitFailed {
		t.Fatalf("exit %d, want %d:\n%s", code, exitFailed, got)
	}
	if !strings.Contains(got, "`andon branch --help`") || strings.Contains(got, "`andon branch (") {
		t.Errorf("the hint should name `andon branch --help`:\n%s", got)
	}
}

// spec: B-BRIEF-03
func TestAPmBriefInterviewsThePersonForTheSpec(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, _ := store()
	is, _ := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "proposed"}
	})
	out := captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(is.ID)}) })
	for _, want := range []string{"You are the pm", "one question at a time", "the answer you propose", "in plain words", "whether to approve it"} {
		if !strings.Contains(out, want) {
			t.Errorf("the pm's brief lacks %q:\n%s", want, out)
		}
	}
}
