package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/scaffold"
	"github.com/dvhthomas/andon/internal/tracker"
)

// spec: I-PERSON-01
func TestAPersonMoveWithoutATerminalIsRefused(t *testing.T) {
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	old := ttyPath
	ttyPath = "/nonexistent/tty"
	defer func() { ttyPath = old }()
	if _, err := confirmPerson("As the person: move #1?", "dialog"); err == nil || !strings.Contains(err.Error(), "no dialog to show it in and no terminal") {
		t.Fatalf("got %v", err)
	}
}

// spec: I-PERSON-01
func TestActingForThePersonIsExplicitAndRecorded(t *testing.T) {
	t.Setenv("ANDON_ACT_FOR_PERSON", "lab")
	if _, err := confirmPerson("As the person: move #1?", "dialog"); err == nil {
		t.Fatal("a one-word reason was accepted")
	}
	t.Setenv("ANDON_ACT_FOR_PERSON", "a lab run that needs the full flow")
	why, err := confirmPerson("As the person: move #1?", "dialog")
	if err != nil || why == "" {
		t.Fatalf("why=%q err=%v", why, err)
	}
}

// spec: I-LOOP-01
func TestAFailedGateWithNoCaseLinesCountsAsOneFailure(t *testing.T) {
	re := `(?m)^\s+\S+_test\.go:\d+:|^--- FAIL|^FAIL\s`
	if n := countFailures(re, "$ gofmt -l .\nmain.go\n"); n != 1 {
		t.Fatalf("got %d", n)
	}
	out := "--- FAIL: TestX (0.00s)\n    x_test.go:3: a\n    x_test.go:4: b\nFAIL\tpkg 0.1s\n"
	if n := countFailures(re, out); n != 4 {
		t.Fatalf("got %d, want 4 (one header, two cases, one package)", n)
	}
}

// spec: B-GATE-03
func TestTheGateRunsTheRepoCheckFirst(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "lab@example.invalid"}, {"config", "user.name", "lab"}} {
		if _, err := gitOut(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)
	if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, "docs/ops/run.md", "See `docs/missing/file.go`.\n")
	mustGit(t, ".", "add", "-A")
	mustGit(t, ".", "commit", "-q", "--no-verify", "-m", "c")
	err := cmdGate(nil)
	if err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatalf("gate passed a tree whose check fails: %v", err)
	}
}

// labRepo makes a scaffolded repo with gate `true` and chdirs into it.
func labRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "lab@example.invalid"}, {"config", "user.name", "lab"}} {
		if _, err := gitOut(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, dir)
	if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
		t.Fatal(err)
	}
	commit(t, map[string]string{"impl.go": "package x\n"})
}

func commit(t *testing.T, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustGit(t, ".", "add", "-A")
	if _, err := gitOut(".", "commit", "-q", "--no-verify", "-m", "c"); err != nil {
		t.Fatal(err)
	}
}

// spec: B-SEC-01
func TestTheGateRefusesATreeHoldingACredential(t *testing.T) {
	labRepo(t)
	commit(t, map[string]string{"deploy.sh": "export TOKEN=ghp_" + strings.Repeat("x", 36) + "\n"})
	err := cmdGate(nil)
	if err == nil {
		t.Fatal("the gate passed a tree with a GitHub token in it")
	}
}

// spec: B-RED-01
func TestLeavingBuildingNeedsTestsThatFailWithoutTheCode(t *testing.T) {
	// The test is a shell script, not Go: what makes it the test is that the
	// tester committed it, and what makes it red is its exit status.
	const check = "test/fixed.sh"
	for _, tc := range []struct {
		name, red       string
		tester, builder map[string]string
		refusal         string // "" when the move is allowed
	}{
		{"tests that fail on the base", "sh " + check,
			map[string]string{check: "grep -q fixed impl.go\n"},
			map[string]string{"impl.go": "package x\n\n// fixed\n"}, ""},
		{"tests that pass on the base too", "true",
			map[string]string{check: "true\n"},
			map[string]string{"impl.go": "package x\n\n// fixed\n"}, "pass without"},
		{"a tester who also wrote the code", "sh " + check,
			map[string]string{check: "grep -q fixed impl.go\n", "impl.go": "package x\n\n// fixed\n"},
			map[string]string{"impl.go": "package x\n\n// fixed, tidied\n"}, "pass without"},
		{"a developer's failing tests, committed before the code", "sh " + check,
			nil, nil, ""},
		{"a developer's tests committed with the code", "sh " + check,
			nil,
			map[string]string{check: "grep -q fixed impl.go\n", "impl.go": "package x\n\n// fixed\n"}, "commit the failing tests on their own"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labRepo(t)
			cfg, _ := os.ReadFile(config.FileName)
			commit(t, map[string]string{config.FileName: string(cfg) + "\nred: [" + strconv.Quote(tc.red) + "]\n"})
			mustGit(t, ".", "checkout", "-q", "-b", "feat")
			switch {
			case tc.tester != nil:
				commitAs(t, "tester", tc.tester)
				commitAs(t, "developer", tc.builder)
			case tc.builder == nil: // test first, then the code, both by the developer
				commitAs(t, "developer", map[string]string{check: "grep -q fixed impl.go\n"})
				commitAs(t, "developer", map[string]string{"impl.go": "package x\n\n// fixed\n"})
			default:
				commitAs(t, "developer", tc.builder)
			}

			t.Setenv("ANDON_TRACKER", t.TempDir())
			t.Setenv("ANDON_EVIDENCE", t.TempDir())
			s, _ := store()
			is := issueInBuilding(t, s, "feat")
			var err error
			ev := filepath.Join(t.TempDir(), "gate.txt")
			id := strconv.Itoa(is.ID)
			if err := cmdGate([]string{"--out", ev, "--issue", id, "--as", "developer"}); err != nil {
				t.Fatal(err)
			}
			err = issueMove(s, []string{id, "verifying", "--as", "developer", "--evidence", ev})
			if tc.refusal == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if tc.refusal != "" && (err == nil || !strings.Contains(err.Error(), "red check") || !strings.Contains(err.Error(), tc.refusal)) {
				t.Fatalf("want a red-check refusal saying %q, got %v", tc.refusal, err)
			}
			if got, _ := s.Get(is.ID); tc.refusal == "" && got.History[len(got.History)-2].Actor != "andon" {
				t.Errorf("the red proof is not in the history: %+v", got.History)
			}
		})
	}
}

