package scaffold

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/tracker"
)

func opts() Options {
	return Options{Name: "demo", Gate: []string{"true"}}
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

// The role files a maintainer finds at the top of andon's own repo are the
// ones the binary holds and init writes.
// spec: B-ROLES-03
func TestBuiltinRolesAreTheFilesInTheTopLevelRolesFolder(t *testing.T) {
	source := filepath.Join("..", "..", "roles")
	want := []string{"common.md"}
	for role := range branch.BuiltinLanes(config.Defaults()) {
		want = append(want, role+".md")
	}
	slices.Sort(want)

	dir := t.TempDir()
	if _, _, err := Init(dir, opts()); err != nil {
		t.Fatal(err)
	}
	for place, folder := range map[string]string{"andon's roles/": source, "the repo init wrote": filepath.Join(dir, RolesDir)} {
		entries, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e.Name())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s holds %v, want %v", place, got, want)
		}
	}
	for _, file := range want {
		body, err := os.ReadFile(filepath.Join(source, file))
		if err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(filepath.Join(dir, RolesDir, file))
		if string(written) != string(body) {
			t.Errorf("init wrote a %s that differs from roles/%s", file, file)
		}
		if builtin, err := BuiltinRole(strings.TrimSuffix(file, ".md")); err != nil || string(builtin) != string(body) {
			t.Errorf("the built-in %s differs from roles/%s (%v)", file, file, err)
		}
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "](roles/)") {
		t.Error("the README does not link to roles/")
	}
}
