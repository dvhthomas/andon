package red

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// repo has a bug on main (Add subtracts) and a branch that adds a test and
// fixes it. It returns the repo and the base commit.
func repo(t *testing.T, test string) (string, string) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, map[string]string{
		"go.mod": "module lab\n\ngo 1.22\n",
		"add.go": "package lab\n\nfunc Add(a, b int) int { return a - b }\n",
	})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-qb", "fix")
	write(t, dir, map[string]string{
		"add.go":      "package lab\n\nfunc Add(a, b int) int { return a + b }\n",
		"add_test.go": test,
	})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "fix")
	return dir, base
}

const provingTest = `package lab

import "testing"

func TestAdd(t *testing.T) {
	if Add(1, 2) != 3 {
		t.Fatal("1+2")
	}
}
`

// A test that holds whether or not the fix is there proves nothing about it.
const decorativeTest = `package lab

import "testing"

func TestAddZero(t *testing.T) {
	if Add(0, 0) != 0 {
		t.Fatal("0+0")
	}
}
`

// spec: B-RED-01
func TestTheBranchsTestsFailOnTheBaseWithoutItsCode(t *testing.T) {
	dir, base := repo(t, provingTest)
	r, err := Run(dir, base, []string{"add_test.go"}, []string{"go test ./..."})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Failed {
		t.Fatalf("the test should fail on the base:\n%s", r.Output)
	}
	if ok, note := Verdict(r, `--- FAIL`); !ok || !strings.Contains(note, "1 line(s) match") {
		t.Errorf("want a red verdict naming one failure line, got %v %q", ok, note)
	}
	// The branch's own checkout is untouched and no worktree is left behind.
	if b, _ := os.ReadFile(filepath.Join(dir, "add.go")); !strings.Contains(string(b), "a + b") {
		t.Error("the branch checkout was changed")
	}
	if wt := git(t, dir, "worktree", "list"); strings.Count(wt, "\n") != 0 {
		t.Errorf("a worktree was left behind:\n%s", wt)
	}
}

// spec: B-RED-01
func TestTestsThatPassWithoutTheChangeAreRefused(t *testing.T) {
	dir, base := repo(t, decorativeTest)
	r, err := Run(dir, base, []string{"add_test.go"}, []string{"go test ./..."})
	if err != nil {
		t.Fatal(err)
	}
	if ok, note := Verdict(r, `--- FAIL`); ok || !strings.Contains(note, "pass without") {
		t.Errorf("want a refusal, got %v %q", ok, note)
	}
}

// spec: B-RED-01
func TestABranchWithNoTestsIsRefused(t *testing.T) {
	if ok, note := Verdict(Result{}, `--- FAIL`); ok || !strings.Contains(note, "changes no code") {
		t.Errorf("want a refusal, got %v %q", ok, note)
	}
}

// spec: B-RED-02
func TestRedWithoutAFailingTestLineIsLabelledUnconfirmed(t *testing.T) {
	r := Result{TestFiles: []string{"a_test.go"}, Failed: true, Output: "undefined: Mul\nFAIL lab [build failed]\n"}
	ok, note := Verdict(r, `--- FAIL`)
	if !ok || !strings.Contains(note, "unconfirmed") || !strings.Contains(note, "set failure_line") {
		t.Errorf("want a red verdict labelled unconfirmed, naming failure_line, got %v %q", ok, note)
	}
}

// spec: B-RED-01
func TestAnyTestRunnerIsReadByItsExitStatus(t *testing.T) {
	// A failing exit status is the evidence: no output pattern is needed, so
	// a vitest, pytest or shell test fails the same way a Go test does.
	r := Result{TestFiles: []string{"web/a.test.ts"}, Failed: true, Output: " ❯ src/a.test.ts (1 test | 1 failed)\n"}
	ok, note := Verdict(r, "")
	if !ok || strings.Contains(note, "unconfirmed") || !strings.Contains(note, "exit") {
		t.Errorf("want a red verdict from the exit status alone, got %v %q", ok, note)
	}
}

// A test file the branch deletes is deleted on the base too, so the base runs
// the branch's tests and nothing else.
// spec: B-RED-01
func TestATestFileTheBranchDeletesIsGoneOnTheBase(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, map[string]string{
		"go.mod":      "module lab\n\ngo 1.22\n",
		"add.go":      "package lab\n\nfunc Add(a, b int) int { return a - b }\n",
		"old_test.go": "package lab\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) { t.Fatal(\"old test still runs\") }\n",
	})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-qb", "fix")
	git(t, dir, "rm", "-q", "old_test.go")
	git(t, dir, "commit", "-qm", "drop the old test")
	r, err := Run(dir, base, []string{"old_test.go"}, []string{"go test ./..."})
	if err != nil {
		t.Fatal(err)
	}
	if r.Failed || strings.Contains(r.Output, "old test still runs") {
		t.Fatalf("the deleted test ran on the base:\n%s", r.Output)
	}
}

// spec: B-PROOF-01
func TestRunAtRunsOnARevisionWithItsRootNamed(t *testing.T) {
	dir, base := repo(t, "package lab\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n")
	head := git(t, dir, "rev-parse", "HEAD")
	r, err := RunAt(dir, head, nil, []string{`test -f "$ANDON_ROOT/add.go" && grep -q 'a + b' "$ANDON_ROOT/add.go"`})
	if err != nil {
		t.Fatal(err)
	}
	if r.Failed {
		t.Fatalf("head run failed:\n%s", r.Output)
	}
	r, err = RunAt(dir, base, nil, []string{`grep -q 'a + b' "$ANDON_ROOT/add.go"`})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Failed {
		t.Fatal("the base has the fix")
	}
}
