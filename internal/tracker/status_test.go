package tracker

import (
	"strings"
	"testing"
	"time"
)

// spec: B-TRACK-06
func TestTheStatusSaysWhoseTurnItIsInPlainWords(t *testing.T) {
	w := Default()
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	is := Issue{ID: 7, Type: "feature", State: "building", History: []Event{{From: "planning", To: "building", Actor: "architect", At: at}}}

	got := Status(is, w)
	for _, want := range []string{"Waiting on the developer agent", "the developer is writing the code and its tests", "Nothing is needed from you", "planning → building by architect, 2026-12-15 10:00 UTC"} {
		if !strings.Contains(got, want) {
			t.Errorf("an agent's turn: missing %q in\n%s", want, got)
		}
	}

	is.State = "spec-review"
	got = Status(is, w)
	for _, want := range []string{"Waiting on you", "the spec waits for the person's approval", "`andon issue move 7 approved --as person`", "`andon issue move 7 specifying --as person --reason \"...\"`"} {
		if !strings.Contains(got, want) {
			t.Errorf("the person's turn: missing %q in\n%s", want, got)
		}
	}

	is.State = NeedsPerson
	is.History = append(is.History, Event{From: "building", To: NeedsPerson, Actor: "andon", Evidence: "five build passes without a clean gate", At: at})
	got = Status(is, w)
	if !strings.Contains(got, "Waiting on you") || !strings.Contains(got, "five build passes without a clean gate") || !strings.Contains(got, "andon issue move 7 STATE --as person --reason") {
		t.Errorf("needs-person does not say why and what to run:\n%s", got)
	}

	is.State = Done
	if got = Status(is, w); !strings.Contains(got, "Done. Nothing is needed from you") || strings.Contains(got, "Waiting on") {
		t.Errorf("a done issue:\n%s", got)
	}
}

// spec: B-TRACK-06
func TestAGitHubIssueDescriptionFollowsEveryAndonWrite(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "proposed"} }); err != nil {
		t.Fatal(err)
	}
	if body := f.issues[1].body; !strings.Contains(body, "Waiting on the pm agent") {
		t.Fatalf("a new issue's description does not say whose turn it is:\n%s", body)
	}
	if _, err := gh.Update(1, func(cur Issue) (Issue, error) {
		cur.State = "spec-review"
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	if body := f.issues[1].body; !strings.Contains(body, "Waiting on you") || !strings.Contains(body, "andon issue move 1 approved --as person") {
		t.Fatalf("after a move the description is stale:\n%s", body)
	}
	if findings := gh.Verify(mustGet(t, gh, 1)); len(findings) > 0 {
		t.Fatalf("the description andon wrote is reported as a change around andon: %v", findings)
	}
}

func mustGet(t *testing.T, gh GitHub, id int) Issue {
	t.Helper()
	is, err := gh.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// spec: I-PERSON-01
func TestTheStatusShowsWordsRelayedFromThePerson(t *testing.T) {
	is := Issue{ID: 7, State: "approved", History: []Event{{From: "spec-review", To: "approved", Actor: "person", Said: "yes, approve it", At: time.Now()}}}
	if got := Status(is, Default()); !strings.Contains(got, `relayed by an agent: "yes, approve it"`) {
		t.Fatalf("a relayed approval is not shown as relayed:\n%s", got)
	}
}
