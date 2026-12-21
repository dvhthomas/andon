package prpolicy

import (
	"strings"
	"testing"
)

const pushed = "2026-12-21T10:00:00Z"

func typed(body, at string) Comment {
	return Comment{Login: "dvhthomas", Body: body, CreatedAt: at}
}

// spec: B-PR-02
func TestGuardedFilesNeedThePersonsTypedApproval(t *testing.T) {
	workflow := []string{"web/app.go", ".github/workflows/ci.yml"}
	cases := []struct {
		name     string
		files    []string
		comments []Comment
		refused  string // "" when it passes
	}{
		{"no guarded file", []string{"web/app.go", "README.md"}, nil, ""},
		{"a workflow with the person's typed approval", workflow, []Comment{typed("/approve", "2026-12-21T11:00:00Z")}, ""},
		{"a workflow with no approval", workflow, nil, ".github/workflows/ci.yml is one of the person's files"},
		{"approval posted through an app", workflow, []Comment{{Login: "dvhthomas", App: "claude", Body: "/approve", CreatedAt: "2026-12-21T11:00:00Z"}}, "through the claude app"},
		{"approval before the latest push", workflow, []Comment{typed("/approve", "2026-12-21T09:00:00Z")}, "before the latest push"},
		{"approval from someone else", workflow, []Comment{{Login: "mallory", Body: "/approve", CreatedAt: "2026-12-21T11:00:00Z"}}, "is one of the person's files"},
		{"andon's settings", []string{"andon.yaml"}, nil, "andon.yaml is one of the person's files"},
		{"a role's instructions", []string{"andon/roles/pm.md"}, nil, "andon/roles/pm.md"},
		{"the git hooks", []string{".githooks/pre-push"}, nil, ".githooks/pre-push"},
		{"the agent harness's settings", []string{".claude/settings.json"}, nil, ".claude/settings.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pr := PR{Number: 40, Head: "abc", PushedAt: pushed, Files: c.files, Comments: c.comments}
			problems := Check(pr, "dvhthomas")
			got := strings.Join(problems, "\n")
			if c.refused == "" {
				if len(problems) > 0 {
					t.Fatalf("refused: %s", got)
				}
				return
			}
			if !strings.Contains(got, c.refused) {
				t.Fatalf("want a refusal containing %q, got %q", c.refused, got)
			}
			if !strings.Contains(got, "@dvhthomas") || !strings.Contains(got, "/approve") {
				t.Errorf("the refusal should say who approves and how: %q", got)
			}
		})
	}
}

// spec: B-PR-02
func TestWithoutAPushTimeNothingIsApproved(t *testing.T) {
	pr := PR{Number: 40, Head: "abc", Files: []string{"andon.yaml"}, Comments: []Comment{typed("/approve", "2026-12-21T11:00:00Z")}}
	if problems := Check(pr, "dvhthomas"); len(problems) == 0 {
		t.Fatal("an approval was accepted though andon could not tell when the head was pushed")
	}
}

// spec: B-PR-01
func TestASkipComesFromThePersonAfterThePush(t *testing.T) {
	cases := []struct {
		name    string
		comment Comment
		want    bool
	}{
		{"typed, after the push", typed("/skip fails-first renames a private helper only", "2026-12-21T11:00:00Z"), true},
		{"for another check", typed("/skip spec-gate renames a private helper only", "2026-12-21T11:00:00Z"), false},
		{"through an app", Comment{Login: "dvhthomas", App: "claude", Body: "/skip fails-first renames a private helper only", CreatedAt: "2026-12-21T11:00:00Z"}, false},
		{"before the push", typed("/skip fails-first renames a private helper only", "2026-12-21T09:00:00Z"), false},
		{"no reason", typed("/skip fails-first", "2026-12-21T11:00:00Z"), false},
		{"someone else", Comment{Login: "mallory", Body: "/skip fails-first renames a private helper only", CreatedAt: "2026-12-21T11:00:00Z"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pr := PR{Number: 40, Head: "abc", PushedAt: pushed, Comments: []Comment{c.comment}}
			reason, ok := Skip(pr, "dvhthomas", "fails-first")
			if ok != c.want {
				t.Fatalf("Skip = %q, %v; want %v", reason, ok, c.want)
			}
			if ok && reason != "renames a private helper only" {
				t.Errorf("reason = %q", reason)
			}
		})
	}
}