// commitAs commits files with a message carrying the given Role trailer
// ("" for none), bypassing the hooks the way `--no-verify` would. A person
// commit carries the mark the hook adds when the person types yes.
func commitAs(t *testing.T, role string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustGit(t, ".", "add", "-A")
	msg := "change"
	if role != "" {
		msg += "\n\nRole: " + role
	}
	if role == "person" {
		msg += "\n" + branch.ConfirmedTrailer + ": at a terminal"
	}
	if _, err := gitOut(".", "commit", "-q", "--no-verify", "-m", msg); err != nil {
		t.Fatal(err)
	}
}

// adoptHere marks the current commit as the adoption point.
func adoptHere(t *testing.T) {
	t.Helper()
	head, _ := gitOut(".", "rev-parse", "HEAD")
	cfg, _ := os.ReadFile(config.FileName)
	commitAs(t, "person", map[string]string{config.FileName: string(cfg) + "\nadopted_at: \"" + head + "\"\n"})
}

// withDesigner edits andon.yaml as written by init: it adds a designer
// role and a design-review step between verifying and reviewing.
func withDesigner(t *testing.T, settings string) string {
	t.Helper()
	for old, add := range map[string]string{
		"roles:\n":  "roles:\n  designer:\n    instructions: \"andon/roles/designer.md\"\n    write: [\"docs/design/**\"]\n",
		"states:\n": "states:\n    design-review:\n      role: designer\n      means: \"the designer checks what users see\"\n",
		"    - from: verifying\n      to: reviewing\n": "    - from: verifying\n      to: design-review\n",
		"  moves:\n": "  moves:\n    - from: design-review\n      to: reviewing\n      evidence: [\"file\"]\n",
	} {
		if strings.Count(settings, old) != 1 {
			t.Fatalf("andon.yaml from init no longer has exactly one %q", old)
		}
		settings = strings.Replace(settings, old, add, 1)
	}
	return settings
}

// initSettings is the andon.yaml init writes.
func initSettings(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, _, err := scaffold.Init(dir, scaffold.Options{Name: "x", Gate: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// spec: B-AUDIT-02
func TestTheAuditRechecksEveryCommitSinceAdoption(t *testing.T) {
	labRepo(t)
	adoptHere(t)
	t.Setenv("ANDON_TRACKER", "")
	if got := auditFindings(); len(got) != 0 {
		t.Fatalf("a clean history reported %v", got)
	}
	commitAs(t, "developer", map[string]string{"SPEC.md": "# changed by the developer\n"})
	commitAs(t, "", map[string]string{"impl.go": "package x\n\n// unsigned\n"})
	commitAs(t, "developer", map[string]string{"deploy.sh": "export TOKEN=ghp_" + strings.Repeat("x", 36) + "\n"})
	got := strings.Join(auditFindings(), "\n")
	for _, want := range []string{"developer may not write SPEC.md", "no Role: trailer", "deploy.sh", "GitHub token"} {
		if !strings.Contains(got, want) {
			t.Errorf("want a finding containing %q, got:\n%s", want, got)
		}
	}
}

// spec: B-AUDIT-01
func TestTheAuditFindsEvidenceThatIsGone(t *testing.T) {
	labRepo(t)
	adoptHere(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, _ := store()
	_, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "bug", Repo: "x", State: "cited", History: []tracker.Event{
			{From: "reported", To: "reproducing", Actor: "tester", At: time.Now()},
			{From: "reproducing", To: "cited", Actor: "tester", Evidence: "repro.txt", EvidenceHash: strings.Repeat("a", 64), At: time.Now()},
		}}
	})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(auditFindings(), "\n")
	if !strings.Contains(got, "missing from") {
		t.Fatalf("want the missing evidence reported, got:\n%s", got)
	}
}

// spec: B-AUDIT-03
func TestAnAgentCannotMoveAnIssueWhoseHistoryFailsTheAudit(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "the person fixes a tampered issue")
	s, _ := store()
	is, _ := s.Create(func(int) tracker.Issue {
		// Edited by hand: planning, with no history getting it there.
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", State: "planning"}
	})
	id := strconv.Itoa(is.ID)
	err := issueMove(s, []string{id, "building", "--as", "architect", "--reason", "one change in impl.go"})
	if err == nil || !strings.Contains(err.Error(), "audit") {
		t.Fatalf("want an audit refusal, got %v", err)
	}
	if err := issueMove(s, []string{id, "needs-person", "--as", "person", "--reason", "history was edited by hand"}); err != nil {
		t.Fatalf("the person must still be able to pull it: %v", err)
	}
}

