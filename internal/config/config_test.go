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

	write(`{"name":"x","gate":["go test ./..."],"implementation":["*.go"],"tests":["*_test.go"]}`)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Spec != "SPEC.md" || c.AgentsCapBytes == 0 {
		t.Errorf("defaults not applied: %+v", c)
	}

	write(`{"name":"x","implementation":["*.go"],"tests":["*_test.go"]}`)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "gate") {
		t.Errorf("missing gate: got %v", err)
	}
}

func TestKindOfLetsTestsWinOverImplementation(t *testing.T) {
	c := Config{Implementation: []string{"*.go"}, Tests: []string{"*_test.go"}}
	if c.KindOf("main_test.go") != Test {
		t.Error("main_test.go should be a test")
	}
	if c.KindOf("main.go") != Implementation {
		t.Error("main.go should be implementation")
	}
	if c.KindOf("README.md") != Other {
		t.Error("README.md should be other")
	}
}

const minimal = `name: x
gate: [go test ./...]
implementation: ["*.go"]
tests: ["*_test.go"]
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
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "adn init") {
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
