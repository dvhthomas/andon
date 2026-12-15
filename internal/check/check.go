// Package check verifies that a repo's description of itself is still true.
//
// Every rule reads the repo through an fs.FS and returns problems; none of
// them changes anything. A repo passes when Run returns no problems.
package check

import (
	"io/fs"
	"sort"
	"strings"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/glob"
)

// Problem is one thing that is not true.
type Problem struct {
	Rule string
	Path string
	Msg  string
}

func (p Problem) String() string { return p.Rule + ": " + p.Path + ": " + p.Msg }

// Ignored says which of the given repo paths the repo tells git to ignore:
// build output, dependencies, files the app writes as it runs. A doc may
// name such a path though no clean checkout has it.
type Ignored func(paths []string) map[string]bool

// Run applies every rule, treating no path as ignored.
func Run(fsys fs.FS, cfg config.Config) []Problem { return RunWith(fsys, cfg, nil) }

// RunWith applies every rule; a doc reference to a path that ignored reports
// is not a problem. ignored may be nil.
func RunWith(fsys fs.FS, cfg config.Config, ignored Ignored) []Problem {
	var files []string
	for _, f := range listFiles(fsys) {
		if !glob.Any(cfg.Ignore, f) {
			files = append(files, f)
		}
	}
	var out []Problem
	out = append(out, AgentsFiles(fsys, cfg, files)...)
	out = append(out, References(fsys, cfg, files, ignored)...)
	out = append(out, Notes(fsys, cfg, files)...)
	out = append(out, Decisions(fsys, cfg, files)...)
	out = append(out, SpecTrace(fsys, cfg, files)...)
	return out
}

// listFiles returns every file path, slash-separated: a Lister's own list,
// or else a walk skipping VCS and dependency folders.
func listFiles(fsys fs.FS) []string {
	if l, ok := fsys.(Lister); ok {
		if files, err := l.Files(); err == nil {
			sort.Strings(files)
			return files
		}
	}
	var files []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // an unreadable entry is skipped; the check reports on what it can read
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor":
				return fs.SkipDir
			}
			return nil
		}
		files = append(files, p)
		return nil
	})
	sort.Strings(files)
	return files
}

func matching(files, patterns []string) []string {
	var out []string
	for _, f := range files {
		if glob.Any(patterns, f) {
			out = append(out, f)
		}
	}
	return out
}

func exists(files []string, path string) bool {
	i := sort.SearchStrings(files, path)
	return i < len(files) && files[i] == path
}

func existsDir(files []string, dir string) bool {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	i := sort.SearchStrings(files, prefix)
	return i < len(files) && strings.HasPrefix(files[i], prefix)
}

func read(fsys fs.FS, p string) string {
	b, err := fs.ReadFile(fsys, p)
	if err != nil {
		return ""
	}
	return string(b)
}
