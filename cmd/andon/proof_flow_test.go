package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/tracker"
)

const taxItem = "### B-TAX-01 Tax is added to a price\n" +
	"Example: a price of 10 shows 11 with tax.\n" +
	"Proven by: test/tax.sh, which checks the price line is taxed.\n"

const taxSpec = "# 1: Tax\n\n## Why\nShops add tax.\n\n" +
	"## Questions\n\n" +
	"1. Per line or per total? Decision: Tax is rounded on each line.\n" +
	"2. Who reads it? Decision: Shop owners, mostly on phones.\n" +
	"3. A negative price? Decision: A negative price shows an error.\n\n" +
	"## Behaviours\n\n" + taxItem + "\n" +
	"## Challenges\n\n- architect-1: one line changes.\n- tester-1: answered in question 3.\n- reviewer-1: nothing else reads it.\n\n" +
	"## Must not break\n\nnone: this is the first behaviour of the lab\n"

// proofLab is a repo whose prove rule runs shell tests, an issue in
// specifying on branch feat, and the pm's spec committed there.
func proofLab(t *testing.T) (tracker.Backend, string) {
	t.Helper()
	labRepo(t)
	cfg, _ := os.ReadFile(config.FileName)
	commitAs(t, "person", map[string]string{config.FileName: string(cfg) +
		"\nred: [\"sh test/tax.sh\"]\nperson_confirm: agent\n" +
		"prove:\n  - tests: [\"test/*.sh\"]\n    run: \"for f in {files}; do sh \\\"$f\\\" || exit 1; done\"\n"})
	mustGit(t, ".", "switch", "-q", "-c", "feat")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_EVIDENCE", t.TempDir())
	s, err := store()
	if err != nil {
		t.Fatal(err)
	}
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "tax", Type: "feature", Repo: "x", Dir: ".", State: "proposed", Branch: "feat"}
	})
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(is.ID)
	move(t, s, id, "specifying", "--as", "pm")
	spec, _ := os.ReadFile("SPEC.md")
	commitAs(t, "pm", map[string]string{"SPEC.md": string(spec) + "\n" + taxItem, "specs/001-tax/spec.md": taxSpec})
	return s, id
}

func move(t *testing.T, s tracker.Backend, args ...string) {
	t.Helper()
	captureStdout(t, func() error {
		if err := issueMove(s, args); err != nil {
			t.Fatalf("move %v: %v", args, err)
		}
		return nil
	})
}

func tryMove(t *testing.T, s tracker.Backend, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureStdout(t, func() error { err = issueMove(s, args); return nil })
	return out, err
}

func answer(t *testing.T, s tracker.Backend, id, q, decision, words string, extra ...string) {
	t.Helper()
	captureStdout(t, func() error {
		if err := issueAnswer(s, append([]string{id, "--question", q, "--decision", decision, "--said", words}, extra...)); err != nil {
			t.Fatalf("answer %q: %v", q, err)
		}
		return nil
	})
}

