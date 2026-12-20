package escapes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func commitAt(t *testing.T, dir string, at time.Time, msg string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, dir, at, "add", "-A")
	run(t, dir, at, "commit", "-qm", msg)
}

func run(t *testing.T, dir string, at time.Time, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	date := at.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// spec: B-ESCAPE-01
func TestAChangeThatRewritesFreshLinesIsAnEscape(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, t0, "init", "-q", "-b", "main")
	commitAt(t, dir, t0, "Start", map[string]string{"a.txt": "one\ntwo\nthree\n", "b.txt": "old\n"})
	commitAt(t, dir, t0.Add(72*time.Hour), "Add the layout", map[string]string{"a.txt": "one\nTWO\nthree\nfour\n"})
	commitAt(t, dir, t0.Add(78*time.Hour), "Fix the layout on phones", map[string]string{"a.txt": "one\nTwo!\nthree\nfour\n"})
	commitAt(t, dir, t0.Add(130*time.Hour), "Unrelated", map[string]string{"b.txt": "new\n"}) // rewrites a line from long before: not fresh
	commitAt(t, dir, t0.Add(300*time.Hour), "Much later", map[string]string{"a.txt": "one\nTwo!\nthree\nFOUR\n"})

	r, err := Find(dir, "main", t0, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if r.Changes != 5 {
		t.Errorf("changes = %d, want 5", r.Changes)
	}
	if len(r.Escapes) != 1 {
		t.Fatalf("escapes = %+v, want one", r.Escapes)
	}
	e := r.Escapes[0]
	if e.Fix.Subject != "Fix the layout on phones" || e.Fresh.Subject != "Add the layout" || strings.Join(e.Files, ",") != "a.txt" || e.Gap != 6*time.Hour {
		t.Errorf("escape = %+v", e)
	}
	text := r.Text()
	for _, want := range []string{"1 of 5 changes", "Fix the layout on phones", "Add the layout", "6h0m0s"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}
