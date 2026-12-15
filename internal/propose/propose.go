// Package propose works out andon's settings for a repo from what is in it,
// so the person setting a repo up confirms settings instead of composing
// them. Each value comes with the evidence it was drawn from; where the repo
// gives none, nothing is proposed and the person must say. Only the gate
// command depends on the repo's tools; nothing here needs to know which
// files are code or tests.
package propose

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Setting is one proposed setting: the andon.yaml key, its values, and why.
type Setting struct {
	Key    string
	Values []string
	Why    string
}

// Proposal is the settings init would write for a repo. Red may be empty:
// the red check then runs the gate.
type Proposal struct {
	Gate, Red, Ignore Setting
}

// Settings lists the proposal in the order andon.yaml has them.
func (p Proposal) Settings() []Setting {
	return []Setting{p.Gate, p.Red, p.Ignore}
}

// For proposes settings from the repo's files (slash-separated, relative to
// the root; build output and dependencies already left out) and a way to
// read one. decisions is the decisions folder, which is never ignored even
// though its files are dated.
func For(files []string, read func(string) string, decisions string) Proposal {
	g := gate(files, read)
	return Proposal{
		Gate:   g,
		Red:    red(g, files, read),
		Ignore: ignored(files, decisions),
	}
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

// red is the repo's test-only command, when the gate is its broader check:
// the red check then runs just the tests, so a lint or format failure is
// not taken for a failing test.
func red(g Setting, files []string, read func(string) string) Setting {
	s := Setting{Key: "red"}
	if len(g.Values) != 1 {
		return s
	}
	switch g.Values[0] {
	case "task check":
		for _, tf := range []string{"Taskfile.yml", "Taskfile.yaml", "taskfile.yml"} {
			if slices.Contains(files, tf) && taskLine("test").MatchString(read(tf)) {
				s.Values, s.Why = []string{"task test"}, tf+" has a test task beside the check task the gate runs"
				return s
			}
		}
	case "make check":
		if makeTarget("test").MatchString(read("Makefile")) {
			s.Values, s.Why = []string{"make test"}, "the Makefile has a test target beside the check target the gate runs"
		}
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
