package tracker

import (
	"strings"
	"testing"
)

// spec: B-WORKFLOW-05
func TestPRGreen(t *testing.T) {
	ok := func(name string) CheckRun { return CheckRun{Name: name, Status: "completed", Conclusion: "success"} }
	tests := []struct {
		name    string
		run     PRRun
		local   string
		wantErr string // "" means the check passes
	}{
		{"every check passed", PRRun{Found: true, Number: 7, Head: "abc", Checks: []CheckRun{ok("test"), ok("lint")}}, "abc", ""},
		{"neutral and skipped count as passing", PRRun{Found: true, Head: "abc", Checks: []CheckRun{ok("test"), {Name: "deploy", Status: "completed", Conclusion: "skipped"}, {Name: "info", Status: "completed", Conclusion: "neutral"}}}, "abc", ""},
		{"no pull request", PRRun{}, "abc", "no open pull request"},
		{"head not pushed", PRRun{Found: true, Head: "old", Checks: []CheckRun{ok("test")}}, "abc", "push"},
		{"no checks yet", PRRun{Found: true, Head: "abc"}, "abc", "no checks"},
		{"a check still running", PRRun{Found: true, Head: "abc", Checks: []CheckRun{ok("test"), {Name: "e2e", Status: "in_progress"}}}, "abc", "still running: e2e"},
		{"a check failed", PRRun{Found: true, Head: "abc", Checks: []CheckRun{ok("lint"), {Name: "test", Status: "completed", Conclusion: "failure"}}}, "abc", "failed: test"},
		{"a cancelled check is not a pass", PRRun{Found: true, Head: "abc", Checks: []CheckRun{{Name: "test", Status: "completed", Conclusion: "cancelled"}}}, "abc", "failed: test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := PRGreen(tt.run, tt.local)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to say %q", err, tt.wantErr)
			}
		})
	}
}

// spec: B-WORKFLOW-05
func TestGitHubReadsThePullRequestRun(t *testing.T) {
	var calls []string
	g := GitHub{Repo: "acme/app", Run: func(stdin []byte, args ...string) ([]byte, error) {
		path := args[3]
		calls = append(calls, path)
		switch {
		case strings.HasPrefix(path, "repos/acme/app/pulls?"):
			return []byte(`[{"number":7,"head":{"sha":"abc"}}]`), nil
		case strings.HasPrefix(path, "repos/acme/app/commits/abc/check-runs"):
			return []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"failure"}]}`), nil
		}
		t.Fatalf("unexpected call %v", args)
		return nil, nil
	}}
	run, err := g.PRRun("feat/tax")
	if err != nil {
		t.Fatal(err)
	}
	if !run.Found || run.Number != 7 || run.Head != "abc" || len(run.Checks) != 1 || run.Checks[0].Conclusion != "failure" {
		t.Fatalf("run = %+v", run)
	}
	if !strings.Contains(calls[0], "head=acme:feat/tax") || !strings.Contains(calls[0], "state=open") {
		t.Errorf("the pull request was looked up as %q", calls[0])
	}
}
