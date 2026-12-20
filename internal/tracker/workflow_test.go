package tracker

import (
	"strings"
	"testing"
	"time"
)

var builtinRoles = []string{"pm", "architect", "developer", "tester", "reviewer"}

// spec: B-WORKFLOW-01
func TestTheBuiltInWorkflowIsValid(t *testing.T) {
	w, err := Default().Ready(builtinRoles)
	if err != nil {
		t.Fatal(err)
	}
	if !w.Equal(Default()) {
		t.Fatal("Ready changed the built-in workflow")
	}
}

// spec: B-WORKFLOW-01
func TestAWorkflowThatCannotWorkIsRefusedWithEveryReason(t *testing.T) {
	w := Default()
	w.States["design-review"] = State{Role: "designer", Means: "x"}
	w.Moves = append(w.Moves,
		Edge{From: "nowhere", To: "building"},
		Edge{From: "verifying", To: "limbo"},
		Edge{From: "verifying", To: "reviewing", Accepts: []string{"photo"}, Checks: []string{"vibes"}},
	)
	_, err := w.Ready(builtinRoles)
	if err == nil {
		t.Fatal("accepted")
	}
	for _, want := range []string{
		`design-review belongs to "designer", which is not a role`,
		"no move leaves design-review",
		"nowhere → building: the from-state is not in states",
		"verifying → limbo: the to-state is not in states",
		`unknown evidence "photo"`,
		`unknown check "vibes"`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

// withDesignReview adds a designer's step between verifying and reviewing.
func withDesignReview() Workflow {
	w := Default()
	w.States["design-review"] = State{Role: "designer", Means: "the designer checks what the user sees"}
	var moves []Edge
	for _, e := range w.Moves {
		if e.From == "verifying" && e.To == "reviewing" {
			e.To = "design-review"
		}
		moves = append(moves, e)
	}
	w.Moves = append(moves, Edge{From: "design-review", To: "reviewing", Accepts: ev(FileEv)})
	return w
}

// spec: B-WORKFLOW-01
func TestARepoCanAddAStepForANewRole(t *testing.T) {
	w, err := withDesignReview().Ready(append(builtinRoles, "designer"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	file := Proof{Kind: FileEv, Ref: "out.txt", Hash: "abc"}
	is := Issue{ID: 1, Type: "feature", State: "verifying"}
	if _, _, err := Move(is, w, "reviewing", "tester", file, now); err == nil {
		t.Fatal("the tester skipped the designer's step")
	}
	is, _, err = Move(is, w, "design-review", "tester", file, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Move(is, w, "reviewing", "tester", file, now); err == nil {
		t.Fatal("the tester made the designer's move")
	}
	if is, _, err = Move(is, w, "reviewing", "designer", file, now); err != nil || is.State != "reviewing" {
		t.Fatalf("the designer's move: %v, %s", err, is.State)
	}
}

// spec: B-WORKFLOW-02
func TestAnIssueIsAuditedAgainstItsOwnWorkflow(t *testing.T) {
	w, err := withDesignReview().Ready(append(builtinRoles, "designer"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	file := Proof{Kind: FileEv, Ref: "out.txt", Hash: "abc"}
	is := Issue{ID: 1, Type: "feature", State: "proposed"}
	for _, step := range []struct{ to, by string }{
		{"specifying", "pm"}, {"spec-review", "pm"}, {"approved", "person"}, {"planning", "architect"},
	} {
		if is, _, err = Move(is, w, step.to, step.by, file, now); err != nil {
			t.Fatal(err)
		}
	}
	is.History = append(is.History,
		Event{From: "planning", To: "accepting", Actor: "architect", Evidence: "plan", EvidenceHash: "p", At: now},
		Event{From: "accepting", To: "building", Actor: "tester", Evidence: "acceptance", EvidenceHash: "a", At: now},
		Event{From: "building", To: "verifying", Actor: "developer", Evidence: "gate", EvidenceHash: "g", At: now},
		Event{From: "verifying", To: "design-review", Actor: "tester", Evidence: "t", EvidenceHash: "t", At: now},
		Event{From: "design-review", To: "reviewing", Actor: "designer", Evidence: "d", EvidenceHash: "d", At: now},
	)
	is.State = "reviewing"
	if got := Audit(is, w); len(got) != 0 {
		t.Fatalf("its own workflow reports: %v", got)
	}
	if got := strings.Join(Audit(is, Default()), "\n"); !strings.Contains(got, "no move verifying → design-review") {
		t.Fatalf("the built-in workflow should not accept the designer's step, got: %s", got)
	}
}

func TestAChangedWorkflowHasADifferentFingerprint(t *testing.T) {
	a, b := Default(), Default()
	if a.Hash() != b.Hash() || a.Hash() == withDesignReview().Hash() {
		t.Fatal("fingerprints do not follow the workflow")
	}
}

// spec: B-WORKFLOW-03
func TestByDefaultThePersonApprovesOnlyTheSpec(t *testing.T) {
	w := Default()
	if got := w.Next("spec-review"); got != "person" {
		t.Fatalf("spec-review is %s's turn; the person approves every spec", got)
	}
	if got := w.Next("merge-ready"); got != "reviewer" {
		t.Fatalf("merge-ready is %s's turn; with no merge approval the reviewer merges", got)
	}
	now := time.Now()
	is := Issue{ID: 1, Type: "feature", State: "merge-ready"}
	if is, _, err := Move(is, w, Done, "reviewer", Proof{}, now); err != nil || is.State != Done {
		t.Fatalf("the reviewer could not finish a merged issue: %v", err)
	}
	if _, _, err := Move(is, w, Done, "person", Proof{}, now); err != nil {
		t.Fatalf("the person may still make a move whose approval is off: %v", err)
	}
	if _, _, err := Move(Issue{ID: 2, State: "spec-review"}, w, "approved", "pm", Proof{}, now); err == nil {
		t.Fatal("the pm approved its own spec")
	}
}

// spec: B-WORKFLOW-03
func TestApprovalsAddOrRemoveThePersonsStops(t *testing.T) {
	w := Default()
	w.Approvals = []string{"spec-review", "merge-ready"}
	w = w.WithActors()
	if got := w.Next("merge-ready"); got != "person" {
		t.Fatalf("approvals lists merge-ready, yet it is %s's turn", got)
	}
	if _, _, err := Move(Issue{ID: 1, State: "merge-ready"}, w, Done, "reviewer", Proof{}, time.Now()); err == nil {
		t.Fatal("the reviewer merged past the person's merge approval")
	}
	w.Approvals = []string{}
	w = w.WithActors()
	if got := w.Next("spec-review"); got != "pm" {
		t.Fatalf("with no approvals spec-review is %s's turn, want the pm's", got)
	}
	if a, b := Default(), w; a.Equal(b) {
		t.Fatal("a workflow with other approvals has the same fingerprint")
	}
}

// spec: B-WORKFLOW-03
func TestAnApprovalMustNameAPersonState(t *testing.T) {
	w := Default()
	w.Approvals = []string{"building", "limbo"}
	_, err := w.Ready(builtinRoles)
	if err == nil {
		t.Fatal("accepted approvals for states that are not the person's")
	}
	for _, want := range []string{`approvals: building is the developer's state`, `approvals: "limbo" is not a state`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in:\n%v", want, err)
		}
	}
	w = Default()
	w.States["merge-ready"] = State{Role: "person", Means: "x", Agent: "designer"}
	if _, err := w.Ready(builtinRoles); err == nil || !strings.Contains(err.Error(), `merge-ready names agent "designer"`) {
		t.Fatalf("an unknown agent role was accepted: %v", err)
	}
}
