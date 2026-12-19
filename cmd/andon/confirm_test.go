package main

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/confirm"
	"github.com/dvhthomas/andon/internal/tracker"
)

// TestMain keeps every test from raising a real dialog on the machine that
// runs it: a test that wants one answers it itself (dialogAnswers).
func TestMain(m *testing.M) {
	askDialog = func(string) confirm.Answer { return confirm.Unavailable }
	// No test reaches GitHub for the shared evidence copy.
	evidenceRun = nil
	os.Exit(m.Run())
}

// dialogAnswers makes the dialog answer a, and records each question asked.
func dialogAnswers(t *testing.T, a confirm.Answer) *[]string {
	t.Helper()
	var asked []string
	old := askDialog
	askDialog = func(q string) confirm.Answer { asked = append(asked, q); return a }
	t.Cleanup(func() { askDialog = old })
	return &asked
}

// terminalAnswers makes the terminal answer typed.
func terminalAnswers(t *testing.T, typed string, err error) {
	t.Helper()
	old := askAtTerminal
	askAtTerminal = func(string) (string, error) { return typed, err }
	t.Cleanup(func() { askAtTerminal = old })
}

// personConfirm sets the repo's person_confirm.
func personConfirm(t *testing.T, mode string) {
	t.Helper()
	b, _ := os.ReadFile("andon.yaml")
	var keep []string
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.HasPrefix(line, "person_confirm:") {
			keep = append(keep, line)
		}
	}
	mustWrite(t, "andon.yaml", strings.Join(keep, "\n")+"\nperson_confirm: "+mode+"\n")
}

// specReview files an issue waiting on the person's spec approval.
func specReview(t *testing.T, title string) (tracker.Backend, string) {
	t.Helper()
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	s, _ := store()
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: title, Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, strconv.Itoa(is.ID)
}

func stateOf(t *testing.T, s tracker.Backend, n string) string {
	t.Helper()
	id, _ := strconv.Atoi(n)
	is, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return is.State
}

// spec: I-PERSON-01
func TestTheDialogNamesTheMoveAndItsAnswerDecides(t *testing.T) {
	labRepo(t)
	s, n := specReview(t, "Export a document as PDF")
	terminalAnswers(t, "", errNoTerminal)

	asked := dialogAnswers(t, confirm.Declined)
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err == nil || !strings.Contains(err.Error(), "not confirmed") {
		t.Fatalf("a cancelled dialog: %v", err)
	}
	if got := stateOf(t, s, n); got != "spec-review" {
		t.Fatalf("a cancelled dialog moved the issue to %s", got)
	}
	if len(*asked) != 1 || !strings.Contains((*asked)[0], "#1") || !strings.Contains((*asked)[0], "Export a document as PDF") || !strings.Contains((*asked)[0], "spec-review to approved") {
		t.Fatalf("the dialog does not name the move: %q", *asked)
	}

	dialogAnswers(t, confirm.Approved)
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err != nil {
		t.Fatalf("an approved dialog: %v", err)
	}
	if got := stateOf(t, s, n); got != "approved" {
		t.Fatalf("state %s", got)
	}
}

// spec: I-PERSON-01
func TestWithNoDialogTheTerminalAsksForOneWord(t *testing.T) {
	labRepo(t)
	dialogAnswers(t, confirm.Unavailable)
	for _, c := range []struct {
		typed string
		ok    bool
	}{{"1", false}, {"ye", false}, {"no", false}, {"y", true}, {"YES", true}} {
		s, n := specReview(t, "t")
		terminalAnswers(t, c.typed, nil)
		err := issueMove(s, []string{n, "approved", "--as", "person"})
		if (err == nil) != c.ok {
			t.Errorf("typed %q: err %v", c.typed, err)
		}
	}
	s, n := specReview(t, "t")
	terminalAnswers(t, "", errNoTerminal)
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err == nil || !strings.Contains(err.Error(), "no dialog") {
		t.Fatalf("with neither a dialog nor a terminal: %v", err)
	}
}

// spec: I-PERSON-01
func TestTheRepoChoosesHowThePersonConfirms(t *testing.T) {
	labRepo(t)
	personConfirm(t, "terminal")
	s, n := specReview(t, "t")
	asked := dialogAnswers(t, confirm.Approved)
	terminalAnswers(t, "yes", nil)
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err != nil || len(*asked) != 0 {
		t.Fatalf("person_confirm: terminal raised a dialog (%d) or failed: %v", len(*asked), err)
	}

	s, n = specReview(t, "t")
	if err := issueMove(s, []string{n, "approved", "--as", "person", "--said", "yes, approve it"}); err == nil || !strings.Contains(err.Error(), "person_confirm: agent") {
		t.Fatalf("relayed words were accepted without person_confirm: agent: %v", err)
	}
	personConfirm(t, "agent")
	if err := issueMove(s, []string{n, "approved", "--as", "person", "--said", "yes, approve it"}); err != nil {
		t.Fatalf("person_confirm: agent refused relayed words: %v", err)
	}

	personConfirm(t, "whoever")
	if _, err := load(); err == nil || !strings.Contains(err.Error(), "person_confirm") {
		t.Fatalf("an unknown person_confirm was accepted: %v", err)
	}
}

// spec: B-GRAPH-10
func TestOneConfirmationCoversAChainOfPersonMoves(t *testing.T) {
	labRepo(t)
	s, n := specReview(t, "Already shipped")
	asked := dialogAnswers(t, confirm.Approved)

	err := issueMove(s, []string{n, "needs-person", "--as", "person", "--reason", "it shipped already elsewhere", "--then", "approved", "--then", "nowhere"})
	if err == nil || len(*asked) != 0 || stateOf(t, s, n) != "spec-review" {
		t.Fatalf("a chain with an impossible move: asked %d, state %s, err %v", len(*asked), stateOf(t, s, n), err)
	}
	if err := issueMove(s, []string{n, "approved", "--as", "developer", "--then", "planning"}); err == nil || !strings.Contains(err.Error(), "--then") {
		t.Fatalf("--then for an agent's move: %v", err)
	}

	if err := issueMove(s, []string{n, "needs-person", "--as", "person", "--reason", "it shipped already elsewhere", "--then", "done"}); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 || !strings.Contains((*asked)[0], "spec-review to needs-person, then done") {
		t.Fatalf("want one dialog naming the whole chain, got %q", *asked)
	}
	if got := stateOf(t, s, n); got != "done" {
		t.Fatalf("state %s", got)
	}
}

// spec: I-PERSON-02
func TestPersonConfirmAgentNeverConfirmsASettingsCommit(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent")
	mustGit(t, ".", "add", "andon.yaml")
	msgFile := t.TempDir() + "/msg"
	mustWrite(t, msgFile, "Let agents relay my answers\n\nRole: person\n")
	dialogAnswers(t, confirm.Unavailable)
	terminalAnswers(t, "", errNoTerminal)
	if err := cmdHook([]string{msgFile}); err == nil {
		t.Fatal("with person_confirm: agent, an agent committed the setting as the person")
	}
	dialogAnswers(t, confirm.Approved)
	if err := cmdHook([]string{msgFile}); err != nil {
		t.Fatalf("an approved dialog: %v", err)
	}
	if msg := readFile(t, msgFile); !strings.Contains(msg, "Person-Confirmed: in a dialog") {
		t.Fatalf("not marked:\n%s", msg)
	}
}
