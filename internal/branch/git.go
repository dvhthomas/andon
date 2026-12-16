package branch

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/dvhthomas/andon/internal/trace"
	"io/fs"
	"os/exec"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
)

// Read returns the commits in base..HEAD of the repo at dir, oldest first.
// An empty base means every commit.
func Read(dir, base string) ([]Commit, error) {
	rng := "HEAD"
	if base != "" {
		rng = base + "..HEAD"
	}
	// One git log for every commit's message and files: the cost does not
	// grow by a process per commit. Renames are listed as a delete and an
	// add, as git diff-tree lists them.
	out, err := git(dir, "-c", "core.quotePath=false", "log", "--reverse", "--name-only", "--no-renames",
		"--format=%x1e%H%x1f%s%x1f%(trailers:unfold,only)%x1f", rng)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	for rec := range strings.SplitSeq(out, "\x1e") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 4)
		if len(parts) < 4 {
			return nil, fmt.Errorf("unexpected git log record %q", rec)
		}
		c := Commit{Hash: parts[0], Subject: parts[1], Trailers: parseTrailers(parts[2])}
		for f := range strings.SplitSeq(parts[3], "\n") {
			if f != "" {
				c.Files = append(c.Files, f)
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// Added returns, for each non-merge commit in base..HEAD, the lines it adds
// to each file: hash -> path -> text. An empty base means every commit.
func Added(dir, base string) (map[string]map[string]string, error) {
	rng := "HEAD"
	if base != "" {
		rng = base + "..HEAD"
	}
	out, err := git(dir, "log", "-p", "-U0", "--no-merges", "--no-ext-diff", "--no-color", "--format=%x1e%H", rng)
	if err != nil {
		return nil, err
	}
	all := map[string]map[string]string{}
	for rec := range strings.SplitSeq(out, "\x1e") {
		hash, body, ok := strings.Cut(strings.TrimLeft(rec, "\n"), "\n")
		if !ok || hash == "" {
			continue
		}
		files := map[string]string{}
		file := ""
		for line := range strings.SplitSeq(body, "\n") {
			switch {
			case strings.HasPrefix(line, "+++ "):
				file = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
			case strings.HasPrefix(line, "+") && file != "" && file != "/dev/null":
				files[file] += line[1:] + "\n"
			}
		}
		all[hash] = files
	}
	return all, nil
}

func parseTrailers(s string) map[string][]string {
	t := map[string][]string{}
	for line := range strings.SplitSeq(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		t[k] = append(t[k], v)
	}
	return t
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

// Rev is a read-only fs.FS over the files of one git revision, so the same
// checks can run on a branch's base and its head without a checkout.
type Rev struct {
	Dir, Rev string
	files    map[string]bool
}

// OpenRev lists the files at rev.
func OpenRev(dir, rev string) (*Rev, error) {
	out, err := git(dir, "ls-tree", "-r", "--name-only", rev)
	if err != nil {
		return nil, err
	}
	r := &Rev{Dir: dir, Rev: rev, files: map[string]bool{}}
	for f := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if f != "" {
			r.files[f] = true
		}
	}
	return r, nil
}

// Open implements fs.FS for files and the root directory.
func (r *Rev) Open(name string) (fs.File, error) {
	if name == "." {
		return &revDir{r: r}, nil
	}
	if !r.files[name] {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	cmd := exec.Command("git", "show", r.Rev+":"+name)
	cmd.Dir = r.Dir
	data, err := trace.Output(cmd)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &revFile{name: name, Reader: bytes.NewReader(data), size: int64(len(data))}, nil
}

// ReadDir lets fs.WalkDir list every file at the revision from the root.
func (r *Rev) ReadDir(name string) ([]fs.DirEntry, error) {
	if name != "." {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	var out []fs.DirEntry
	for f := range r.files {
		out = append(out, revEntry(f))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

type revFile struct {
	name string
	*bytes.Reader
	size int64
}

func (f *revFile) Stat() (fs.FileInfo, error) { return revInfo{path.Base(f.name), f.size}, nil }
func (f *revFile) Close() error               { return nil }

type revDir struct{ r *Rev }

func (d *revDir) Stat() (fs.FileInfo, error) { return revInfo{".", 0}, nil }
func (d *revDir) Read([]byte) (int, error)   { return 0, fmt.Errorf("is a directory") }
func (d *revDir) Close() error               { return nil }

type revInfo struct {
	name string
	size int64
}

func (i revInfo) Name() string       { return i.name }
func (i revInfo) Size() int64        { return i.size }
func (i revInfo) Mode() fs.FileMode  { return 0o444 }
func (i revInfo) ModTime() time.Time { return time.Time{} }
func (i revInfo) IsDir() bool        { return i.name == "." }
func (i revInfo) Sys() any           { return nil }

type revEntry string

func (e revEntry) Name() string               { return string(e) }
func (e revEntry) IsDir() bool                { return false }
func (e revEntry) Type() fs.FileMode          { return 0 }
func (e revEntry) Info() (fs.FileInfo, error) { return revInfo{string(e), 0}, nil }

// Base resolves what a branch is compared against: an explicit base, else
// where the branch left main (ForkPoint), else, on main itself, the commit
// the repo adopted andon at (so history from before adoption is not
// judged), else "" for all history. When the branch itself contains the
// adoption commit, the later of the two is used: commits from before
// adoption are not judged on any branch.
func Base(dir, explicit, mainBranch, adoptedAt string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	fork := ForkPoint(dir, "HEAD", mainBranch)
	if fork == "" || fork == strings.TrimSpace(head) {
		return adoptedAt, nil
	}
	if adoptedAt != "" && Contains(dir, adoptedAt) && isAncestor(dir, fork, adoptedAt) {
		return adoptedAt, nil
	}
	return fork, nil
}

// ForkPoint is where rev left the main branch: the newest of its
// merge-bases with the local main and with origin's copy of main. A local
// main that was never pulled is often far behind; measured from it alone,
// every commit merged on origin since would count as the branch's own.
// It is "" when neither is known.
func ForkPoint(dir, rev, mainBranch string) string {
	var newest string
	for _, ref := range []string{mainBranch, mainBranch + "@{upstream}", "refs/remotes/origin/" + mainBranch} {
		if _, err := git(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			continue
		}
		mb, err := git(dir, "merge-base", rev, ref)
		if err != nil {
			continue
		}
		if mb = strings.TrimSpace(mb); newest == "" || isAncestor(dir, newest, mb) {
			newest = mb
		}
	}
	return newest
}

// isAncestor reports whether a is an ancestor of b (or the same commit).
func isAncestor(dir, a, b string) bool {
	cmd := exec.Command("git", "merge-base", "--is-ancestor", a, b)
	cmd.Dir = dir
	return trace.Run(cmd) == nil
}

// Contains reports whether HEAD contains rev (the branch is up to date with it).
func Contains(dir, rev string) bool {
	return isAncestor(dir, rev, "HEAD")
}

// ChangedFiles lists files that differ between base and the tip of ref.
func ChangedFiles(dir, base, ref string) ([]string, error) {
	out, err := git(dir, "diff", "--name-only", base+"..."+ref)
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// Rebase replays HEAD's commits onto onto when git can do it with no
// decisions. A conflict needs someone who knows the code, so the rebase is
// aborted and the branch is left exactly as it was.
func Rebase(dir, onto string) error {
	if dirty, err := git(dir, "status", "--porcelain"); err != nil {
		return err
	} else if strings.TrimSpace(dirty) != "" {
		return fmt.Errorf("the working tree has uncommitted changes; commit or remove them first")
	}
	if _, err := git(dir, "rebase", "-q", onto); err != nil {
		files, _ := git(dir, "diff", "--name-only", "--diff-filter=U")
		if _, abortErr := git(dir, "rebase", "--abort"); abortErr != nil {
			return fmt.Errorf("rebasing onto %s conflicted, and `git rebase --abort` failed, so the branch is mid-rebase; a person must look: %w", onto, abortErr)
		}
		return fmt.Errorf("rebasing onto %s conflicts in %s; that needs a developer (return the issue to building)", onto, strings.Join(strings.Fields(files), ", "))
	}
	return nil
}

// Grep searches the files at the revision in one git grep, for check: the
// matching lines of each file, keyed by path. Binary files are skipped.
func (r *Rev) Grep(ere string) (map[string][]string, error) {
	return GitGrep(r.Dir, r.Rev, ere)
}

// Files lists the files at the revision, for check.
func (r *Rev) Files() ([]string, error) {
	out := make([]string, 0, len(r.files))
	for f := range r.files {
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
}

// GitGrep searches dir's files at rev, or with rev "" the working tree's
// tracked files and the untracked ones git does not ignore, in one git
// grep. It returns the matching lines of each file, keyed by path.
func GitGrep(dir, rev, ere string) (map[string][]string, error) {
	args := []string{"grep", "-I", "-z", "--no-color", "-E", "-e", ere}
	if rev == "" {
		args = append(args, "--untracked")
	} else {
		args = append(args, rev)
	}
	cmd := exec.Command("git", append(args, "--")...)
	cmd.Dir = dir
	out, err := trace.Output(cmd)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return map[string][]string{}, nil // no match
	}
	if err != nil {
		var stderr []byte
		if exit != nil {
			stderr = exit.Stderr
		}
		return nil, trace.Failed(cmd.Args, err, stderr)
	}
	found := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		name, text, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\x00")
		if !ok {
			continue
		}
		if rev != "" {
			name = strings.TrimPrefix(name, rev+":")
		}
		found[name] = append(found[name], text)
	}
	return found, nil
}

// GitFiles lists the working tree's tracked files and the untracked ones
// git does not ignore: the repo, without its build output or dependencies.
func GitFiles(dir string) ([]string, error) {
	listed, err := git(dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	deleted, err := git(dir, "ls-files", "-z", "--deleted") // tracked, but gone from the folder
	if err != nil {
		return nil, err
	}
	gone := map[string]bool{}
	for f := range strings.SplitSeq(deleted, "\x00") {
		gone[f] = true
	}
	var files []string
	for f := range strings.SplitSeq(listed, "\x00") {
		if f != "" && !gone[f] {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return slices.Compact(files), nil
}
