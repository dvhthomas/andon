package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
)

// The formats travel with the repo, and the examples are real: copied into
// a file of their own, they pass the same check every note must pass.
// spec: B-INIT-02
func TestTheExamplesInTheScaffoldedFormatsPassTheCheck(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Init(dir, opts()); err != nil {
		t.Fatal(err)
	}
	for readme, copyTo := range map[string]string{
		"docs/knowledge/README.md": "docs/knowledge/agents-lines-cost.md",
		"docs/adr/README.md":       "docs/adr/2026-01-15-sqlite-in-personal-mode.md",
	} {
		b, err := os.ReadFile(filepath.Join(dir, readme))
		if err != nil {
			t.Fatal(err)
		}
		_, rest, ok := strings.Cut(string(b), "```markdown\n")
		example, _, closed := strings.Cut(rest, "\n```")
		if !ok || !closed {
			t.Fatalf("%s has no example", readme)
		}
		if err := os.WriteFile(filepath.Join(dir, copyTo), []byte(example+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if problems := check.Run(os.DirFS(dir), cfg); len(problems) != 0 {
		t.Fatalf("the examples fail the check: %v", problems)
	}
}
