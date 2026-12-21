package tracker

import (
	"encoding/json"
	"strings"
	"testing"
)

// spec: B-PR-02
func TestGitHubReadsAPullRequestForThePolicy(t *testing.T) {
	var status map[string]string
	g := GitHub{Repo: "acme/app", Run: func(stdin []byte, args ...string) ([]byte, error) {
		path := args[3]
		switch {
		case path == "repos/acme/app/pulls/40":
			return []byte(`{"number":40,"head":{"sha":"abc"}}`), nil
		case path == "repos/acme/app/pulls/40/files?per_page=100&page=1":
			return []byte(`[{"filename":"web/app.go"},{"filename":".github/workflows/ci.yml"}]`), nil
		case path == "repos/acme/app/issues/40/comments?per_page=100&page=1":
			return []byte(`[{"user":{"login":"dvhthomas"},"body":"/approve","created_at":"2026-12-21T11:00:00Z","performed_via_github_app":null},
				{"user":{"login":"dvhthomas"},"body":"/approve","created_at":"2026-12-21T11:05:00Z","performed_via_github_app":{"slug":"claude"}}]`), nil
		case path == "repos/acme/app/commits/abc/check-suites?per_page=100":
			return []byte(`{"check_suites":[{"created_at":"2026-12-21T10:02:00Z"},{"created_at":"2026-12-21T10:00:00Z"}]}`), nil
		case path == "repos/acme/app/statuses/abc" && args[2] == "POST":
			if err := json.Unmarshal(stdin, &status); err != nil {
				t.Fatal(err)
			}
			return []byte(`{}`), nil
		}
		t.Fatalf("unexpected call %v", args)
		return nil, nil
	}}
	pr, err := g.PullRequest(40)
	if err != nil {
		t.Fatal(err)
	}
	if pr.Number != 40 || pr.Head != "abc" || strings.Join(pr.Files, ",") != "web/app.go,.github/workflows/ci.yml" {
		t.Fatalf("pr = %+v", pr)
	}
	if pr.PushedAt != "2026-12-21T10:00:00Z" {
		t.Errorf("PushedAt = %q, want the first check suite's time", pr.PushedAt)
	}
	if len(pr.Comments) != 2 || pr.Comments[0].App != "" || pr.Comments[1].App != "claude" || pr.Comments[0].Login != "dvhthomas" {
		t.Errorf("comments = %+v", pr.Comments)
	}
	if err := g.SetStatus("abc", "failure", "andon.yaml needs the person's /approve"); err != nil {
		t.Fatal(err)
	}
	if status["context"] != "andon" || status["state"] != "failure" || status["description"] == "" {
		t.Errorf("status = %v", status)
	}
}
