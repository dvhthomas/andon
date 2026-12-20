// Package config reads a repo's settings for andon, andon.yaml.
//
// The file is the only thing andon needs to know about a repo: its
// checks, its roles and its workflow. Most fields have a default, so a repo
// states only where it differs. A repo adopted before andon.yaml existed
// may still have andon.json; it is read the same way (JSON is YAML).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/dvhthomas/andon/internal/glob"
	"github.com/dvhthomas/andon/internal/proof"
	"github.com/dvhthomas/andon/internal/tracker"
)

// FileName is the settings file; LegacyFileName is read when it is absent.
const (
	FileName       = "andon.yaml"
	LegacyFileName = "andon.json"
)

// Config is a repo's description of itself.
type Config struct {
	Name string `yaml:"name"`
	// Gate is the list of commands that must all pass. Run once per tree.
	Gate []string `yaml:"gate"`
	// Implementation and Tests are no longer used: what is code is every file
	// that is not Markdown, andon's settings or ignored, and the tests are
	// what the tester committed. They are read so an older andon.yaml loads.
	Implementation []string `yaml:"implementation,omitempty"`
	Tests          []string `yaml:"tests,omitempty"`
	// Spec is the standing spec: what the product must do today.
	Spec string `yaml:"spec"`
	// Docs are scanned for references that must resolve.
	Docs []string `yaml:"docs"`
	// Knowledge holds findings; Decisions holds dated ADRs.
	Knowledge string `yaml:"knowledge"`
	Decisions string `yaml:"decisions"`
	// Optional size limits on the AGENTS.md files; 0 (the default) is none.
	// How much an agent reads is the repo's choice, not a fact andon checks.
	AgentsCapBytes       int `yaml:"agents_cap_bytes,omitempty"`
	NestedAgentsCapBytes int `yaml:"nested_agents_cap_bytes,omitempty"`
	NestedAgentsMax      int `yaml:"nested_agents_max,omitempty"`
	// Ignore lists paths that are data, not part of the repo's description:
	// templates, fixtures, generated output.
	Ignore []string `yaml:"ignore,omitempty"`
	// Main is the branch work merges into.
	Main string `yaml:"main"`
	// Tracker is where issues are kept: github:OWNER/REPO for GitHub
	// Issues, or a folder path. Empty is a folder in git's own directory,
	// shared by every worktree. ANDON_TRACKER overrides it.
	Tracker string `yaml:"tracker,omitempty"`
	// AdoptedAt is the commit the repo adopted andon at. History up to
	// it is not judged by the branch rules.
	AdoptedAt string `yaml:"adopted_at,omitempty"`
	// FailureLine, when set, matches one failing case in gate output, so
	// build passes count failing cases and stop early when the count does
	// not fall. Unset, a failing pass counts its failing command and check
	// problems, and only the pass cap stops a build.
	FailureLine string `yaml:"failure_line,omitempty"`
	// PersonConfirm is how the person confirms their moves: "dialog" (the
	// default), "terminal", "agent", which also lets an agent relay the
	// person's words, or "github", which also takes a comment the person
	// wrote on the issue. See PersonConfirmModes.
	PersonConfirm string `yaml:"person_confirm,omitempty"`
	// PersonGitHub is the person's GitHub login. With person_confirm:
	// github, a comment by this login can confirm their move.
	PersonGitHub string `yaml:"person_github,omitempty"`
	// Red runs the tests when andon checks that a branch's tests fail
	// without its code. Default: the gate.
	Red []string `yaml:"red,omitempty"`
	// Lanes override the built-in roles' files, by role name. Older repos
	// use it; a repo with Roles states the files there instead.
	Lanes map[string]Lane `yaml:"lanes,omitempty"`
	// SharedInstructions is the file every role's brief starts with.
	SharedInstructions string `yaml:"shared_instructions,omitempty"`
	// Roles are the agent roles this repo uses. Empty: the built-in roles,
	// with the instructions built into andon.
	Roles map[string]Role `yaml:"roles,omitempty"`
	// Workflow is the repo's workflow. Absent: the built-in one.
	Workflow *tracker.Workflow `yaml:"workflow,omitempty"`
	// Approvals are the person states where the person approves. Absent:
	// the workflow's own (the built-in one: spec-review alone).
	Approvals *[]string `yaml:"approvals,omitempty"`
	// Prove says how to run one spec item's tests on their own, by test
	// file pattern, for the per-item proof.
	Prove []proof.Rule `yaml:"prove,omitempty"`
	// Challengers are the roles that challenge each spec before the person
	// sees it. Absent: architect, tester and reviewer.
	Challengers []string `yaml:"challengers,omitempty"`
	// MinQuestions is how many recorded answers from the person a spec needs
	// before review. Absent: 3.
	MinQuestions *int `yaml:"min_questions,omitempty"`
}

