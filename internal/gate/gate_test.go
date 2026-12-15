package gate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "lab@example.invalid"},
		{"config", "user.name", "lab"},
	} {
		run(t, dir, args...)
	}
	commitFile(t, dir, "a.txt", "one")
	return dir
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func commitFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", name)
	run(t, dir, "commit", "-q", "-m", "c")
}

// spec: B-GATE-01
func TestATreeThatPassedIsNotTestedTwice(t *testing.T) {
	dir := repo(t)
	counter := filepath.Join(t.TempDir(), "runs")
	cmd := "echo x >> " + counter

	first, err := Run(dir, []string{cmd})
	if err != nil || first.Cached {
		t.Fatalf("first run: cached=%v err=%v", first.Cached, err)
	}
	second, err := Run(dir, []string{cmd})
	if err != nil || !second.Cached {
		t.Fatalf("second run: cached=%v err=%v", second.Cached, err)
	}
	if b, _ := os.ReadFile(counter); strings.Count(string(b), "x") != 1 {
		t.Fatalf("gate commands ran %d times, want 1", strings.Count(string(b), "x"))
	}
}

// spec: B-GATE-01
func TestAFailingGateRecordsNoPass(t *testing.T) {
	dir := repo(t)
	if _, err := Run(dir, []string{"false"}); err == nil {
		t.Fatal("false passed")
	}
	if r, err := Run(dir, []string{"true"}); err != nil || r.Cached {
		t.Fatalf("a failed tree was cached as a pass: cached=%v err=%v", r.Cached, err)
	}
}

// spec: I-GATE-01
func TestUncommittedChangesAreRefused(t *testing.T) {
	dir := repo(t)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed"), 0o644)
	if _, err := Run(dir, []string{"true"}); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("got %v", err)
	}
}

// spec: I-GATE-01
func TestEvidenceForAnOlderTreeDoesNotVerify(t *testing.T) {
	dir := repo(t)
	r, err := Run(dir, []string{"true"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Verify([]byte(r.Evidence())); err != nil {
		t.Fatalf("fresh evidence rejected: %v", err)
	}
	commitFile(t, dir, "b.txt", "two")
	if _, _, err := Verify([]byte(r.Evidence())); err == nil || !strings.Contains(err.Error(), "run the gate again") {
		t.Fatalf("stale evidence: got %v", err)
	}
}

// spec: I-GATE-01
func TestAHandWrittenClaimDoesNotVerify(t *testing.T) {
	dir := repo(t)
	tree, _ := Tree(dir)
	fake := Header + " tree=" + tree + " dir=" + dir + "\nall good, trust me\n"
	if _, _, err := Verify([]byte(fake)); err == nil || !strings.Contains(err.Error(), "no recorded gate pass") {
		t.Fatalf("got %v", err)
	}
}

// spec: B-GATE-01
func TestATreePassedInOneWorktreeIsCachedInAnother(t *testing.T) {
	dir := repo(t)
	if _, err := Run(dir, []string{"true"}); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	run(t, dir, "worktree", "add", "-q", "--detach", wt, "HEAD")
	r, err := Run(wt, []string{"false"}) // would fail if it ran
	if err != nil || !r.Cached {
		t.Fatalf("second worktree retested the same tree: cached=%v err=%v", r.Cached, err)
	}
	if _, _, err := Verify([]byte(r.Evidence())); err != nil {
		t.Fatalf("evidence from the second worktree does not verify: %v", err)
	}
}

// spec: B-GATE-02
func TestAFailingGateStillRunsEveryCommand(t *testing.T) {
	dir := repo(t)
	r, err := Run(dir, []string{"false", "echo second-ran"})
	if err == nil || !strings.Contains(r.Output, "second-ran") {
		t.Fatalf("err=%v output=%q", err, r.Output)
	}
	if !strings.Contains(err.Error(), `"false"`) {
		t.Fatalf("error does not name the first failing command: %v", err)
	}
}
