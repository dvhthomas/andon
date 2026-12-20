package branch

import (
	"strings"
	"testing"
)

// spec: B-ACCEPT-02
func TestTheDeveloperKeepsTheTestersTests(t *testing.T) {
	c := cfg()
	ok := []Commit{
		commit("a", "tester", nil, "tax_test.go"),
		commit("b", "developer", nil, "tax.go", "other_test.go"),
		commit("c", "tester", nil, "tax_test.go"), // the tester may change its own
	}
	if p := TestsKept(c, ok); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	bad := append(ok, commit("d", "developer", nil, "tax.go", "tax_test.go"))
	p := TestsKept(c, bad)
	if len(p) != 1 || !strings.Contains(p[0].String(), "tax_test.go") || !strings.Contains(p[0].String(), "d000000") {
		t.Fatalf("problems = %v, want one naming d000000 and tax_test.go", p)
	}
}

// spec: B-ACCEPT-01
func TestTesterFilesAreWhatTesterCommitsWrote(t *testing.T) {
	got := TesterFiles(cfg(), []Commit{
		commit("a", "tester", nil, "a_test.go", "notes.md"),
		commit("b", "developer", nil, "b_test.go"),
	})
	if !got["a_test.go"] || got["b_test.go"] || got["notes.md"] {
		t.Fatalf("tester files = %v", got)
	}
}

// spec: B-SPECQ-01
func TestEachChallengerWritesOnlyItsOwnChallenge(t *testing.T) {
	c := cfg()
	for _, tc := range []struct {
		role, path string
		want       bool
	}{
		{"architect", "specs/012-tax/challenges/architect.md", true},
		{"reviewer", "specs/012-tax/challenges/reviewer.md", true},
		{"reviewer", "specs/012-tax/challenges/tester.md", false},
		{"tester", "specs/012-tax/challenges/tester.md", true},
		{"tester", "specs/012-tax/challenges/architect.md", false},
		{"developer", "specs/012-tax/challenges/tester.md", false},
	} {
		if got := MayWrite(c, tc.role, tc.path); got != tc.want {
			t.Errorf("MayWrite(%s, %s) = %v, want %v", tc.role, tc.path, got, tc.want)
		}
	}
}
