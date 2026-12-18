package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/confirm"
	"github.com/dvhthomas/andon/internal/tracker"
)

// guardSays runs guard on a shell command as a harness in mode hands it,
// and returns what guard printed for the harness and its error.
func guardSays(t *testing.T, mode, command string) (string, error) {
	t.Helper()
	dir, _ := os.Getwd()
	var out bytes.Buffer
	err := guard(toolCall{Command: command + "\n", Dir: dir, Mode: mode}, "", &out)
	return out.String(), err
}

// decision is the permissionDecision guard answered with, if any.
func decision(t *testing.T, printed string) (string, string) {
	t.Helper()
	if strings.TrimSpace(printed) == "" {
		return "", ""
	}
	var v struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(printed), &v); err != nil {
		t.Fatalf("guard printed something the harness cannot read: %q", printed)
	}
	if v.Out.Event != "PreToolUse" {
		t.Fatalf("hookEventName is %q", v.Out.Event)
	}
	return v.Out.Decision, v.Out.Reason
}

// spec: I-PERSON-04
func TestThePersonConfirmsTheirMoveInTheHarnessPrompt(t *testing.T) {
	labRepo(t)
	s, n := specReview(t, "Export a document as PDF")
	dialogAnswers(t, confirm.Unavailable)
	terminalAnswers(t, "", errNoTerminal)

	printed, err := guardSays(t, "default", "andon issue move "+n+" approved --as person")
	if err != nil {
		t.Fatalf("guard refused the person's move instead of asking: %v", err)
	}
	if d, why := decision(t, printed); d != "ask" || !strings.Contains(why, "#"+n) || !strings.Contains(why, "approved") {
		t.Fatalf("guard should ask the person, naming the move; got %q: %q", d, why)
	}
	// The person allowed it, so the harness runs the command.
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err != nil {
		t.Fatalf("the move the person allowed in the prompt was refused: %v", err)
	}
	is, _ := s.Get(1)
	last := is.History[len(is.History)-1]
	if is.State != "approved" || !strings.Contains(last.Prompted, "permission prompt (default mode)") {
		t.Fatalf("state %s, recorded %q", is.State, last.Prompted)
	}
	if !strings.Contains(tracker.Status(is, tracker.Default()), "permission prompt") {
		t.Fatal("the issue's description does not say how the person confirmed")
	}

	// The pass is used up: the same command again has no confirmation.
	s, n = specReview(t, "t")
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err == nil || !strings.Contains(err.Error(), "no dialog") {
		t.Fatalf("a used pass confirmed a second move: %v", err)
	}
}

// spec: I-PERSON-04
func TestARefusedPromptLeavesNothingBehind(t *testing.T) {
	labRepo(t)
	s, n := specReview(t, "t")
	dialogAnswers(t, confirm.Unavailable)
	terminalAnswers(t, "", errNoTerminal)
	if _, err := guardSays(t, "acceptEdits", "andon issue move "+n+" approved --as person"); err != nil {
		t.Fatal(err)
	}
	// The person refused; the agent's next tool call is something else.
	if printed, err := guardSays(t, "default", "ls"); err != nil || printed != "" {
		t.Fatalf("an ordinary command: %q, %v", printed, err)
	}
	if err := issueMove(s, []string{n, "approved", "--as", "person"}); err == nil {
		t.Fatal("a refused prompt still confirmed the move")
	}
	// A pass is for one exact command.
	if _, err := guardSays(t, "default", "andon issue move "+n+" approved --as person"); err != nil {
		t.Fatal(err)
	}
	if err := issueMove(s, []string{n, "specifying", "--as", "person", "--reason", "the spec is silent on refunds"}); err == nil {
		t.Fatal("a pass for one move confirmed another")
	}
}

// spec: I-PERSON-04
func TestGuardRefusesAPersonMoveItCannotShowThePerson(t *testing.T) {
	labRepo(t)
	for _, c := range []struct{ mode, command, want string }{
		{"auto", "andon issue move 1 approved --as person", "does not ask the person"},
		{"bypassPermissions", "andon issue move 1 approved --as person", "does not ask the person"},
		{"", "andon issue move 1 approved --as person", "does not ask the person"},
		{"default", `andon issue move 1 approved --as "$(echo person)"`, "plain command"},
		{"default", "andon issue move 1 approved --as person && andon issue move 2 approved --as person", "one person move"},
		{"default", "cat .git/andon/harness-pass", "the pass"},
	} {
		printed, err := guardSays(t, c.mode, c.command)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: want a refusal saying %q, got %v (printed %q)", c.mode, c.command, c.want, err, printed)
		}
	}
	dir, _ := os.Getwd()
	if err := guard(toolCall{Paths: []string{".git/andon/harness-pass"}, Dir: dir}, "", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "git's own") {
		t.Errorf("an edit to the pass file was allowed: %v", err)
	}
	for _, ok := range []string{"andon issue move 1 building --as developer --evidence \"$f\"", "andon issue show 1", "git status"} {
		if printed, err := guardSays(t, "auto", ok); err != nil || printed != "" {
			t.Errorf("%q: %q, %v", ok, printed, err)
		}
	}
}

// spec: I-PERSON-04
func TestGuardReadsThePermissionMode(t *testing.T) {
	c, err := readToolCall(strings.NewReader(`{"permission_mode":"default","cwd":"/r","tool_input":{"command":"ls"}}`))
	if err != nil || c.Mode != "default" {
		t.Fatalf("got %+v, %v", c, err)
	}
}