// issueInBuilding takes a new feature to building through the real moves, so
// its history is one the audit accepts.
func issueInBuilding(t *testing.T, s tracker.Backend, branchName string) tracker.Issue {
	t.Helper()
	t.Setenv("ANDON_ACT_FOR_PERSON", "lab test approves the spec")
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", State: "proposed", Branch: branchName}
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(t.TempDir(), "spec.md")
	mustWrite(t, spec, "# spec\n")
	id := strconv.Itoa(is.ID)
	for _, mv := range [][]string{
		{"specifying", "--as", "pm"},
		{"spec-review", "--as", "pm", "--evidence", spec},
		{"approved", "--as", "person"},
		{"planning", "--as", "architect"},
		{"building", "--as", "architect", "--reason", "one change in impl.go"},
	} {
		if err := issueMove(s, append([]string{id}, mv...)); err != nil {
			t.Fatalf("move to %s: %v", mv[0], err)
		}
	}
	got, _ := s.Get(is.ID)
	return got
}

// spec: B-GUIDE-01
func TestTheGuideIsPrintedFromTheRulesItDescribes(t *testing.T) {
	var b strings.Builder
	if err := guide(&b, config.Defaults()); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, e := range tracker.Default().Moves {
		if row := e.From + " → " + e.To + " | " + e.Actor; !strings.Contains(out, row) {
			t.Errorf("the guide is missing the edge %q", row)
		}
	}
	for role := range branch.Lanes(config.Defaults()) {
		if !strings.Contains(out, "**"+role+"**") {
			t.Errorf("the guide is missing %s's lane", role)
		}
	}
	for _, want := range []string{
		"andon issue brief", "needs-person", strconv.Itoa(tracker.Default().MaxReturns), strconv.Itoa(tracker.Default().MaxPasses),
		"**The lesson.**", "superseded_by", "Role:", "andon audit",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the guide does not mention %q", want)
		}
	}
	if strings.Contains(out, "{{") {
		t.Errorf("the guide has an unfilled placeholder")
	}
}

// spec: B-INIT-03
func TestAdoptingARepoAsksBeforeChangingItsInstructionFiles(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	mustWrite(t, "AGENTS.md", "# mine\n")
	mustWrite(t, "CLAUDE.md", "# claude rules\n")
	args := []string{"--name", "x", "--gate", "true", "--main", "main", "--tracker", "local"}

	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = filepath.Join(dir, "no-terminal")
	if err := cmdInit(args); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile("AGENTS.md"); string(b) != "# mine\n" {
		t.Fatalf("changed AGENTS.md without a yes: %q", b)
	}
	if b, _ := os.ReadFile("CLAUDE.md"); string(b) != "# claude rules\n" {
		t.Fatalf("changed CLAUDE.md without a yes: %q", b)
	}

	for range 2 {
		if err := cmdInit(append(args, "--yes")); err != nil {
			t.Fatal(err)
		}
	}
	agents, _ := os.ReadFile("AGENTS.md")
	if n := strings.Count(string(agents), "andon issue brief"); n != 1 {
		t.Errorf("AGENTS.md mentions the brief %d times, want once:\n%s", n, agents)
	}
	claude, _ := os.ReadFile("CLAUDE.md")
	if !strings.HasPrefix(string(claude), "@AGENTS.md\n") || strings.Count(string(claude), "@AGENTS.md") != 1 {
		t.Errorf("CLAUDE.md should import AGENTS.md once, first:\n%s", claude)
	}
}

// spec: B-INIT-03
func TestAToolFileThatLinksToAGENTSIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	mustWrite(t, "AGENTS.md", "# mine\n")
	if err := os.Symlink("AGENTS.md", "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat("CLAUDE.md"); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("CLAUDE.md is no longer a link to AGENTS.md")
	}
	agents, _ := os.ReadFile("AGENTS.md")
	// Claude Code already reads AGENTS.md through the link: no import, and
	// the brief line init appended is still there.
	if strings.Contains(string(agents), "@AGENTS.md") || !strings.Contains(string(agents), "andon issue brief") || !strings.HasPrefix(string(agents), "# mine\n") {
		t.Fatalf("AGENTS.md, read through the link, was changed wrongly:\n%s", agents)
	}
}

