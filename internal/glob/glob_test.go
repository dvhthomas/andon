package glob

import "testing"

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "web/main.go", false},
		{"**/*.go", "web/main.go", true},
		{"**/*.go", "main.go", true},
		{"specs/*/spec.md", "specs/001-x/spec.md", true},
		{"specs/*/spec.md", "specs/001-x/plan.md", false},
		{"docs/**", "docs/adr/a.md", true},
		{"templates/**", "templates/index.html", true},
		{"*_test.go", "handler_test.go", true},
	}
	for _, c := range cases {
		if got := Match(c.pattern, c.path); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}
