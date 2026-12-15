package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/config"
)

// spec: B-GUARD-01
func TestGuardKeepsAgentsOutOfThePersonsFiles(t *testing.T) {
	root := t.TempDir()
	cfg := config.Defaults()
	cfg.Tests = []string{"tests/**"}
	cases := []struct {
		name, role string
		call       toolCall
		refused    string // "" when allowed
	}{
		{"settings", "", toolCall{Paths: []string{"andon.yaml"}, Dir: root}, "person's own file"},
		{"role instructions, absolute", "", toolCall{Paths: []string{filepath.Join(root, "andon/roles/tester.md")}}, "person's own file"},
		{"hooks", "developer", toolCall{Paths: []string{".githooks/commit-msg"}, Dir: root}, "person's own file"},
		{"code, any agent", "", toolCall{Paths: []string{"src/app.go"}, Dir: root}, ""},
		{"the spec, the tester", "tester", toolCall{Paths: []string{"SPEC.md"}, Dir: root}, "outside the tester role's lane"},
		{"a test, the tester", "tester", toolCall{Paths: []string{"tests/app_test.sh"}, Dir: root}, ""},
		{"outside the repo", "", toolCall{Paths: []string{filepath.Join(t.TempDir(), "andon.yaml")}}, ""},
		{"skipping the hooks", "", toolCall{Command: "git commit --no-verify -m x"}, "without the repo's git hooks"},
		{"skipping them, short", "", toolCall{Command: "git commit -nm x"}, "without the repo's git hooks"},
		{"other hooks", "", toolCall{Command: "git -c core.hooksPath=/dev/null commit -m x"}, "without the repo's git hooks"},
		{"an ordinary commit", "", toolCall{Command: "git commit -am 'fix -m parsing'"}, ""},
	}
	for _, c := range cases {
		problems := strings.Join(guardProblems(cfg, root, c.role, c.call), "; ")
		if c.refused == "" && problems != "" {
			t.Errorf("%s: refused: %s", c.name, problems)
		}
		if c.refused != "" && !strings.Contains(problems, c.refused) {
			t.Errorf("%s: want a refusal saying %q, got %q", c.name, c.refused, problems)
		}
	}
}

// spec: B-GUARD-01
func TestGuardReadsAHarnessToolCall(t *testing.T) {
	in := `{"tool_name":"Edit","cwd":"/r","tool_input":{"file_path":"/r/andon.yaml","old_string":"a"}}`
	c, err := readToolCall(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Paths) != 1 || c.Paths[0] != "/r/andon.yaml" || c.Dir != "/r" {
		t.Fatalf("got %+v", c)
	}
	c, _ = readToolCall(strings.NewReader(`{"tool_input":{"command":"git commit --no-verify"}}`))
	if !strings.Contains(c.Command, "--no-verify") {
		t.Fatalf("the shell command was not read: %+v", c)
	}
}

// spec: B-GUARD-01
func TestGuardRefusesWithExitCodeTwo(t *testing.T) {
	labRepo(t)
	err := run([]string{"guard", "andon.yaml"})
	if err == nil || !strings.Contains(err.Error(), "person's own file") {
		t.Fatalf("got %v", err)
	}
	if _, ok := errors.AsType[refusal](err); !ok {
		t.Fatalf("a refusal must exit 2, the code harnesses read as blocking: %T", err)
	}
	if err := run([]string{"guard", "README.md"}); err != nil {
		t.Fatalf("an allowed path was refused: %v", err)
	}
	chdir(t, t.TempDir())
	if err := run([]string{"guard", "andon.yaml"}); err != nil {
		t.Fatalf("outside an andon repo, guard has nothing to keep: %v", err)
	}
}

// spec: I-PERSON-02
func TestAPersonCommitToTheSettingsNeedsThePersonAtATerminal(t *testing.T) {
	labRepo(t)
	if err := os.WriteFile("andon.yaml", []byte(readFile(t, "andon.yaml")+"\n# changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ".", "add", "andon.yaml")
	msgFile := filepath.Join(t.TempDir(), "msg")
	write := func() {
		if err := os.WriteFile(msgFile, []byte("Change the settings\n\nRole: person\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	answer := func(typed string, err error) {
		old := askAtTerminal
		askAtTerminal = func(string) (string, error) { return typed, err }
		t.Cleanup(func() { askAtTerminal = old })
	}

	write()
	answer("", errNoTerminal)
	if err := cmdHook([]string{msgFile}); err == nil || !strings.Contains(err.Error(), "needs the person to confirm it at a terminal") {
		t.Fatalf("an agent's shell, with no terminal, committed the settings as person: %v", err)
	}
	t.Setenv("ANDON_ACT_FOR_PERSON", "testing andon with nobody here")
	if err := cmdHook([]string{msgFile}); err == nil {
		t.Fatal("ANDON_ACT_FOR_PERSON got a settings commit past the person")
	}
	answer("no", nil)
	if err := cmdHook([]string{msgFile}); err == nil || !strings.Contains(err.Error(), "not confirmed") {
		t.Fatalf("a refused confirmation committed: %v", err)
	}
	answer("yes", nil)
	if err := cmdHook([]string{msgFile}); err != nil {
		t.Fatal(err)
	}
	if msg := readFile(t, msgFile); !strings.Contains(msg, "Role: person\nPerson-Confirmed: at a terminal") {
		t.Fatalf("the confirmed commit is not marked for the audit:\n%s", msg)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
