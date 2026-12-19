package branch

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/dvhthomas/andon/internal/check"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func commitAll(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "c")
	return trim(gitRun(t, dir, "rev-parse", "HEAD"))
}

func trim(s string) string { return string([]byte(s)[:len(s)-1]) }

func newRepo(t *testing.T) string {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "config", "user.email", "lab@example.invalid")
	gitRun(t, dir, "config", "user.name", "lab")
	return dir
}

// spec: I-SPEC-01
func TestTheRatchetComparesTheBranchWithItsBase(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{
		"SPEC.md":      "### B-A-01 a\n### B-OLD-01 old\n",
		"main_test.go": "// spec: B-A-01\n",
	})
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	commitAll(t, dir, map[string]string{"SPEC.md": "### B-A-01 a\n### B-OLD-01 old\n### B-NEW-01 new\n", "main.go": "package main\n"})

	base, err := Base(dir, "", "main", "")
	if err != nil || base == "" {
		t.Fatalf("base=%q err=%v", base, err)
	}
	baseFS, _ := OpenRev(dir, base)
	headFS, _ := OpenRev(dir, "HEAD")
	commits, err := Read(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	got := SpecRatchet(cfg(), commits, specAt(t, baseFS), specAt(t, headFS))
	if len(got) != 1 || got[0].Msg[:8] != "B-NEW-01" {
		t.Fatalf("got %v", got)
	}
	if _, err := fs.ReadFile(baseFS, "SPEC.md"); err != nil {
		t.Fatal(err)
	}
}

// spec: B-BRANCH-04
func TestHistoryBeforeAdoptionIsNotJudged(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{"a.go": "package a\n"})
	adopted := commitAll(t, dir, map[string]string{"andon.json": "{}\n"})
	base, _ := Base(dir, "", "main", adopted)
	commits, err := Read(dir, base)
	if err != nil || len(commits) != 0 {
		t.Fatalf("on main at adoption: %d commits judged, err %v", len(commits), err)
	}
}

// spec: B-BRANCH-05
func TestABranchBehindMainIsDetected(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{"a.go": "1"})
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	commitAll(t, dir, map[string]string{"b.go": "1"})
	if !Contains(dir, "main") {
		t.Fatal("fresh branch reported behind main")
	}
	gitRun(t, dir, "checkout", "-q", "main")
	commitAll(t, dir, map[string]string{"a.go": "2"})
	gitRun(t, dir, "checkout", "-q", "feat")
	if Contains(dir, "main") {
		t.Fatal("stale branch reported up to date")
	}
}

// spec: B-BRANCH-06
func TestACleanRebaseIsMechanicalAndAConflictLeavesTheBranchAsItWas(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{"a.go": "1", "b.go": "1"})
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	commitAll(t, dir, map[string]string{"b.go": "feat"})
	gitRun(t, dir, "checkout", "-q", "main")
	commitAll(t, dir, map[string]string{"a.go": "2"})
	gitRun(t, dir, "checkout", "-q", "feat")

	if err := Rebase(dir, "main"); err != nil {
		t.Fatalf("a rebase with no conflict should succeed: %v", err)
	}
	if !Contains(dir, "main") {
		t.Fatal("after the rebase the branch should contain main")
	}

	// Now main and the branch change the same line: no mechanical answer.
	gitRun(t, dir, "checkout", "-q", "main")
	commitAll(t, dir, map[string]string{"b.go": "main"})
	gitRun(t, dir, "checkout", "-q", "feat")
	before := trim(gitRun(t, dir, "rev-parse", "HEAD"))
	if err := Rebase(dir, "main"); err == nil {
		t.Fatal("a conflicting rebase should be refused")
	}
	if after := trim(gitRun(t, dir, "rev-parse", "HEAD")); after != before {
		t.Errorf("a refused rebase moved the branch from %s to %s", before, after)
	}
	if st := gitRun(t, dir, "status", "--porcelain"); st != "" {
		t.Errorf("a refused rebase left the tree dirty:\n%s", st)
	}
}

// spec: B-BRANCH-08
func TestABranchIsMeasuredFromOriginsMainWhenTheLocalOneIsBehind(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{"a.go": "1"})
	// origin's main moved on; this clone's local main was never pulled.
	gitRun(t, dir, "checkout", "-q", "-b", "upstream")
	for i := range 3 {
		commitAll(t, dir, map[string]string{"a.go": strconv.Itoa(i + 2)})
	}
	newest := commitAll(t, dir, map[string]string{"b.go": "1"})
	gitRun(t, dir, "update-ref", "refs/remotes/origin/main", newest)
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	commitAll(t, dir, map[string]string{"c.go": "1"})

	base, err := Base(dir, "", "main", "")
	if err != nil || base != newest {
		t.Fatalf("base = %q, want origin's main %q (err %v)", base, newest, err)
	}
	commits, _ := Read(dir, base)
	if len(commits) != 1 {
		t.Fatalf("%d commits judged, want only the branch's 1", len(commits))
	}
}

// spec: B-BRANCH-08
func TestABranchThatAdoptedAndonIsMeasuredFromTheAdoption(t *testing.T) {
	dir := newRepo(t)
	commitAll(t, dir, map[string]string{"a.go": "1"})
	gitRun(t, dir, "checkout", "-q", "-b", "feat")
	commitAll(t, dir, map[string]string{"a.go": "2"}) // before adoption: no Role line
	adopted := commitAll(t, dir, map[string]string{"andon.yaml": "name: x\n"})
	commitAll(t, dir, map[string]string{"c.go": "1"})

	base, _ := Base(dir, "", "main", adopted)
	if base != adopted {
		t.Fatalf("base = %q, want the adoption commit %q", base, adopted)
	}
	// An adoption commit this branch does not contain changes nothing.
	gitRun(t, dir, "checkout", "-q", "main")
	gitRun(t, dir, "checkout", "-q", "-b", "other")
	commitAll(t, dir, map[string]string{"d.go": "1"})
	main := trim(gitRun(t, dir, "rev-parse", "main"))
	if base, _ := Base(dir, "", "main", adopted); base != main {
		t.Fatalf("base = %q, want main %q", base, main)
	}
}

// specAt is the spec's items at a revision and the ones no test cites.
func specAt(t *testing.T, rev *Rev) SpecAtHead {
	t.Helper()
	files, _ := rev.Files()
	tr, _ := check.TraceSpec(rev, cfg(), files)
	return SpecAtHead{IDs: tr.IDs, Uncited: tr.Uncited}
}
