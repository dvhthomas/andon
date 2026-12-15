// Package propose works out andon's settings for a repo from what is in it,
// so the person setting a repo up confirms settings instead of composing
// them. Each value comes with the evidence it was drawn from; where the repo
// gives none, nothing is proposed and the person must say.
package propose

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/dvhthomas/andon/internal/glob"
)

// Setting is one proposed setting: the andon.yaml key, its values, and why.
type Setting struct {
	Key    string
	Values []string
	Why    string
}

// Proposal is the settings init would write for a repo.
type Proposal struct {
	Gate, Implementation, Tests, Ignore Setting
}

// Settings lists the proposal in the order andon.yaml has them.
func (p Proposal) Settings() []Setting {
	return []Setting{p.Gate, p.Implementation, p.Tests, p.Ignore}
}

// For proposes settings from the repo's files (slash-separated, relative to
// the root; build output and dependencies already left out) and a way to
// read one. decisions is the decisions folder, which is never ignored even
// though its files are dated.
func For(files []string, read func(string) string, decisions string) Proposal {
	ignore := ignored(files, decisions)
	var live []string
	for _, f := range files {
		if !glob.Any(ignore.Values, f) {
			live = append(live, f)
		}
	}
	p := Proposal{
		Gate:           gate(files, read),
		Implementation: implementation(live),
		Tests:          tests(live),
		Ignore:         ignore,
	}
	// A new Go module with no code yet still says what its code will be.
	if slices.Contains(files, "go.mod") {
		if len(p.Implementation.Values) == 0 {
			p.Implementation.Values, p.Implementation.Why = []string{"**/*.go"}, "go.mod at the root, no code yet"
		}
		if len(p.Tests.Values) == 0 {
			p.Tests.Values, p.Tests.Why = []string{"**/*_test.go"}, "go.mod at the root, no tests yet"
		}
	}
	return p
}

// taskLine finds a top-level task in a Taskfile, indented under tasks:.
func taskLine(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `:\s*$`)
}

// makeTarget finds a target in a Makefile.
func makeTarget(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `:`)
}

// gate prefers the repo's own all-in-one command (a check, then a test
// target) over a language default, since the repo already says what passing
// means.
func gate(files []string, read func(string) string) Setting {
	s := Setting{Key: "gate"}
	for _, tf := range []string{"Taskfile.yml", "Taskfile.yaml", "taskfile.yml"} {
		if !slices.Contains(files, tf) {
			continue
		}
		for _, task := range []string{"check", "test"} {
			if taskLine(task).MatchString(read(tf)) {
				s.Values, s.Why = []string{"task " + task}, tf+" has a "+task+" task"
				return s
			}
		}
	}
	if slices.Contains(files, "Makefile") {
		for _, target := range []string{"check", "test"} {
			if makeTarget(target).MatchString(read("Makefile")) {
				s.Values, s.Why = []string{"make " + target}, "the Makefile has a "+target+" target"
				return s
			}
		}
	}
	switch {
	case slices.Contains(files, "go.mod"):
		s.Values, s.Why = []string{"go vet ./...", "go test ./..."}, "go.mod at the root and no Taskfile or Makefile test"
	case slices.Contains(files, "package.json") && strings.Contains(read("package.json"), `"test"`):
		s.Values, s.Why = []string{"npm test"}, "package.json has a test script"
	case slices.Contains(files, "Cargo.toml"):
		s.Values, s.Why = []string{"cargo test"}, "Cargo.toml at the root"
	}
	return s
}

// sourceExts are the extensions counted as product code, in the order they
// are proposed.
var sourceExts = []string{".go", ".ts", ".tsx", ".js", ".jsx", ".svelte", ".vue", ".py", ".rs", ".rb", ".java", ".kt", ".swift", ".c", ".cc", ".cpp", ".cs"}

func implementation(files []string) Setting {
	s := Setting{Key: "implementation"}
	var counts []string
	for _, ext := range sourceExts {
		n := 0
		for _, f := range files {
			if path.Ext(f) == ext && !strings.HasSuffix(f, ".d.ts") {
				n++
			}
		}
		if n > 0 {
			s.Values = append(s.Values, "**/*"+ext)
			counts = append(counts, fmt.Sprintf("%d %s", n, ext))
		}
	}
	if len(counts) > 0 {
		s.Why = "files found: " + strings.Join(counts, ", ")
	}
	return s
}

// testNames are the file-name forms test runners use.
var testNames = []string{"**/*_test.go", "**/*.test.ts", "**/*.spec.ts", "**/*.test.tsx", "**/*.spec.tsx", "**/*.test.js", "**/*.spec.js", "**/test_*.py", "**/*_test.py", "**/*_spec.rb"}

// testDirs are folder names whose whole content is test code, helpers
// included.
var testDirs = []string{"e2e", "__tests__", "tests"}

func tests(files []string) Setting {
	s := Setting{Key: "tests"}
	var counts []string
	for _, pattern := range testNames {
		n := 0
		for _, f := range files {
			if glob.Match(pattern, f) {
				n++
			}
		}
		if n > 0 {
			s.Values = append(s.Values, pattern)
			counts = append(counts, fmt.Sprintf("%d %s", n, strings.TrimPrefix(pattern, "**/")))
		}
	}
	var dirs []string
	for _, f := range files {
		parts := strings.Split(f, "/")
		for i, part := range parts[:len(parts)-1] {
			if slices.Contains(testDirs, part) {
				dir := strings.Join(parts[:i+1], "/")
				if !slices.Contains(dirs, dir) {
					dirs = append(dirs, dir)
				}
				break // the outermost test folder covers the rest
			}
		}
	}
	for _, d := range dirs {
		s.Values = append(s.Values, d+"/**")
		counts = append(counts, "the "+d+" folder")
	}
	if len(counts) > 0 {
		s.Why = "found: " + strings.Join(counts, ", ")
	}
	return s
}

var datedName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// ignored adds to the default any docs folder whose every file is named
// with a date: plans, reports and brainstorms record what was true then, so
// the paths they name need not exist now.
func ignored(files []string, decisions string) Setting {
	s := Setting{Key: "ignore", Values: []string{"**/testdata/**"}, Why: "test fixtures (the default)"}
	byDir := map[string][]string{}
	var dirs []string
	for _, f := range files {
		parts := strings.Split(f, "/")
		if len(parts) < 3 || parts[0] != "docs" {
			continue
		}
		dir := "docs/" + parts[1] // a whole folder under docs, nested files included
		if dir == decisions {
			continue
		}
		if _, seen := byDir[dir]; !seen {
			dirs = append(dirs, dir)
		}
		byDir[dir] = append(byDir[dir], path.Base(f))
	}
	var dated []string
	for _, dir := range dirs {
		if !slices.ContainsFunc(byDir[dir], func(name string) bool { return !datedName.MatchString(name) }) {
			s.Values = append(s.Values, dir+"/**")
			dated = append(dated, dir)
		}
	}
	if len(dated) > 0 {
		s.Why += "; " + strings.Join(dated, ", ") + ": every file is dated, a record of the past"
	}
	return s
}
