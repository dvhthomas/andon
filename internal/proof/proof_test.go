package proof

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func items(ids ...string) []Item {
	var out []Item
	for _, id := range ids {
		out = append(out, Item{ID: id, Title: "t " + id, Body: "Example: " + id})
	}
	return out
}

// spec: B-PROOF-02
func TestApprovalComparesTheBranchWithWhatThePersonSaw(t *testing.T) {
	approved := items("B-A-01", "B-A-02", "B-A-03")
	branch := items("B-A-01", "B-A-02", "B-A-04")
	branch[1].Body = "Example: something else"
	status, missing := Approve(branch, approved, true)
	want := map[string]string{
		"B-A-01": AsApproved,
		"B-A-02": ChangedSinceApproval,
		"B-A-04": AddedAfterApproval,
	}
	for id, w := range want {
		if status[id] != w {
			t.Errorf("%s: %q, want %q", id, status[id], w)
		}
	}
	if len(missing) != 1 || missing[0].ID != "B-A-03" {
		t.Errorf("missing = %+v, want B-A-03", missing)
	}
	status, missing = Approve(branch, nil, false)
	if status["B-A-01"] != NoApproval || len(missing) != 0 {
		t.Errorf("no approval: %v %v", status, missing)
	}
}

// spec: B-PROOF-01
func TestCommandsExpandPerRuleAndNameUnrunnableFiles(t *testing.T) {
	rules := []Rule{
		{Tests: []string{"**/*_test.go"}, Run: "go test {dirs}"},
		{Tests: []string{"web/**/*.test.ts"}, Run: "cd web && npx vitest run {files}"},
	}
	cmds, runnable, unrunnable := Commands(rules, []string{"a/b/x_test.go", "a/b/y_test.go", "web/src/z.test.ts", "e2e/q.spec.ts", "top_test.go"})
	wantCmds := []string{
		"go test ./. ./a/b",
		`cd web && npx vitest run "$ANDON_ROOT/web/src/z.test.ts"`,
	}
	if !slices.Equal(cmds, wantCmds) {
		t.Errorf("cmds = %q, want %q", cmds, wantCmds)
	}
	if !slices.Equal(runnable, []string{"a/b/x_test.go", "a/b/y_test.go", "top_test.go", "web/src/z.test.ts"}) {
		t.Errorf("runnable = %v", runnable)
	}
	if !slices.Equal(unrunnable, []string{"e2e/q.spec.ts"}) {
		t.Errorf("unrunnable = %v", unrunnable)
	}
}

// fakeRuns answers a run by revision: "base" fails naming the test file,
// "head" passes.
type fakeRuns struct {
	base, head Outcome
	calls      []string
}

func (f *fakeRuns) run(rev string, overlay, cmds []string) (bool, string, error) {
	f.calls = append(f.calls, rev+" "+strings.Join(cmds, ";"))
	if rev == "BASE" {
		return f.base.Failed, f.base.Output, nil
	}
	return f.head.Failed, f.head.Output, nil
}

func input(runs *fakeRuns) Input {
	return Input{
		Base: "BASE", Head: "HEAD",
		Items:    items("B-A-01"),
		Approved: items("B-A-01"), HaveApproval: true,
		CitedBy:    map[string][]string{"B-A-01": {"pkg/a_test.go"}},
		FromTester: map[string]bool{"pkg/a_test.go": true},
		Overlay:    []string{"pkg/a_test.go"},
		Rules:      []Rule{{Tests: []string{"**/*_test.go"}, Run: "go test {dirs}"}},
		RunAt:      runs.run,
	}
}

// spec: B-PROOF-01
func TestAnItemIsProvenWhenItsOwnTestsFailBeforeAndPassAfter(t *testing.T) {
	runs := &fakeRuns{base: Outcome{Failed: true, Output: "--- FAIL: pkg/a_test.go:12"}, head: Outcome{}}
	r, err := Run(input(runs), true)
	if err != nil {
		t.Fatal(err)
	}
	if p := r.Problems(true); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	if r.Proven() != 1 || !slices.Equal(runs.calls, []string{"BASE go test ./pkg", "HEAD go test ./pkg"}) {
		t.Errorf("proven %d, calls %v", r.Proven(), runs.calls)
	}
}

// spec: B-PROOF-01
func TestAnItemIsNotProvenOtherwise(t *testing.T) {
	cases := []struct {
		name   string
		runs   fakeRuns
		change func(*Input)
		want   string
	}{
		{"passes before", fakeRuns{base: Outcome{}, head: Outcome{}}, nil, "pass without the change"},
		{"fails before without naming its test", fakeRuns{base: Outcome{Failed: true, Output: "build failed"}, head: Outcome{}}, nil, "does not name"},
		{"fails after", fakeRuns{base: Outcome{Failed: true, Output: "a_test.go"}, head: Outcome{Failed: true}}, nil, "fail on the branch"},
		{"no test cites it", fakeRuns{}, func(in *Input) { in.CitedBy = nil }, "no test cites it"},
		{"only an unrunnable test cites it", fakeRuns{}, func(in *Input) {
			in.CitedBy = map[string][]string{"B-A-01": {"e2e/a.spec.ts"}}
		}, "no prove rule runs"},
		{"changed since approval", fakeRuns{base: Outcome{Failed: true, Output: "a_test.go"}}, func(in *Input) {
			in.Approved = []Item{{ID: "B-A-01", Title: "t B-A-01", Body: "Example: other"}}
		}, ChangedSinceApproval},
		{"approved but missing", fakeRuns{base: Outcome{Failed: true, Output: "a_test.go"}}, func(in *Input) {
			in.Approved = items("B-A-01", "B-A-09")
		}, "B-A-09: approved, but the branch does not have it"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			runs := c.runs
			in := input(&runs)
			if c.change != nil {
				c.change(&in)
			}
			r, err := Run(in, true)
			if err != nil {
				t.Fatal(err)
			}
			p := r.Problems(true)
			if !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, c.want) }) {
				t.Fatalf("problems %v do not mention %q", p, c.want)
			}
		})
	}
}

// spec: B-ACCEPT-01
func TestBeforeOnlyNeedsATesterTestThatFails(t *testing.T) {
	runs := &fakeRuns{base: Outcome{Failed: true, Output: "a_test.go:3 FAIL"}}
	in := input(runs)
	in.FromTester = nil
	r, err := Run(in, false)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Problems(false)
	if !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, "B-A-01: no test from a tester commit cites it") }) {
		t.Fatalf("problems = %v", p)
	}
	if slices.ContainsFunc(runs.calls, func(c string) bool { return strings.HasPrefix(c, "HEAD") }) {
		t.Errorf("before-only ran the head: %v", runs.calls)
	}
}

func TestARunErrorStopsTheProof(t *testing.T) {
	in := input(&fakeRuns{})
	in.RunAt = func(string, []string, []string) (bool, string, error) { return false, "", errors.New("no worktree") }
	if _, err := Run(in, true); err == nil {
		t.Fatal("want the run's error")
	}
}

// spec: B-PROOF-03
func TestTheTableShowsEveryColumn(t *testing.T) {
	runs := &fakeRuns{base: Outcome{Failed: true, Output: "a_test.go FAIL"}}
	r, _ := Run(input(runs), true)
	md := r.Markdown()
	for _, want := range []string{"| Item | Tests | As approved | Before | After |", "B-A-01", "`pkg/a_test.go`", "as approved", "fails", "passes", "1 of 1 items proven"} {
		if !strings.Contains(md, want) {
			t.Errorf("table lacks %q:\n%s", want, md)
		}
	}
}