// spec: B-LANE-02
func TestTheHookReadsTheRoleWhereGitDoes(t *testing.T) {
	labRepo(t)
	mustWrite(t, "impl.go", "package x\n\n// changed\n")
	mustGit(t, ".", "add", "-A")
	msg := filepath.Join(t.TempDir(), "msg")
	mustWrite(t, msg, "change\n\nRole: developer\n\nCo-Authored-By: someone <a@example.invalid>\n")
	if err := run([]string{"hook", "commit-msg", msg}); err == nil || !strings.Contains(err.Error(), "trailer") {
		t.Fatalf("a Role line outside the trailer block was accepted: %v", err)
	}
	mustWrite(t, msg, "change\n\nRole: developer\nCo-Authored-By: someone <a@example.invalid>\n")
	if err := run([]string{"hook", "commit-msg", msg}); err != nil {
		t.Fatalf("a Role trailer was refused: %v", err)
	}
}

// spec: B-INIT-04
func TestInitRecordsTheBranchTheRepoIsOn(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "master")
	chdir(t, dir)
	if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Main != "master" {
		t.Fatalf("main = %q, want master", cfg.Main)
	}
}

// spec: B-BRIEF-01
func TestABriefWithNoBranchSaysSo(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, _ := store()
	is, _ := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "proposed"}
	})
	out := captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(is.ID)}) })
	if !strings.Contains(out, "Branch: none recorded") || !strings.Contains(out, "git switch -c issue-") || !strings.Contains(out, "Never commit to the main branch") {
		t.Fatalf("the brief does not say it has no branch:\n%s", out)
	}
	mustGit(t, ".", "switch", "-q", "-c", "issue-1")
	out = captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(is.ID)}) })
	if !strings.Contains(out, "is on branch issue-1") || strings.Contains(out, "git switch -c") {
		t.Fatalf("on a branch already, the brief still says to create one:\n%s", out)
	}
	putIn(t, s, is.ID, "spec-review")
	err := issueBrief(s, []string{strconv.Itoa(is.ID)})
	if err == nil || !strings.Contains(err.Error(), "andon issue move 1 approved --as person") {
		t.Fatalf("a person's step does not name the person's command: %v", err)
	}
}

func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	r, w, _ := os.Pipe()
	saved := os.Stdout
	os.Stdout = w
	err := fn()
	os.Stdout = saved
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// mustGit runs git in dir and fails the test if it fails.
func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitOut(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// mustWrite writes a file, creating its folder, and fails the test on error.
func mustWrite(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// chdir moves the test into dir and back when it ends.
func chdir(t *testing.T, dir string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(wd); err != nil {
			t.Error(err)
		}
	})
}

// spec: B-VERSION-01
func TestABuildFromSourceSaysDev(t *testing.T) {
	out := captureStdout(t, cmdVersion)
	if strings.TrimSpace(out) != "andon dev" {
		t.Fatalf("got %q", out)
	}
}

// spec: B-TRACK-01
// spec: B-TRACK-05
func TestAndonTrackerPicksTheBackend(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_EVIDENCE", "")
	t.Setenv("ANDON_TRACKER", "github:lab/issues")
	if _, err := store(); err != nil {
		t.Fatalf("a GitHub tracker needs no evidence folder of its own: %v", err)
	}
	if got := filepath.ToSlash(evStore().Dir); !strings.HasSuffix(got, ".git/andon/evidence") {
		t.Errorf("evidence for a GitHub tracker should default to .git/andon/evidence, got %s", got)
	}
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	if gh, ok := s.(tracker.GitHub); !ok || gh.Repo != "lab/issues" {
		t.Fatalf("got %#v", s)
	}
	t.Setenv("ANDON_TRACKER", "github:no-slash")
	if _, err := store(); err == nil {
		t.Fatal("a repo without an owner was accepted")
	}
	dir := t.TempDir()
	t.Setenv("ANDON_TRACKER", dir)
	if s, err := store(); err != nil || s.(tracker.Local).Dir != dir {
		t.Fatalf("a directory: got %#v, %v", s, err)
	}
}

// spec: B-GUIDE-02
func TestTheGuideDrawsEveryState(t *testing.T) {
	var b strings.Builder
	if err := guide(&b, config.Defaults()); err != nil {
		t.Fatal(err)
	}
	text := b.String()
	if !strings.Contains(text, "## Every move and its guards") {
		t.Error("no section on moves and their guards")
	}
	_, rest, ok := strings.Cut(text, "## The flow at a glance")
	if !ok {
		t.Fatal("no flow diagram section")
	}
	section, _, _ := strings.Cut(rest, "\n## ")
	_, drawing, ok := strings.Cut(section, "```text\n")
	drawing, _, closed := strings.Cut(drawing, "```")
	if !ok || !closed {
		t.Fatal("the diagram is not in a text block")
	}
	words := map[string]bool{}
	for w := range strings.FieldsFuncSeq(drawing, func(r rune) bool {
		return r != '-' && (r < 'a' || r > 'z')
	}) {
		words[w] = true
	}
	for _, s := range tracker.Default().StateOrder() {
		if !words[s] {
			t.Errorf("state %q is not in the diagram", s)
		}
	}
}

