// Package gate runs a repo's declared gate once per tree. A tree that has
// passed is not tested again; the pass is recorded under .git so it never
// enters the repo, and the evidence file names the tree it proves.
package gate

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/dvhthomas/andon/internal/trace"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Header is the first line of a gate evidence file.
const Header = "andon-gate: pass"

// Result of one gate run.
type Result struct {
	Tree   string
	Dir    string
	Cached bool
	Output string
}

// Run executes cmds in dir unless this tree already passed. The working tree
// must be clean, so the tree hash is exactly what was tested.
func Run(dir string, cmds []string) (Result, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, err
	}
	if dirty, err := git(abs, "status", "--porcelain"); err != nil {
		return Result{}, err
	} else if strings.TrimSpace(dirty) != "" {
		return Result{}, fmt.Errorf("working tree has uncommitted changes; commit first so the gate proves one exact tree:\n%s", dirty)
	}
	tree, err := Tree(abs)
	if err != nil {
		return Result{}, err
	}
	cache, err := cachePath(abs, tree)
	if err != nil {
		return Result{}, err
	}
	if prev, err := os.ReadFile(cache); err == nil {
		return Result{Tree: tree, Dir: abs, Cached: true, Output: string(prev)}, nil
	}

	// Every command runs even after one fails, so a build pass counts every
	// failure: a format error must not hide the test results behind it.
	var out bytes.Buffer
	var failed error
	for _, c := range cmds {
		start := time.Now()
		fmt.Fprintf(&out, "$ %s\n", c)
		cmd := exec.Command("sh", "-c", c)
		cmd.Dir = abs
		cmd.Stdout, cmd.Stderr = &out, &out
		runErr := trace.Run(cmd)
		fmt.Fprintf(&out, "(%.1fs)\n", time.Since(start).Seconds())
		if runErr != nil && failed == nil {
			failed = fmt.Errorf("gate failed at %q: %w", c, runErr)
		}
	}
	if failed != nil {
		return Result{Tree: tree, Dir: abs, Output: out.String()}, failed
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return Result{}, err
	}
	// Write then rename, so a gate running in another worktree never reads
	// a half-written pass.
	tmp, err := os.CreateTemp(filepath.Dir(cache), ".tmp-*")
	if err != nil {
		return Result{}, err
	}
	if _, err := tmp.Write(out.Bytes()); err != nil {
		_ = tmp.Close()
		return Result{}, err
	}
	if err := tmp.Close(); err != nil {
		return Result{}, err
	}
	if err := os.Rename(tmp.Name(), cache); err != nil {
		return Result{}, err
	}
	return Result{Tree: tree, Dir: abs, Output: out.String()}, nil
}

// Evidence renders a result as an evidence file.
func (r Result) Evidence() string {
	return fmt.Sprintf("%s tree=%s dir=%s\n%s", Header, r.Tree, r.Dir, r.Output)
}

// Verify checks that an evidence file proves a gate pass for the current tree
// of the repo it names. A pass for an older tree does not count.
func Verify(evidence []byte) (dir, tree string, err error) {
	line, _, _ := bufio.NewReader(bytes.NewReader(evidence)).ReadLine()
	fields := map[string]string{}
	rest, ok := strings.CutPrefix(string(line), Header+" ")
	if !ok {
		return "", "", fmt.Errorf("not a gate evidence file (first line must start %q)", Header)
	}
	for f := range strings.FieldsSeq(rest) {
		k, v, _ := strings.Cut(f, "=")
		fields[k] = v
	}
	dir, tree = fields["dir"], fields["tree"]
	current, err := Tree(dir)
	if err != nil {
		return "", "", err
	}
	if current != tree {
		return "", "", fmt.Errorf("gate evidence is for tree %s, but %s is now at %s; run the gate again", short(tree), dir, short(current))
	}
	cache, err := cachePath(dir, tree)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(cache); err != nil {
		return "", "", fmt.Errorf("no recorded gate pass for tree %s in %s", short(tree), dir)
	}
	return dir, tree, nil
}

// Tree is the hash of HEAD's tree.
func Tree(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "HEAD^{tree}")
	return strings.TrimSpace(out), err
}

// Hash is the sha256 of b, hex.
func Hash(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func cachePath(dir, tree string) (string, error) {
	// The common dir is shared by every worktree of the repo, so a tree one
	// agent passed is not tested again by another.
	common, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(strings.TrimSpace(common), "andon", "gate", tree), nil
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := trace.CombinedOutput(cmd)
	if err != nil {
		return "", trace.Failed(cmd.Args, err, out)
	}
	return string(out), nil
}
