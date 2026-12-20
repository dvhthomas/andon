// Package red proves a branch's tests fail without its code. It lays the
// branch's test files over the base commit, in a throwaway worktree, and runs
// the repo's tests there. Nothing is taken on trust from the agent: the red
// run is rebuilt from the branch as it is now, so it survives rebases.
package red

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/dvhthomas/andon/internal/trace"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Result of one red run.
type Result struct {
	Base      string
	TestFiles []string // the branch's changed test files, laid over the base
	Failed    bool
	Cached    bool
	Output    string
}

// Run lays testFiles, as they are at dir's HEAD, over base and runs cmds
// there. A file the branch deleted is deleted. The result is cached by the
// base, the test files' contents and the commands.
func Run(dir, base string, testFiles []string, cmds []string) (Result, error) {
	if len(testFiles) == 0 {
		return Result{Base: base, TestFiles: testFiles}, nil
	}
	return RunAt(dir, base, testFiles, cmds)
}

// RunAt runs cmds in a throwaway worktree of revision rev, with overlay
// files laid over it as they are at dir's HEAD (none: rev as it is). The
// commands see the worktree's root as $ANDON_ROOT. The result is cached by
// the revision, the overlay's contents and the commands.
func RunAt(dir, base string, testFiles []string, cmds []string) (Result, error) {
	r := Result{Base: base, TestFiles: testFiles}
	key := cacheKey(dir, base, testFiles, cmds)
	common, err := gitOut(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return r, err
	}
	cache := filepath.Join(common, "andon-red", key)
	if b, err := os.ReadFile(cache); err == nil {
		flag, out, _ := strings.Cut(string(b), "\n")
		r.Failed, r.Cached, r.Output = flag == "failed", true, out
		return r, nil
	}

	tmp, err := os.MkdirTemp("", "andon-red-*")
	if err != nil {
		return r, err
	}
	_ = os.Remove(tmp) // git worktree add wants to create it
	if _, err := gitOut(dir, "worktree", "add", "--detach", "-q", tmp, base); err != nil {
		return r, err
	}
	defer func() {
		// Best effort: a leftover throwaway worktree is harmless, and
		// `git worktree prune` clears it.
		_, _ = gitOut(dir, "worktree", "remove", "--force", tmp)
		_ = os.RemoveAll(tmp)
	}()
	for _, f := range testFiles {
		if err := overlay(dir, tmp, f); err != nil {
			return r, err
		}
	}
	var out strings.Builder
	for _, c := range cmds {
		fmt.Fprintf(&out, "$ %s\n", c)
		cmd := exec.Command("sh", "-c", c)
		cmd.Dir = tmp
		cmd.Env = append(os.Environ(), "ANDON_ROOT="+tmp)
		cmd.Stdout, cmd.Stderr = &out, &out
		if trace.Run(cmd) != nil {
			r.Failed = true
		}
	}
	r.Output = out.String()
	flag := "passed"
	if r.Failed {
		flag = "failed"
	}
	// The cache only saves a rerun; failing to write it changes no result.
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err == nil {
		_ = os.WriteFile(cache, []byte(flag+"\n"+r.Output), 0o644)
	}
	return r, nil
}

// Verdict says whether a red run proves the tests came before the code, and
// how strongly. A failure the failure pattern names is a failing test; any
// other failure (most often the code does not compile without the change,
// or a test runner failure_line does not fit) counts, but is labelled
// unconfirmed so the reviewer sees it.
func Verdict(r Result, failurePattern string) (bool, string) {
	switch {
	case len(r.TestFiles) == 0:
		return false, "the branch changes no code, so nothing shows a test failing before the code (a person can waive this from needs-person)"
	case !r.Failed:
		return false, fmt.Sprintf("the branch's tests (%s) pass without its code changes, so they do not prove the change. The tests are the files of the branch's first commit that changes code, and of the tester's commits: commit the failing tests on their own, before the code, and make sure they fail on %.10s", strings.Join(r.TestFiles, ", "), r.Base)
	}
	if failurePattern == "" {
		return true, fmt.Sprintf("red: without the code change the tests exit with a failure on %.10s", r.Base)
	}
	n := 0
	if re, err := regexp.Compile(failurePattern); err == nil {
		n = len(re.FindAllStringIndex(r.Output, -1))
	}
	if n == 0 {
		return true, fmt.Sprintf("red, unconfirmed: without the code change the tests fail on %.10s, but no line matches failure_line, so this may be code that does not build rather than a failing test; if your test runner prints failures differently, set failure_line in andon.yaml", r.Base)
	}
	return true, fmt.Sprintf("red: the tests fail on %.10s without the code change (%d line(s) match failure_line)", r.Base, n)
}

func overlay(dir, tmp, f string) error {
	dst := filepath.Join(tmp, filepath.FromSlash(f))
	exists := exec.Command("git", "cat-file", "-e", "HEAD:"+f)
	exists.Dir = dir
	if trace.Run(exists) != nil {
		// Deleted on the branch: delete it on the base too.
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	cmd := exec.Command("git", "show", "HEAD:"+f)
	cmd.Dir = dir
	body, err := trace.Output(cmd)
	if err != nil {
		return fmt.Errorf("reading %s at HEAD: %w", f, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, body, 0o644)
}

func cacheKey(dir, base string, files, cmds []string) string {
	h := sha256.New()
	h.Write([]byte(base + "\n"))
	for _, f := range files {
		blob, _ := gitOut(dir, "rev-parse", "HEAD:"+f) // empty when deleted
		h.Write([]byte(f + " " + blob + "\n"))
	}
	h.Write([]byte(strings.Join(cmds, "\x00") + "\n"))
	return hex.EncodeToString(h.Sum(nil))
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := trace.Output(cmd)
	if err != nil {
		return "", trace.Failed(cmd.Args, err, nil)
	}
	return strings.TrimRight(string(out), "\n"), nil
}