// ChallengerRoles are the roles that challenge each spec.
func (c Config) ChallengerRoles() []string {
	if c.Challengers == nil {
		return []string{"architect", "tester", "reviewer"}
	}
	return c.Challengers
}

// Questions is how many recorded answers a spec needs before review.
func (c Config) Questions() int {
	if c.MinQuestions == nil {
		return 3
	}
	return *c.MinQuestions
}

// Lane is what a role may write.
type Lane struct {
	Write      []string `yaml:"write"`
	NeverWrite []string `yaml:"never_write,omitempty"`
}

// Role is one agent role: its instructions file and the files it may change.
type Role struct {
	Instructions string   `yaml:"instructions"`
	Write        []string `yaml:"write"`
	NeverWrite   []string `yaml:"never_write,omitempty"`
}

// RoleNames lists the repo's agent roles, sorted; "person" is not one.
func (c Config) RoleNames() []string {
	if len(c.Roles) == 0 {
		return []string{"architect", "developer", "pm", "reviewer", "tester"}
	}
	names := make([]string, 0, len(c.Roles))
	for n := range c.Roles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Flow is the repo's workflow, ready to use: its own, or the built-in one.
func (c Config) Flow() tracker.Workflow {
	w := tracker.Default()
	if c.Workflow != nil {
		w = *c.Workflow
	}
	if c.Approvals != nil {
		w.Approvals = slices.Clone(*c.Approvals)
		w = w.WithActors()
	}
	return w
}

// PersonConfirmModes are the values person_confirm may take.
var PersonConfirmModes = []string{"dialog", "terminal", "agent", "github"}

// githubLogin is what GitHub allows in a user name.
var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

// Confirm is how the person confirms a move: PersonConfirm, or "dialog".
func (c Config) Confirm() string {
	if c.PersonConfirm == "" {
		return "dialog"
	}
	return c.PersonConfirm
}

// Defaults are the values a repo gets for every field it leaves out.
func Defaults() Config {
	return Config{
		Spec:      "SPEC.md",
		Docs:      []string{"AGENTS.md", "**/AGENTS.md", "SPEC.md", "docs/**/*.md", ".specify/memory/*.md"},
		Knowledge: "docs/knowledge",
		Decisions: "docs/adr",
		Ignore:    []string{"**/testdata/**"},
		Main:      "main",
	}
}

// Load reads andon.yaml (or an older andon.json) from root, fills in
// defaults, and checks that the roles and workflow can work.
func Load(root string) (Config, error) {
	if _, err := os.Stat(filepath.Join(root, LegacyFileName)); err == nil {
		if _, err := os.Stat(filepath.Join(root, FileName)); err == nil {
			return Config{}, fmt.Errorf("both %s and %s exist, so settings in %s would be ignored; copy any you still need into %s, then delete %s",
				FileName, LegacyFileName, LegacyFileName, FileName, LegacyFileName)
		}
	}
	name := FileName
	raw, err := os.ReadFile(filepath.Join(root, name))
	if errors.Is(err, os.ErrNotExist) {
		name = LegacyFileName
		raw, err = os.ReadFile(filepath.Join(root, name))
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("read %s: no %s here; run `andon init` to create one", FileName, FileName)
		}
	}
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", name, err)
	}
	c, err := Parse(raw)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", name, err)
	}
	return c, nil
}

