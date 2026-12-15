package context

import (
	"testing"
	"testing/fstest"

	"github.com/dvhthomas/andon/internal/config"
)

// spec: B-CTX-01
func TestContextIsTheRootPlusOnlyWhatMatchesThePaths(t *testing.T) {
	fsys := fstest.MapFS{
		"AGENTS.md":               {Data: []byte("x")},
		"web/AGENTS.md":           {Data: []byte("x")},
		"web/h.go":                {Data: []byte("x")},
		"docs/knowledge/web.md":   {Data: []byte("---\napplies_to:\n  - web/*.go\nsymptoms:\n  - s\n---\n")},
		"docs/knowledge/other.md": {Data: []byte("---\napplies_to:\n  - cli/*.go\n---\n")},
	}
	got := For(fsys, config.Defaults(), []string{"web/h.go"})
	want := []string{"AGENTS.md", "web/AGENTS.md", "docs/knowledge/web.md"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Path != want[i] {
			t.Errorf("item %d = %s, want %s", i, got[i].Path, want[i])
		}
	}
}