// spec: B-GUIDE-02
// spec: B-WORKFLOW-01
func TestTheGuideDescribesARepoThatChangedItsWorkflow(t *testing.T) {
	cfg, err := config.Parse([]byte(withDesigner(t, initSettings(t))))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := guide(&b, cfg); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"This repo has its own workflow",
		"design-review  designer's turn",
		"| verifying → design-review | tester |",
		"| design-review → reviewing | designer |",
		"| design-review | designer | the designer checks what users see |",
		"- **designer** writes docs/design/**",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the guide does not say %q", want)
		}
	}
	if strings.Contains(out, "```text\n          proposed") || strings.Contains(out, "{{") {
		t.Error("the guide shows the built-in drawing or an unfilled placeholder")
	}
}

// spec: B-ROLES-02
func TestRolesDiffShowsWhatTheRepoChanged(t *testing.T) {
	labRepo(t)
	tester, _ := os.ReadFile("andon/roles/tester.md")
	mustWrite(t, "andon/roles/tester.md", string(tester)+"Attach a video of up to 90 seconds.\n")
	if err := os.Remove("andon/roles/reviewer.md"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, "andon/roles/designer.md", "You check what users see.\n")
	settings, _ := os.ReadFile(config.FileName)
	mustWrite(t, config.FileName, withDesigner(t, string(settings)))
	out := captureStdout(t, func() error { return run([]string{"roles", "diff"}) })
	for _, want := range []string{
		"pm: andon/roles/pm.md is the same as the built-in one",
		"tester: andon/roles/tester.md differs",
		"+Attach a video of up to 90 seconds.",
		"reviewer: andon/roles/reviewer.md is missing",
		"designer: added by this repo, instructions in andon/roles/designer.md",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// newIssue files an issue with `andon issue new` and returns it.
func newIssue(t *testing.T, s tracker.Backend, title string) tracker.Issue {
	t.Helper()
	before, _ := s.All()
	captureStdout(t, func() error { return issueNew(s, []string{"--as", "pm", "--type", "feature", title}) })
	all, _ := s.All()
	if len(all) != len(before)+1 {
		t.Fatalf("issue new did not file %q", title)
	}
	return all[len(all)-1]
}

// putIn has the person pull an issue aside and put it back in a state, so
// one later move can be tested with a history the audit accepts.
func putIn(t *testing.T, s tracker.Backend, id int, state string) {
	t.Helper()
	t.Setenv("ANDON_ACT_FOR_PERSON", "lab test arranges the issue")
	n := strconv.Itoa(id)
	if err := issueMove(s, []string{n, "needs-person", "--as", "person", "--reason", "set up for a test"}); err != nil {
		t.Fatal(err)
	}
	if err := issueMove(s, []string{n, state, "--as", "person", "--reason", "set up for a test"}); err != nil {
		t.Fatal(err)
	}
}

// spec: B-WORKFLOW-02
// spec: B-ROLES-01
func TestAnIssueKeepsTheWorkflowItStartedWith(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, _ := store()
	before := newIssue(t, s, "filed under the built-in workflow")

	settings, _ := os.ReadFile(config.FileName)
	tester, _ := os.ReadFile("andon/roles/tester.md")
	commitAs(t, "person", map[string]string{
		config.FileName:           withDesigner(t, string(settings)),
		"andon/roles/designer.md": "You are the designer. Record what users see.\n",
		"andon/roles/tester.md":   string(tester) + "Attach a video of up to 90 seconds.\n",
	})
	after := newIssue(t, s, "filed after the designer step was added")
	if before.Workflow == "" || before.Workflow == after.Workflow {
		t.Fatalf("workflow fingerprints: before %q, after %q", before.Workflow, after.Workflow)
	}

	out := filepath.Join(t.TempDir(), "verified.txt")
	mustWrite(t, out, "checked against the spec\n")
	for _, is := range []tracker.Issue{before, after} {
		putIn(t, s, is.ID, "verifying")
	}
	brief := captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(before.ID)}) })
	if !strings.Contains(brief, "Attach a video of up to 90 seconds.") {
		t.Errorf("the tester's brief does not print the repo's edited instructions:\n%s", brief)
	}
	if err := issueMove(s, []string{strconv.Itoa(before.ID), "reviewing", "--as", "tester", "--evidence", out}); err != nil {
		t.Errorf("the older issue lost its workflow: %v", err)
	}
	if err := issueMove(s, []string{strconv.Itoa(after.ID), "reviewing", "--as", "tester", "--evidence", out}); err == nil {
		t.Error("the newer issue skipped the designer's step")
	}
	if err := issueMove(s, []string{strconv.Itoa(after.ID), "design-review", "--as", "tester", "--evidence", out}); err != nil {
		t.Fatalf("the newer issue cannot reach the designer: %v", err)
	}
	brief = captureStdout(t, func() error { return issueBrief(s, []string{strconv.Itoa(after.ID)}) })
	if !strings.Contains(brief, "You are the designer for issue") || !strings.Contains(brief, "Record what users see.") {
		t.Errorf("the designer's brief does not print the repo's designer instructions:\n%s", brief)
	}

	copyOf := evStore().Path(after.Workflow, workflowExt)
	if err := os.WriteFile(copyOf, []byte(`{"states":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(issueFindings(s, after), "\n"); !strings.Contains(got, "workflow") {
		t.Errorf("an edited workflow copy was not reported: %q", got)
	}
}

// spec: B-VERSION-01
func TestTheVersionNamesWhatIsRunning(t *testing.T) {
	checkout := &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261214065304-49f7088b5f24+dirty"}, Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "49f7088b5f24aaaa"}, {Key: "vcs.modified", Value: "true"}}}
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}
	for _, c := range []struct {
		version, commit string
		info            *debug.BuildInfo
		want            string
	}{
		{"v1.2.3", "a1b2c3d", nil, "v1.2.3 (a1b2c3d)"},
		{"1.2.3", "a1b2c3d", nil, "v1.2.3 (a1b2c3d)"}, // the same text as go install's
		{"dev", "", checkout, "dev (49f7088, modified)"},
		{"dev", "", installed, "v1.2.3"},
		{"dev", "", nil, "dev"},
	} {
		if got := versionString(c.version, c.commit, c.info); got != c.want {
			t.Errorf("versionString(%q, %q) = %q, want %q", c.version, c.commit, got, c.want)
		}
	}
	for _, flag := range []string{"--version", "version"} {
		if out := captureStdout(t, func() error { return run([]string{flag}) }); !strings.HasPrefix(out, "andon ") {
			t.Errorf("%s printed %q", flag, out)
		}
	}
}

// spec: B-INIT-08
func TestAgentsAreToldThePersonDecidesAndTheyOperate(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
		t.Fatal(err)
	}
	fresh, _ := os.ReadFile("AGENTS.md")
	for _, want := range []string{scaffold.PersonRuleHeading, "one at a time", "andon issue find", "--said"} {
		if !strings.Contains(string(fresh), want) {
			t.Errorf("a new repo's AGENTS.md lacks %q:\n%s", want, fresh)
		}
	}

	adopted := t.TempDir()
	mustGit(t, adopted, "init", "-q", "-b", "main")
	chdir(t, adopted)
	mustWrite(t, "AGENTS.md", "# mine\n")
	for range 2 {
		if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
			t.Fatal(err)
		}
	}
	agents, _ := os.ReadFile("AGENTS.md")
	if n := strings.Count(string(agents), scaffold.PersonRuleHeading); n != 1 || !strings.HasPrefix(string(agents), "# mine\n") {
		t.Errorf("an adopted AGENTS.md has the person rule %d times, want once after its own text:\n%s", n, agents)
	}
}

// spec: B-INIT-09
func TestInitInstallsASkillOnlyWhenAsked(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	args := []string{"--name", "x", "--gate", "true", "--yes"}
	if err := cmdInit(args); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("skills", "andon", "SKILL.md")); err == nil {
		t.Fatal("a skill was written without --skill")
	}
	if err := cmdInit(append(args, "--skill", "skills")); err != nil {
		t.Fatal(err)
	}
	skill, err := os.ReadFile(filepath.Join("skills", "andon", "SKILL.md"))
	if err != nil {
		t.Fatalf("--skill wrote no skill: %v", err)
	}
	for _, want := range []string{"name: andon\n", "description: ", "andon issue brief", "andon guide", "AGENTS.md"} {
		if !strings.Contains(string(skill), want) {
			t.Errorf("the skill lacks %q:\n%s", want, skill)
		}
	}
	mustWrite(t, filepath.Join("skills", "andon", "SKILL.md"), "mine\n")
	if err := cmdInit(append(args, "--skill", "skills")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join("skills", "andon", "SKILL.md")); string(b) != "mine\n" {
		t.Fatalf("an existing skill was overwritten: %q", b)
	}
}

// spec: I-PERSON-01
func TestThePersonsWordsRelayedFromChatMakeTheirMove(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = "/nonexistent/tty"
	s, _ := store()
	is, _ := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
	})
	n := strconv.Itoa(is.ID)
	if err := issueMove(s, []string{n, "approved", "--as", "person", "--said", "  "}); err == nil {
		t.Fatal("empty words were accepted as the person's")
	}
	if err := issueMove(s, []string{n, "approved", "--as", "pm", "--said", "yes"}); err == nil || !strings.Contains(err.Error(), "--said") {
		t.Fatalf("--said was accepted for a role's move: %v", err)
	}
	if err := issueMove(s, []string{n, "approved", "--as", "person", "--said", "yes, approve it"}); err != nil {
		t.Fatalf("the person's relayed words did not make the move: %v", err)
	}
	got, _ := s.Get(is.ID)
	if e := got.History[len(got.History)-1]; got.State != "approved" || e.Said != "yes, approve it" {
		t.Fatalf("state %s, event %+v", got.State, e)
	}
	out := captureStdout(t, func() error { return run([]string{"issue", "show", n}) })
	if !strings.Contains(out, `relayed by an agent: "yes, approve it"`) {
		t.Fatalf("issue show hides that the move was relayed:\n%s", out)
	}
}

// spec: B-TRACK-07
func TestIssueFindListsWhatThePersonMeans(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, _ := store()
	for _, title := range []string{"Export a document as PDF", "Fix the date picker"} {
		if _, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: title, Type: "feature", Repo: "x", Dir: ".", State: "approved"}
		}); err != nil {
			t.Fatal(err)
		}
	}
	out := captureStdout(t, func() error { return run([]string{"issue", "find", "--next", "architect", "pdf", "export"}) })
	if !strings.Contains(out, "#1 [approved] Export a document as PDF") || strings.Contains(out, "#2") {
		t.Fatalf("find:\n%s", out)
	}
	out = captureStdout(t, func() error { return run([]string{"issue", "find", "invoices"}) })
	if !strings.Contains(out, "no open issue matches") || !strings.Contains(out, "andon issue new") {
		t.Fatalf("no match does not say how to file one:\n%s", out)
	}
}

// spec: B-INIT-10
func TestInitReportsAnAdoptionOnlyWhenItRecordsOne(t *testing.T) {
	labRepo(t) // adopted at its first commit
	commit(t, map[string]string{"more.go": "package x\n"})
	out := captureStdout(t, func() error { return cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}) })
	if strings.Contains(out, "adopted at") || !strings.Contains(out, "kept andon.yaml's adoption") {
		t.Fatalf("a rerun reports a new adoption:\n%s", out)
	}
}

// spec: B-INIT-08
func TestAnEarlierPersonRuleIsOfferedTheCurrentOne(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q", "-b", "main")
	chdir(t, dir)
	for _, earlier := range scaffold.EarlierPersonRules {
		mustWrite(t, "AGENTS.md", "# mine\n\n"+earlier+"\n## After\n")
		for range 2 {
			if err := cmdInit([]string{"--name", "x", "--gate", "true", "--yes"}); err != nil {
				t.Fatal(err)
			}
		}
		agents, _ := os.ReadFile("AGENTS.md")
		if strings.Contains(string(agents), earlier) || strings.Count(string(agents), scaffold.PersonRule) != 1 || strings.Index(string(agents), scaffold.PersonRule) > strings.Index(string(agents), "## After") {
			t.Fatalf("the earlier rule was not replaced in place, once:\n%s", agents)
		}
	}
}

// withStdin runs fn with standard input reading s, as from a pipe.
func withStdin(t *testing.T, s string, fn func() error) error {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = w.WriteString(s)
		_ = w.Close()
	}()
	saved := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = saved }()
	return fn()
}

// spec: I-INPUT-01
func TestFreeTextIsCheckedBeforeAnythingIsRecorded(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = "/nonexistent/tty"
	s, _ := store()
	is, _ := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
	})
	n := strconv.Itoa(is.ID)
	unchanged := func(what string) {
		t.Helper()
		if got, _ := s.Get(is.ID); got.State != "spec-review" || got.Version != is.Version {
			t.Fatalf("%s changed the issue: %+v", what, got)
		}
	}

	refused := []struct{ name, said, want string }{
		{"a terminal escape", "yes\x1b]0;owned\x07", "control character"},
		{"a bidi override", "yes \u202edevorppa ton", "reorders"},
		{"words past the limit", strings.Repeat("yes ", 501), "at most 2000"},
		{"invalid UTF-8", "yes\xff", "UTF-8"},
	}
	for _, c := range refused {
		err := issueMove(s, []string{n, "approved", "--as", "person", "--said", c.said})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "--said") {
			t.Errorf("%s: want a refusal naming --said and %q, got %v", c.name, c.want, err)
		}
		unchanged(c.name)
	}
	err := withStdin(t, strings.Repeat("y", 9000), func() error {
		return issueMove(s, []string{n, "approved", "--as", "person", "--said", "-"})
	})
	if err == nil || !strings.Contains(err.Error(), "at most 2000") {
		t.Errorf("an overlong pipe: %v", err)
	}
	unchanged("an overlong pipe")

	// From a pipe, words with quotes and shell syntax arrive exactly.
	words := "yes, \"approve\" it; $(touch pwned) `x` & go"
	if err := withStdin(t, words+"\n", func() error {
		return issueMove(s, []string{n, "approved", "--as", "person", "--said", "-"})
	}); err != nil {
		t.Fatalf("piped words: %v", err)
	}
	got, _ := s.Get(is.ID)
	if said := got.History[len(got.History)-1].Said; said != words {
		t.Fatalf("recorded %q, want %q", said, words)
	}
	if _, err := os.Stat("pwned"); err == nil {
		t.Fatal("the piped words were run by a shell")
	}
}

// spec: I-INPUT-01
func TestReasonsTitlesAndTheTestingVariableAreCheckedToo(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	s, _ := store()
	for _, title := range [][]string{{"two\nlines"}, {"bell\x07"}, {strings.Repeat("t", 201)}} {
		if err := issueNew(s, append([]string{"--as", "pm"}, title...)); err == nil {
			t.Errorf("title %q was accepted", title)
		}
	}
	if all, _ := s.All(); len(all) != 0 {
		t.Fatalf("a refused title filed an issue: %+v", all)
	}
	if err := issueNew(s, []string{"--as", "pm", "Export", "a", "PDF"}); err != nil {
		t.Fatal(err)
	}
	if err := issueMove(s, []string{"1", "needs-person", "--as", "person", "--reason", "stop\x1b[2J here now"}); err == nil || !strings.Contains(err.Error(), "--reason") {
		t.Errorf("a reason with an escape: %v", err)
	}
	t.Setenv("ANDON_ACT_FOR_PERSON", "lab run \x1b[31m red")
	if _, err := confirmPerson("As the person: move #1?", "dialog"); err == nil || !strings.Contains(err.Error(), "ANDON_ACT_FOR_PERSON") {
		t.Errorf("the testing variable with an escape: %v", err)
	}
	t.Setenv("ANDON_ACT_FOR_PERSON", "lab test arranges the issue")
	if err := withStdin(t, "the spec needs\nthe person's view\n", func() error {
		return issueMove(s, []string{"1", "needs-person", "--as", "person", "--reason", "-"})
	}); err != nil {
		t.Fatalf("a piped reason: %v", err)
	}

	// Text recorded around andon, such as by editing the tracker's files,
	// still shows on one line, with nothing a terminal would act on.
	if _, err := s.Update(1, func(is tracker.Issue) (tracker.Issue, error) {
		is.History[len(is.History)-1].Evidence = "hand edit\x1b[2J\nsecond line \u202e"
		return is, nil
	}); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() error { return run([]string{"issue", "show", "1"}) })
	if strings.ContainsAny(out, "\x1b\u202e") || !strings.Contains(out, "hand edit\ufffd[2J second line") {
		t.Fatalf("issue show passed hand-edited text through:\n%q", out)
	}
}

// spec: B-WORKFLOW-03
func TestTheReviewerCanCommitAMerge(t *testing.T) {
	labRepo(t)
	mustGit(t, ".", "checkout", "-q", "-b", "issue-1")
	commit(t, map[string]string{"impl.go": "package x\n\n// built\n"})
	mustGit(t, ".", "checkout", "-q", "main")
	commit(t, map[string]string{"other.go": "package x\n"})
	mustGit(t, ".", "merge", "-q", "--no-ff", "--no-commit", "issue-1")
	msg := filepath.Join(t.TempDir(), "msg")
	mustWrite(t, msg, "Merge issue 1\n\nRole: reviewer\n")
	if err := run([]string{"hook", "commit-msg", msg}); err != nil {
		t.Fatalf("the reviewer's merge commit was refused: %v", err)
	}
	mustGit(t, ".", "merge", "--abort")
	mustWrite(t, "impl.go", "package x\n\n// by hand\n")
	mustGit(t, ".", "add", "-A")
	if err := run([]string{"hook", "commit-msg", msg}); err == nil || !strings.Contains(err.Error(), "may not write") {
		t.Fatalf("outside a merge the reviewer's lane was not kept: %v", err)
	}
}

// spec: B-AUDIT-03
func TestVerifyDoesNotBlockAPushOnMainsHistory(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	commit(t, map[string]string{"main.go": "package x\n\n// merged without a role\n"})
	if all := strings.Join(auditFindings(), "\n"); !strings.Contains(all, "no Role") {
		t.Fatalf("the audit should still report main's commit with no role: %q", all)
	}
	mustGit(t, ".", "checkout", "-q", "-b", "issue-1")
	mustWrite(t, "impl.go", "package x\n\n// built\n")
	mustGit(t, ".", "add", "-A")
	mustGit(t, ".", "commit", "-q", "--no-verify", "-m", "build\n\nRole: developer")
	blocking, onMain := pushFindings()
	if len(blocking) != 0 || !strings.Contains(strings.Join(onMain, "\n"), "no Role") {
		t.Fatalf("main's history blocked the push: blocking %q, on main %q", blocking, onMain)
	}
	commit(t, map[string]string{"impl.go": "package x\n\n// unsigned\n"})
	if blocking, _ := pushFindings(); !strings.Contains(strings.Join(blocking, "\n"), "no Role") {
		t.Fatalf("the branch's own commit with no role was not blocking: %q", blocking)
	}
}

// spec: B-AUDIT-03
func TestVerifyIsNotBlockedByAnotherBranchsIssue(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	mustGit(t, ".", "checkout", "-q", "-b", "mine")
	s, _ := store()
	for _, b := range []string{"theirs", "mine", ""} {
		if _, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "building", Branch: b,
				History: []tracker.Event{{From: "proposed", To: "building", Actor: "pm"}}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	blocking, elsewhere := pushFindings()
	if !strings.Contains(strings.Join(elsewhere, "\n"), "#1") || strings.Contains(strings.Join(blocking, "\n"), "#1") {
		t.Fatalf("another branch's issue blocked the push: blocking %q, shown %q", blocking, elsewhere)
	}
	if !strings.Contains(strings.Join(blocking, "\n"), "#2") {
		t.Fatalf("this branch's own issue did not block: %q", blocking)
	}
	if strings.Contains(strings.Join(blocking, "\n"), "#3") {
		t.Fatalf("an issue with no branch yet blocked the push: %q", blocking)
	}
	if all := strings.Join(auditFindings(), "\n"); !strings.Contains(all, "#1") || !strings.Contains(all, "#2") {
		t.Fatalf("andon audit should still report both: %q", all)
	}
}
