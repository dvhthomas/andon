package scaffold

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/tracker"
)

func opts() Options {
	return Options{Name: "demo", Gate: []string{"true"}, Implementation: []string{"*.go"}, Tests: []string{"*_test.go"}}
}

// A freshly scaffolded repo passes its own checks at once (decision D13).
// spec: B-INIT-01
func TestAScaffoldedRepoPassesItsOwnCheck(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, opts()); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if problems := check.Run(os.DirFS(dir), cfg); len(problems) != 0 {
		t.Fatalf("fresh scaffold has problems: %v", problems)
	}
	if info, err := os.Stat(filepath.Join(dir, ".githooks", "commit-msg")); err != nil || info.Mode()&0o100 == 0 {
		t.Fatalf("commit-msg hook missing or not executable: %v", err)
	}
}

// spec: B-INIT-01
func TestInitNeverOverwritesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	mine := []byte("# mine\n")
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), mine, 0o644); err != nil {
		t.Fatal(err)
	}
	_, skipped, err := Init(dir, opts())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if string(got) != string(mine) || len(skipped) != 1 {
		t.Fatalf("AGENTS.md overwritten or not reported: skipped=%v", skipped)
	}
}

// spec: B-ROLES-01
// spec: B-WORKFLOW-01
func TestInitSpellsOutTheBuiltInRolesAndWorkflow(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, opts()); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Flow().Equal(tracker.Default()) {
		t.Error("the written workflow is not the built-in one")
	}
	builtin := branch.BuiltinLanes(cfg)
	if got := cfg.RoleNames(); len(got) != len(builtin) {
		t.Fatalf("roles %v, want the %d built-in ones", got, len(builtin))
	}
	for name, lane := range builtin {
		r, ok := cfg.Roles[name]
		if !ok {
			t.Fatalf("role %s missing", name)
		}
		if !slices.Equal(r.Write, lane.Write) || !slices.Equal(r.NeverWrite, lane.NeverWrite) {
			t.Errorf("%s: files %v / %v, want %v / %v", name, r.Write, r.NeverWrite, lane.Write, lane.NeverWrite)
		}
		body, err := os.ReadFile(filepath.Join(dir, r.Instructions))
		if err != nil {
			t.Fatal(err)
		}
		if want, _ := BuiltinRole(name); string(body) != string(want) {
			t.Errorf("%s: the written instructions are not the built-in ones", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, cfg.SharedInstructions)); err != nil {
		t.Errorf("shared instructions: %v", err)
	}
}
