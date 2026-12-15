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
	"slices"
	"sort"

	"go.yaml.in/yaml/v3"

	"github.com/dvhthomas/andon/internal/glob"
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
	// Implementation paths are the product's code: the red check lays the
	// tests over the code's starting point, and the branch rules ask a code
	// change for a spec decision.
	Implementation []string `yaml:"implementation"`
	// Tests cite spec IDs; a path matching both lists is a test.
	Tests []string `yaml:"tests"`
	// Spec is the standing spec: what the product must do today.
	Spec string `yaml:"spec"`
	// Docs are scanned for references that must resolve.
	Docs []string `yaml:"docs"`
	// Knowledge holds findings; Decisions holds dated ADRs.
	Knowledge string `yaml:"knowledge"`
	Decisions string `yaml:"decisions"`
	// Caps keep the always-loaded context small.
	AgentsCapBytes       int `yaml:"agents_cap_bytes"`
	NestedAgentsCapBytes int `yaml:"nested_agents_cap_bytes"`
	NestedAgentsMax      int `yaml:"nested_agents_max"`
	// Ignore lists paths that are data, not part of the repo's description:
	// templates, fixtures, generated output.
	Ignore []string `yaml:"ignore,omitempty"`
	// Main is the branch work merges into.
	Main string `yaml:"main"`
	// AdoptedAt is the commit the repo adopted andon at. History up to
	// it is not judged by the branch rules.
	AdoptedAt string `yaml:"adopted_at,omitempty"`
	// FailureLine matches one failing case in gate output; build passes
	// count these to tell progress from churn.
	FailureLine string `yaml:"failure_line"`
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
	if c.Workflow == nil {
		return tracker.Default()
	}
	return *c.Workflow
}

// Defaults are the values a repo gets for every field it leaves out.
func Defaults() Config {
	return Config{
		Spec:                 "SPEC.md",
		Docs:                 []string{"AGENTS.md", "**/AGENTS.md", "SPEC.md", "docs/**/*.md", ".specify/memory/*.md"},
		Knowledge:            "docs/knowledge",
		Decisions:            "docs/adr",
		AgentsCapBytes:       8000,
		NestedAgentsCapBytes: 1500,
		NestedAgentsMax:      5,
		Ignore:               []string{"**/testdata/**"},
		Main:                 "main",
		FailureLine:          `(?m)^\s+\S+_test\.go:\d+:|^--- FAIL|^FAIL\s`,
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
			return Config{}, fmt.Errorf("read %s: no %s here; run `adn init` to create one", FileName, FileName)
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
	return c, nil
}

// Validate reports the first missing field a repo must state itself.
func (c Config) Validate() error {
	switch {
	case c.Name == "":
		return fmt.Errorf("%s: name is required", FileName)
	case len(c.Gate) == 0:
		return fmt.Errorf("%s: gate needs at least one command", FileName)
	case len(c.Implementation) == 0:
		return fmt.Errorf("%s: implementation paths are required (the red check and the branch rules use them to tell code from tests)", FileName)
	case len(c.Tests) == 0:
		return fmt.Errorf("%s: test paths are required", FileName)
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

// Kind classifies a repo path.
type Kind int

// The kinds of path, from the implementation and tests patterns.
const (
	Other          Kind = iota // neither code nor a test: docs, settings, data
	Test                       // matches a tests pattern
	Implementation             // matches an implementation pattern and no tests pattern
)

// KindOf classifies path. Tests win over implementation, so `*.go` and
// `*_test.go` can both be listed.
func (c Config) KindOf(path string) Kind {
	switch {
	case glob.Any(c.Tests, path):
		return Test
	case glob.Any(c.Implementation, path):
		return Implementation
	}
	return Other
}
