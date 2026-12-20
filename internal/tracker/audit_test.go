package tracker

import (
	"strings"
	"testing"
	"time"
)

// A feature taken properly from proposed to verifying, through the real
// Move and Pass functions, so the history is what andon writes.
func honest(t *testing.T) Issue {
	t.Helper()
	at := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	is := Issue{ID: 1, Type: "feature", State: "proposed"}
	step := func(to, actor string, p Proof) {
		t.Helper()
		at = at.Add(time.Minute)
		var err error
		if is, _, err = Move(is, Default(), to, actor, p, at); err != nil {
			t.Fatal(err)
		}
	}
	step("specifying", "pm", Proof{})
	step("spec-review", "pm", Proof{Kind: FileEv, Ref: "spec.md", Hash: "h1"})
	step("approved", "person", Proof{})
	step("planning", "architect", Proof{})
	step("accepting", "architect", Proof{Kind: ReasonEv, Ref: "one change in eval.go"})
	step("building", "tester", Proof{Kind: FileEv, Ref: "acceptance.txt", Hash: "h0"})
	var err error
	if is, _, err = Pass(is, Default(), "developer", "tree1", 0, true, Proof{Kind: GateEv, Ref: "gate.txt", Hash: "h2", Tree: "tree1"}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	is.History = append(is.History, Event{From: "building", To: "building", Actor: "andon", Evidence: "red.txt", EvidenceHash: "h3", Note: "red", At: at.Add(time.Second)})
	step("verifying", "developer", Proof{Kind: GateEv, Ref: "gate.txt", Hash: "h2", Tree: "tree1"})
	return is
}

// spec: B-AUDIT-01
func TestAnHonestHistoryReplaysCleanly(t *testing.T) {
	if got := Audit(honest(t), Default()); len(got) != 0 {
		t.Fatalf("honest history reported %v", got)
	}
}

// spec: B-AUDIT-01
func TestATamperedHistoryIsReported(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Issue)
		want string
	}{
		{"state edited by hand", func(is *Issue) { is.State = "merge-ready" }, "ends in merge-ready but its history ends in verifying"},
		{"an event removed", func(is *Issue) { is.History = append(is.History[:2], is.History[3:]...) }, "leaves approved, but the issue was in spec-review"},
		{"a move by the wrong role", func(is *Issue) { is.History[2].Actor = "pm" }, "spec-review → approved is for person, not pm"},
		{"a move without its evidence", func(is *Issue) { is.History[1].EvidenceHash = "" }, "specifying → spec-review needs"},
		{"an edge that does not exist", func(is *Issue) { is.History[3].To = "building"; is.History[4].From = "building" }, "no move approved → building"},
		{"time running backwards", func(is *Issue) { is.History[3].At = is.History[1].At }, "is earlier than the event before it"},
		{"a stray same-state event", func(is *Issue) { is.History[1].To = "specifying"; is.History[1].From = "specifying" }, "records no move"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			is := honest(t)
			tc.edit(&is)
			got := strings.Join(Audit(is, Default()), "\n")
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want a finding containing %q, got:\n%s", tc.want, got)
			}
		})
	}
}

// spec: B-AUDIT-01
func TestPullsSafetyExitsAndSpinOffsAreLegal(t *testing.T) {
	at := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	is := Issue{ID: 2, Type: "feature", State: "specifying", History: []Event{
		{To: "proposed", Actor: "pm", Note: "spun off from #1", At: at},
		{From: "proposed", To: "specifying", Actor: "pm", At: at.Add(time.Minute)},
		{From: "specifying", To: NeedsPerson, Actor: "person", Evidence: "this needs a decision", Note: "pulled by the person", At: at.Add(2 * time.Minute)},
		{From: NeedsPerson, To: "specifying", Actor: "person", At: at.Add(3 * time.Minute)},
	}}
	if got := Audit(is, Default()); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