// Parse reads settings from bytes. A key andon does not know is an
// error, so a typo is not silently ignored.
func Parse(raw []byte) (Config, error) {
	c := Defaults()
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, err
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	if c.Workflow != nil {
		w, err := c.Workflow.Ready(c.RoleNames())
		if err != nil {
			return Config{}, err
		}
		c.Workflow = &w
	}
	if c.Approvals != nil {
		if _, err := c.Flow().Ready(c.RoleNames()); err != nil {
			return Config{}, err
		}
	}
	return c, nil
}

// Validate reports the first missing field a repo must state itself.
func (c Config) Validate() error {
	if repo, ok := strings.CutPrefix(c.Tracker, "github:"); ok {
		if owner, name, ok := strings.Cut(repo, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("%s: tracker %q names no GitHub repository: after github: it needs OWNER/REPO, e.g. github:my-org/my-app", FileName, c.Tracker)
		}
	}
	if c.PersonConfirm != "" && !slices.Contains(PersonConfirmModes, c.PersonConfirm) {
		return fmt.Errorf("%s: person_confirm is %q; it must be one of %s", FileName, c.PersonConfirm, strings.Join(PersonConfirmModes, ", "))
	}
	if c.PersonGitHub != "" && !githubLogin.MatchString(c.PersonGitHub) {
		return fmt.Errorf("%s: person_github %q is not a GitHub login: write it without @, e.g. person_github: octocat", FileName, c.PersonGitHub)
	}
	if c.PersonConfirm == "github" && c.PersonGitHub == "" {
		return fmt.Errorf("%s: person_confirm: github takes the person's comments on an issue, so person_github must name their GitHub login, e.g. person_github: octocat", FileName)
	}
	if c.PersonGitHub != "" && !strings.HasPrefix(c.Tracker, "github:") {
		return fmt.Errorf("%s: person_github lets the person approve with comments on GitHub issues, so it needs tracker: github:OWNER/REPO", FileName)
	}
	switch {
	case c.Name == "":
		return fmt.Errorf("%s: name is required", FileName)
	case len(c.Gate) == 0:
		return fmt.Errorf("%s: gate needs at least one command", FileName)
	}
	for i, r := range c.Prove {
		switch {
		case len(r.Tests) == 0:
			return fmt.Errorf("%s: prove rule %d names no test files under tests", FileName, i+1)
		case !strings.Contains(r.Run, "{files}") && !strings.Contains(r.Run, "{dirs}"):
			return fmt.Errorf("%s: prove rule %d runs %q, which does not name {files} or {dirs}, so it would run every test instead of one item's", FileName, i+1, r.Run)
		}
	}
	for _, role := range c.Challengers {
		if !slices.Contains(c.RoleNames(), role) {
			return fmt.Errorf("%s: challengers names %q, which is not one of the roles %v", FileName, role, c.RoleNames())
		}
	}
	if c.MinQuestions != nil && *c.MinQuestions < 0 {
		return fmt.Errorf("%s: min_questions cannot be negative", FileName)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Roles)) { // sorted, so the same problem is named every run
		r := c.Roles[name]
		switch {
		case name == "person":
			return fmt.Errorf("roles: person is the human and is built in; do not list it")
		case r.Instructions == "":
			return fmt.Errorf("roles: %s needs an instructions file", name)
		case len(r.Write) == 0:
			return fmt.Errorf("roles: %s needs at least one pattern under write", name)
		}
	}
	return nil
}

// SettingsPaths are andon's own files in a repo: its settings, the role
// instructions and the git hooks. They belong to the person.
var SettingsPaths = []string{FileName, LegacyFileName, "andon/**", ".githooks/**"}

// Kind classifies a repo path.
type Kind int

// The kinds of path.
const (
	Other Kind = iota // a doc (Markdown), andon's settings, or an ignored path
	Code              // everything else: source, tests, scripts, build files
)

func (k Kind) String() string {
	if k == Code {
		return "code"
	}
	return "other"
}

// KindOf classifies path. Which code is a test is not decided by its name:
// on a branch, the tests are what the tester committed.
func (c Config) KindOf(path string) Kind {
	switch {
	case strings.HasSuffix(path, ".md"), glob.Any(SettingsPaths, path), glob.Any(c.Ignore, path):
		return Other
	}
	return Code
}
