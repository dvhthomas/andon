package propose

import (
	"slices"
	"strings"
	"testing"
)

func repo(files map[string]string) ([]string, func(string) string) {
	var list []string
	for f := range files {
		list = append(list, f)
	}
	slices.Sort(list)
	return list, func(p string) string { return files[p] }
}

// spec: B-INIT-05
func TestAGoAndSvelteAppGetsItsSettingsFromWhatIsThere(t *testing.T) {
	files, read := repo(map[string]string{
		"Taskfile.yml":                          "version: '3'\ntasks:\n  test:\n    cmds: [go test ./...]\n  check:\n    deps: [test]\n",
		"go.mod":                                "module x\n",
		"main.go":                               "",
		"cmd/root.go":                           "",
		"web/server.go":                         "",
		"web/server_test.go":                    "",
		"web/frontend/package.json":             `{"scripts":{"test":"vitest"}}`,
		"web/frontend/src/lib/a.ts":             "",
		"web/frontend/src/lib/a.test.ts":        "",
		"web/frontend/src/lib/B.svelte":         "",
		"web/frontend/e2e/flow.test.ts":         "",
		"web/frontend/e2e/global-setup.ts":      "",
		"docs/plans/2026-04-07-001-plan.md":     "",
		"docs/plans/2026-04-08-001-plan.md":     "",
		"docs/adr/2026-01-01-choice.md":         "",
		"docs/ops/runbook.md":                   "",
		"docs/solutions/a-lesson-2026-04-11.md": "",
	})
	p := For(files, read, "docs/adr")
	want := map[string][]string{
		"gate":   {"task check"},
		"red":    {"task test"},
		"ignore": {"**/testdata/**", "docs/plans/**"},
	}
	for _, s := range p.Settings() {
		if !slices.Equal(s.Values, want[s.Key]) {
			t.Errorf("%s: got %q, want %q", s.Key, s.Values, want[s.Key])
		}
		if s.Why == "" {
			t.Errorf("%s: no reason given; the person needs to see where each value came from", s.Key)
		}
	}
	if !strings.Contains(p.Gate.Why, "Taskfile.yml") {
		t.Errorf("the gate's reason should name the file it came from: %q", p.Gate.Why)
	}
}

// spec: B-INIT-05
func TestAPlainGoModuleGetsGoSettings(t *testing.T) {
	files, read := repo(map[string]string{"go.mod": "module x\n", "a.go": "", "a_test.go": "", "internal/x/testdata/in.go": ""})
	p := For(files, read, "docs/adr")
	if !slices.Equal(p.Gate.Values, []string{"go vet ./...", "go test ./..."}) || len(p.Red.Values) != 0 {
		t.Errorf("gate %q, red %q: a Go module's gate is its tests, so red needs nothing of its own", p.Gate.Values, p.Red.Values)
	}
}

// spec: B-INIT-05
func TestNothingIsGuessedWhereTheRepoGivesNoEvidence(t *testing.T) {
	files, read := repo(map[string]string{"README.md": "", "notes.txt": ""})
	p := For(files, read, "docs/adr")
	if len(p.Gate.Values) != 0 || len(p.Red.Values) != 0 {
		t.Fatalf("proposed settings with no evidence: %+v", p)
	}
}

// spec: B-INIT-05
func TestAMakefileGateIsFound(t *testing.T) {
	files, read := repo(map[string]string{"Makefile": "build:\n\tgo build\ntest:\n\tgo test ./...\n", "go.mod": "", "a.go": ""})
	if got := For(files, read, "docs/adr").Gate.Values; !slices.Equal(got, []string{"make test"}) {
		t.Errorf("gate: got %q", got)
	}
	files, read = repo(map[string]string{"Makefile": "check: lint test\nlint:\n\tgolangci-lint run\ntest:\n\tgo test ./...\n"})
	p := For(files, read, "docs/adr")
	if !slices.Equal(p.Gate.Values, []string{"make check"}) || !slices.Equal(p.Red.Values, []string{"make test"}) {
		t.Errorf("gate %q, red %q", p.Gate.Values, p.Red.Values)
	}
}
