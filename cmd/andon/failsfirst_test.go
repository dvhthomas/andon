package main

import (
	"strings"
	"testing"
)

// failsFirstLab is a plain git repo with no andon.yaml: main has tax.sh
// printing 100, and the branch "fix" is checked out.
func failsFirstLab(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "lab@example.invalid"}, {"config", "user.name", "lab"}} {
		mustGit(t, dir, args...)
	}
	chdir(t, dir)
	commitAs(t, "", map[string]string{"tax.sh": "echo 100\n", "README.md": "tax\n"})
	mustGit(t, ".", "switch", "-q", "-c", "fix")
}

const wantsTax = `[ "$(sh "$ANDON_ROOT/tax.sh")" = 105 ]` + "\n"

func failsFirst(t *testing.T, body string) (string, error) {
	t.Helper()
	t.Setenv("PR_BODY", body)
	var err error
	out := captureStdout(t, func() error {
		err = cmdFailsFirst([]string{"--base", "main", "--code", "*.sh", "--code", "lib/**",
			"--prove", `test/*.sh=for f in {files}; do sh "$f" || exit 1; done`})
		return nil
	})
	return out, err
}

// spec: B-PR-01
func TestACodeChangeNeedsATestThatFailsFirst(t *testing.T) {
	t.Run("a test that fails before and passes after", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo 105\n", "test/tax.sh": wantsTax})
		if out, err := failsFirst(t, ""); err != nil {
			t.Fatalf("refused: %v\n%s", err, out)
		}
	})
	t.Run("no test", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo 105\n"})
		out, err := failsFirst(t, "")
		if err == nil || !strings.Contains(err.Error(), "tax.sh changed, but no test did") {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(out+err.Error(), "No failing test needed: <why>") {
			t.Errorf("the refusal should say how to opt out:\n%s%v", out, err)
		}
	})
	t.Run("a test that already passes", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo 105\n", "test/tax.sh": "true\n"})
		if _, err := failsFirst(t, ""); err == nil || !strings.Contains(err.Error(), "pass without the change") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a test that still fails", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo 104\n", "test/tax.sh": wantsTax})
		if _, err := failsFirst(t, ""); err == nil || !strings.Contains(err.Error(), "fail with the change") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no code changed", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"README.md": "tax, with VAT\n"})
		if out, err := failsFirst(t, ""); err != nil {
			t.Fatalf("refused: %v\n%s", err, out)
		}
	})
	t.Run("the opt-out, with a reason", func(t *testing.T) {
		failsFirstLab(t)
		commitAs(t, "", map[string]string{"tax.sh": "echo  100\n"})
		if out, err := failsFirst(t, "Tidy.\n\nNo failing test needed: whitespace only, output unchanged."); err != nil {
			t.Fatalf("refused: %v\n%s", err, out)
		}
		if _, err := failsFirst(t, "No failing test needed:"); err == nil {
			t.Fatal("an opt-out with no reason was accepted")
		}
	})
}