// spec: B-SPECQ-01
// spec: B-SPECQ-02
// spec: B-ACCEPT-01
// spec: B-ACCEPT-02
// spec: B-PROOF-01
// spec: B-PROOF-02
// spec: B-PROOF-03
func TestASpecIsQuestionedThenEachItemIsProven(t *testing.T) {
	s, id := proofLab(t)
	spec := "specs/001-tax/spec.md"

	// Not questioned yet: no recorded answers, no challenges.
	_, err := tryMove(t, s, id, "spec-review", "--as", "pm", "--evidence", spec)
	if err == nil || !strings.Contains(err.Error(), "0 recorded answers") || !strings.Contains(err.Error(), "challenges/architect.md") {
		t.Fatalf("want a refusal naming the missing answers and challenges, got %v", err)
	}

	answer(t, s, id, "Per line or per total?", "Tax is rounded on each line.", "per line, like the receipt")
	answer(t, s, id, "Who reads it?", "Shop owners, mostly on phones.", "shop owners on phones")
	answer(t, s, id, "A negative price?", "A negative price shows an error.", "show an error, never a negative tax", "--point", "tester-1")
	for _, role := range []string{"architect", "tester", "reviewer"} {
		commitAs(t, role, map[string]string{"specs/001-tax/challenges/" + role + ".md": "- " + role + "-1: a point\n"})
	}
	move(t, s, id, "spec-review", "--as", "pm", "--evidence", spec)
	move(t, s, id, "approved", "--as", "person", "--said", "yes, approve it")
	move(t, s, id, "planning", "--as", "architect")
	move(t, s, id, "accepting", "--as", "architect", "--reason", "one line in impl.go")

	// A developer's test is not an acceptance test.
	commitAs(t, "developer", map[string]string{"test/tax.sh": "# spec: B-TAX-01\ngrep -q taxed impl.go || { echo 'tax.sh: not taxed'; exit 1; }\n"})
	report := filepath.Join(t.TempDir(), "acceptance.txt")
	mustWrite(t, report, "tax.sh fails: nothing is taxed yet\n")
	if _, err := tryMove(t, s, id, "building", "--as", "tester", "--evidence", report); err == nil || !strings.Contains(err.Error(), "no test from a tester commit cites it") {
		t.Fatalf("want a refusal for a developer's test, got %v", err)
	}
	commitAs(t, "tester", map[string]string{"test/tax.sh": "# spec: B-TAX-01\ngrep -q taxed impl.go || { echo 'tax.sh: not taxed'; exit 1; }\n# from the spec\n"})
	move(t, s, id, "building", "--as", "tester", "--evidence", report)

	commitMsg(t, "tax\n\nLearned: none - a one line lab change\nRole: developer", map[string]string{"impl.go": "package x\n\n// taxed\n"})
	gate := filepath.Join(t.TempDir(), "gate.txt")
	captureStdout(t, func() error { return cmdGate([]string{"--out", gate, "--issue", id, "--as", "developer"}) })
	move(t, s, id, "verifying", "--as", "developer", "--evidence", gate)
	verified := filepath.Join(t.TempDir(), "verified.txt")
	mustWrite(t, verified, "checked a price of 0 and 10\n")

	// The developer may not touch the tester's test.
	head, _ := gitOut(".", "rev-parse", "HEAD")
	commitMsg(t, "tidy\n\nRole: developer", map[string]string{"test/tax.sh": "# spec: B-TAX-01\ntrue\n"})
	if _, err := tryMove(t, s, id, "reviewing", "--as", "tester", "--evidence", verified); err == nil || !strings.Contains(err.Error(), "tester's tests") {
		t.Fatalf("want a tests-kept refusal, got %v", err)
	}
	mustGit(t, ".", "reset", "-q", "--hard", head)
	move(t, s, id, "reviewing", "--as", "tester", "--evidence", verified)

	// An item changed after the person approved it is not proven.
	captureStdout(t, func() error { return cmdGate([]string{"--out", gate}) })
	commitAs(t, "pm", map[string]string{"SPEC.md": strings.Replace(mustRead(t, "SPEC.md"), "shows 11", "shows 12", 1)})
	gate2 := filepath.Join(t.TempDir(), "gate2.txt")
	captureStdout(t, func() error { return cmdGate([]string{"--out", gate2}) })
	if _, err := tryMove(t, s, id, "merge-ready", "--as", "reviewer", "--evidence", gate2); err == nil || !strings.Contains(err.Error(), "changed since approval") {
		t.Fatalf("want a refusal for an item changed after approval, got %v", err)
	}
	mustGit(t, ".", "reset", "-q", "--hard", head)

	captureStdout(t, func() error { return cmdGate([]string{"--out", gate}) })
	out, err := tryMove(t, s, id, "merge-ready", "--as", "reviewer", "--evidence", gate)
	if err != nil {
		t.Fatalf("merge-ready refused: %v\n%s", err, out)
	}
	if !strings.Contains(out, "| B-TAX-01 Tax is added to a price | `test/tax.sh` | as approved | fails ✓ | passes ✓ |") {
		t.Errorf("the proof table is not printed:\n%s", out)
	}
	n, _ := strconv.Atoi(id)
	got, _ := s.Get(n)
	found := false
	for _, e := range got.History {
		found = found || strings.HasPrefix(e.Note, "proof: 1 of 1 items proven")
	}
	if !found || got.State != "merge-ready" {
		t.Fatalf("no proof recorded, or the issue is in %s: %+v", got.State, got.History)
	}
	if a := answers(got); len(a) != 3 || a[2].Point != "tester-1" {
		t.Errorf("answers = %+v", a)
	}
	// A move that ran the proof and the red check records them in the order
	// they ran, so the record holds up and the issue can still be closed.
	if probs := tracker.Audit(got, tracker.Default()); len(probs) > 0 {
		t.Errorf("the record does not hold up: %v", probs)
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// spec: B-SPECQ-02
func TestAnAnswerIsThePersonsWords(t *testing.T) {
	s, id := proofLab(t)
	if err := issueAnswer(s, []string{id, "--question", "Who reads it?", "--decision", "Shop owners."}); err == nil {
		t.Fatal("an answer with no words was recorded")
	}
	if err := issueAnswer(s, []string{id, "--question", "Who reads it?", "--said", "shop owners"}); err == nil || !strings.Contains(err.Error(), "--decision") {
		t.Fatalf("an answer with no decision was recorded: %v", err)
	}
	cfg := strings.Replace(mustRead(t, config.FileName), "person_confirm: agent\n", "", 1)
	commitAs(t, "person", map[string]string{config.FileName: cfg})
	if err := issueAnswer(s, []string{id, "--question", "Who reads it?", "--decision", "Shop owners.", "--said", "shop owners"}); err == nil || !strings.Contains(err.Error(), "person_confirm") {
		t.Fatalf("relayed words were taken without person_confirm: agent: %v", err)
	}
}

// spec: B-SPECQ-02
// spec: I-PERSON-06
func TestAnAnswerRecordsTheDecisionNotTheWords(t *testing.T) {
	s, id := proofLab(t)
	words := "per line, like the receipt"
	answer(t, s, id, "Round per line?", "Tax is rounded on each line.", words)
	n, _ := strconv.Atoi(id)
	got, err := s.Get(n)
	if err != nil {
		t.Fatal(err)
	}
	a := answers(got)
	if len(a) != 1 || a[0].Question != "Round per line?" || a[0].Decision != "Tax is rounded on each line." {
		t.Fatalf("answers = %+v", a)
	}
	rec, _ := json.Marshal(got)
	if strings.Contains(string(rec), words) {
		t.Fatalf("the record holds the person's words:\n%s", rec)
	}
	sum := sha256.Sum256([]byte(words))
	if !strings.Contains(string(rec), hex.EncodeToString(sum[:])) {
		t.Fatalf("the record has no fingerprint of the person's words:\n%s", rec)
	}
	e := got.History[len(got.History)-1]
	ev, err := evStore().Read(e.EvidenceHash, ".json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ev), words) || !strings.Contains(string(ev), "Tax is rounded on each line.") {
		t.Fatalf("the evidence holds the words, or not the decision:\n%s", ev)
	}
}
