package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/tracker"
)

func TestLoadFillsDefaultsAndRequiresWhatOnlyTheRepoKnows(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(`{"name":"x","gate":["go test ./..."]}`)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Spec != "SPEC.md" || c.Knowledge == "" {
		t.Errorf("defaults not applied: %+v", c)
	}

	write(`{"name":"x"}`)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "gate") {
		t.Errorf("missing gate: got %v", err)
	}
}

// spec: B-CODE-01
func TestEverythingButDocsSettingsAndIgnoredPathsIsCode(t *testing.T) {
	c := Defaults()
	c.Ignore = []string{"vendor/**"}
	for path, want := range map[string]Kind{
		"main.go":                  Code,
		"web/src/App.svelte":       Code,
		"web/src/a.test.ts":        Code,
		"scripts/release.sh":       Code,
		"Taskfile.yml":             Code,
		"README.md":                Other,
		"docs/knowledge/x.md":      Other,
		"andon.yaml":               Other,
		"andon/roles/developer.md": Other,
		".githooks/pre-push":       Other,
		"vendor/lib/x.go":          Other,
	} {
		if got := c.KindOf(path); got != want {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
	}
}

// spec: B-CODE-01
func TestAnOlderRepoThatListsCodeAndTestPatternsStillLoads(t *testing.T) {
	c, err := Parse([]byte("name: x\ngate: [go test ./...]\nimplementation: [\"*.go\"]\ntests: [\"*_test.go\"]\n"))
	if err != nil {
		t.Fatalf("an andon.yaml from before the patterns were dropped must still load: %v", err)
	}
	if c.KindOf("README.md") != Other || c.KindOf("main_test.go") != Code {
		t.Error("the old patterns should no longer decide what is code")
	}
}

const minimal = `name: x
gate: [go test ./...]
`

// spec: B-CONFIG-01
func TestAndonYAMLIsReadAndATypoIsAnError(t *testing.T) {
	c, err := Parse([]byte(minimal))
	if err != nil || c.Name != "x" || !c.Flow().Equal(tracker.Default()) {
		t.Fatalf("minimal: %+v, %v", c, err)
	}
	if _, err := Parse([]byte(minimal + "gates: [make]\n")); err == nil || !strings.Contains(err.Error(), "gates") {
		t.Fatalf("an unknown key was accepted: %v", err)
	}
}

// spec: B-CONFIG-01
func TestAnOlderRepoWithAndonJSONStillLoads(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LegacyFileName), []byte(`{"name":"old","gate":["true"],"implementation":["*.go"],"tests":["*_test.go"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(dir); err != nil || c.Name != "old" {
		t.Fatalf("got %+v, %v", c, err)
	}
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "andon init") {
		t.Fatalf("no settings file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(minimal), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "delete andon.json") {
		t.Fatalf("both files: %v", err)
	}
}

// spec: B-WORKFLOW-01
func TestAWorkflowThatCannotWorkIsRefusedWhenRead(t *testing.T) {
	bad := minimal + `roles:
  pm: {instructions: andon/roles/pm.md, write: [SPEC.md]}
workflow:
  start: {feature: proposed}
  build_state: proposed
  max_returns: 1
  max_passes: 1
  states:
    proposed: {role: pm, means: new}
    stuck: {role: pm, means: nothing leaves here}
  moves:
    - {from: proposed, to: stuck}
`
	if _, err := Parse([]byte(bad)); err == nil || !strings.Contains(err.Error(), "no move leaves stuck") {
		t.Fatalf("got %v", err)
	}
}

// spec: B-CONFIG-01
func TestEachMissingSettingIsNamedSoThePersonCanFixIt(t *testing.T) {
	ok := Config{Name: "x", Gate: []string{"true"}}
	role := func(instr string, write ...string) Role { return Role{Instructions: instr, Write: write} }
	for _, tc := range []struct {
		name string
		edit func(*Config)
		want string // "" means valid
	}{
		{"complete", func(*Config) {}, ""},
		{"no name", func(c *Config) { c.Name = "" }, "name is required"},
		{"no gate", func(c *Config) { c.Gate = nil }, "gate needs at least one command"},
		{"person listed as a role", func(c *Config) { c.Roles = map[string]Role{"person": role("p.md", "**")} }, "person is the human and is built in"},
		{"role with no instructions", func(c *Config) { c.Roles = map[string]Role{"designer": role("", "docs/**")} }, "designer needs an instructions file"},
		{"role with no lane", func(c *Config) { c.Roles = map[string]Role{"designer": role("d.md")} }, "designer needs at least one pattern under write"},
		// Several bad roles: the same one is named on every run.
		{"several bad roles", func(c *Config) {
			c.Roles = map[string]Role{"zeta": role(""), "alpha": role(""), "mid": role("")}
		}, "roles: alpha needs"},
		// spec: I-PERSON-03
		{"github confirmation", func(c *Config) {
			c.PersonConfirm, c.PersonGitHub, c.Tracker = "github", "dvhthomas", "github:CalcMark/cmw"
		}, ""},
		{"github confirmation names no person", func(c *Config) {
			c.PersonConfirm, c.Tracker = "github", "github:CalcMark/cmw"
		}, "person_github"},
		{"github confirmation without GitHub issues", func(c *Config) {
			c.PersonConfirm, c.PersonGitHub = "github", "dvhthomas"
		}, "tracker: github:OWNER/REPO"},
		{"a person login that is not a GitHub login", func(c *Config) {
			c.PersonConfirm, c.PersonGitHub, c.Tracker = "github", "@dvh thomas", "github:CalcMark/cmw"
		}, "is not a GitHub login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 { // map order differs between runs; the answer must not
				c := ok
				tc.edit(&c)
				err := c.Validate()
				if tc.want == "" && err != nil {
					t.Fatalf("a complete config was refused: %v", err)
				}
				if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
					t.Fatalf("want an error containing %q, got %v", tc.want, err)
				}
			}
		})
	}
}

// spec: B-WORKFLOW-03
func TestAndonYAMLChoosesThePersonsApprovals(t *testing.T) {
	c, err := Parse([]byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Flow().Next("merge-ready"); got != "reviewer" {
		t.Fatalf("by default merge-ready is %s's turn, want the reviewer's", got)
	}
	c, err = Parse([]byte(minimal + "approvals: [spec-review, merge-ready]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Flow().Next("merge-ready"); got != "person" {
		t.Fatalf("approvals lists merge-ready, yet it is %s's turn", got)
	}
	if _, err := Parse([]byte(minimal + "approvals: [building]\n")); err == nil || !strings.Contains(err.Error(), "approvals: building") {
		t.Fatalf("an approval of an agent's state was accepted: %v", err)
	}
}

// spec: B-PROOF-01
func TestProveRulesAreReadAndChecked(t *testing.T) {
	c, err := Parse([]byte("name: x\ngate: [\"true\"]\nprove:\n  - tests: [\"**/*_test.go\"]\n    run: \"go test {dirs}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Prove) != 1 || c.Prove[0].Run != "go test {dirs}" {
		t.Fatalf("prove = %+v", c.Prove)
	}
	if _, err := Parse([]byte("name: x\ngate: [\"true\"]\nprove:\n  - tests: [\"**/*_test.go\"]\n    run: \"go test ./...\"\n")); err == nil {
		t.Fatal("a prove rule that runs every test, not the item's, was accepted")
	}
}

// spec: B-SPECQ-01
func TestChallengersAndQuestionsHaveDefaults(t *testing.T) {
	c, err := Parse([]byte("name: x\ngate: [\"true\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.ChallengerRoles(); strings.Join(got, ",") != "architect,tester,reviewer" || c.Questions() != 3 {
		t.Fatalf("challengers %v, questions %d", got, c.Questions())
	}
	c, err = Parse([]byte("name: x\ngate: [\"true\"]\nchallengers: [tester]\nmin_questions: 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.ChallengerRoles(); strings.Join(got, ",") != "tester" || c.Questions() != 1 {
		t.Fatalf("challengers %v, questions %d", got, c.Questions())
	}
	if _, err := Parse([]byte("name: x\ngate: [\"true\"]\nchallengers: [nobody]\n")); err == nil {
		t.Fatal("an unknown challenger role was accepted")
	}
}
