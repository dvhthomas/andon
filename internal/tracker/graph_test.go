package tracker

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func file(h string) Proof { return Proof{Kind: FileEv, Ref: "out.txt", Hash: h} }
func gate(tree string) Proof {
	return Proof{Kind: GateEv, Ref: "gate.txt", Hash: "g" + tree, Tree: tree}
}
func reason(s string) Proof  { return Proof{Kind: ReasonEv, Ref: s} }
func specID(id string) Proof { return Proof{Kind: SpecEv, Ref: id, Hash: "spec"} }

func pass(t *testing.T, is Issue, tree string, failures int) (Issue, string) {
	t.Helper()
	is, note, err := Pass(is, Default(), "developer", tree, failures, true, file("out-"+tree), now)
	if err != nil {
		t.Fatalf("pass %s: %v", tree, err)
	}
	return is, note
}

func mustMove(t *testing.T, is Issue, to, actor string, p Proof) Issue {
	t.Helper()
	is, note, err := Move(is, Default(), to, actor, p, now)
	if err != nil || note != "" {
		t.Fatalf("move to %s: err=%v note=%q", to, err, note)
	}
	return is
}

func building(t *testing.T) Issue {
	is := Issue{ID: 1, Type: "feature", State: mustStart(t, "feature")}
	is = mustMove(t, is, "specifying", "pm", Proof{})
	is = mustMove(t, is, "spec-review", "pm", file("spec"))
	is = mustMove(t, is, "approved", "person", Proof{})
	is = mustMove(t, is, "planning", "architect", Proof{})
	is = mustMove(t, is, "accepting", "architect", file("plan"))
	return mustMove(t, is, "building", "tester", file("acceptance"))
}

// green records a clean pass on tree and moves to verifying with its gate.
func green(t *testing.T, is Issue, tree string) Issue {
	is, _ = pass(t, is, tree, 0)
	return mustMove(t, is, "verifying", "developer", gate(tree))
}

// spec: B-GRAPH-01
func TestAFeatureReachesDoneOnEvidence(t *testing.T) {
	is := building(t)
	is = green(t, is, "t1")
	is = mustMove(t, is, "reviewing", "tester", file("report"))
	is = mustMove(t, is, "merge-ready", "reviewer", gate("t1"))
	is = mustMove(t, is, "done", "person", Proof{})
	if len(is.History) != 11 {
		t.Errorf("history has %d events, want 11", len(is.History))
	}
}

// spec: B-GRAPH-01
func TestOnlyTheEdgesActorMayMove(t *testing.T) {
	is := Issue{ID: 1, State: "spec-review"}
	if _, _, err := Move(is, Default(), "approved", "pm", Proof{}, now); err == nil || !strings.Contains(err.Error(), "is for person") {
		t.Fatalf("pm approving its own spec: got %v", err)
	}
}

// spec: B-GRAPH-01
func TestAMoveThatIsNotAnEdgeIsRefusedWithTheLegalMoves(t *testing.T) {
	is := Issue{ID: 1, State: "building"}
	_, _, err := Move(is, Default(), "done", "developer", gate("g"), now)
	if err == nil || !strings.Contains(err.Error(), "moves are verifying") {
		t.Fatalf("got %v", err)
	}
}

// spec: B-GRAPH-02
func TestBuildingToVerifyingNeedsAGatePassNotJustAFile(t *testing.T) {
	is, _ := pass(t, building(t), "t1", 0)
	if _, _, err := Move(is, Default(), "verifying", "developer", file("claims it works"), now); err == nil {
		t.Fatal("a plain file was accepted as a gate pass")
	}
}

// spec: B-GRAPH-02
func TestReworkWithoutEvidenceIsRefused(t *testing.T) {
	is := green(t, building(t), "t1")
	if _, _, err := Move(is, Default(), "building", "tester", Proof{}, now); err == nil {
		t.Fatal("rework accepted with no failing output")
	}
}

// spec: B-GRAPH-04
func TestASmallChangeIsPlannedInOneSentence(t *testing.T) {
	is := Issue{ID: 1, State: "planning"}
	if _, _, err := Move(is, Default(), "accepting", "architect", Proof{}, now); err == nil {
		t.Fatal("planning ended with no plan at all")
	}
	mustMove(t, is, "accepting", "architect", reason("one line in eval.go, nothing else touched"))
}

// spec: I-LOOP-01
func TestThirdReturnOnOneEdgeGoesToAPerson(t *testing.T) {
	is := building(t)
	trees := []string{"a", "b", "c"}
	for i := range Default().MaxReturns {
		is = green(t, is, trees[i])
		is = mustMove(t, is, "building", "tester", file("fail"))
	}
	is = green(t, is, trees[2])
	is, note, err := Move(is, Default(), "building", "tester", file("fail"), now)
	if err != nil || is.State != NeedsPerson || !strings.Contains(note, "safety exit") {
		t.Fatalf("state=%s note=%q err=%v", is.State, note, err)
	}
	if _, _, err := Move(is, Default(), "building", "developer", Proof{}, now); err == nil {
		t.Fatal("an agent moved an issue that needs a person")
	}
	if is, _, err = Move(is, Default(), "building", "person", reason("try a smaller slice"), now); err != nil || is.State != "building" {
		t.Fatalf("person could not release it: %v", err)
	}
}

// spec: I-LOOP-01
func TestAPassThatFixesNothingIsNoProgress(t *testing.T) {
	is := building(t)
	is, _ = pass(t, is, "t1", 4)
	// Different output, same failure count: the first lab run counted this as progress.
	is, note := pass(t, is, "t2", 4)
	if is.State != NeedsPerson || !strings.Contains(note, "no progress") {
		t.Fatalf("state=%s note=%q", is.State, note)
	}
}

// spec: I-LOOP-01
func TestBuildPassesExitAtTheCap(t *testing.T) {
	is := building(t)
	for i := range Default().MaxPasses {
		var note string
		is, note = pass(t, is, string(rune('a'+i)), 10-i)
		if note != "" {
			t.Fatalf("exit fired early at pass %d: %s", i+1, note)
		}
	}
	is, note := pass(t, is, "z", 1)
	if is.State != NeedsPerson || !strings.Contains(note, "passes without finishing") {
		t.Fatalf("state=%s note=%q", is.State, note)
	}
}

// spec: B-GRAPH-05
func TestBuildingEndsOnlyOnARecordedCleanPassOfTheSameTree(t *testing.T) {
	is := building(t)
	if _, _, err := Move(is, Default(), "verifying", "developer", gate("t1"), now); err == nil || !strings.Contains(err.Error(), "no recorded build pass") {
		t.Fatalf("no pass: got %v", err)
	}
	is, _ = pass(t, is, "t1", 2)
	if _, _, err := Move(is, Default(), "verifying", "developer", gate("t1"), now); err == nil || !strings.Contains(err.Error(), "2 failures") {
		t.Fatalf("failing pass: got %v", err)
	}
	is, _ = pass(t, is, "t2", 0)
	if _, _, err := Move(is, Default(), "verifying", "developer", gate("t3"), now); err == nil || !strings.Contains(err.Error(), "last recorded pass") {
		t.Fatalf("gate for an unrecorded tree: got %v", err)
	}
	mustMove(t, is, "verifying", "developer", gate("t2"))
}

// spec: B-GRAPH-05
func TestTheSameTreeCannotBeRecordedTwice(t *testing.T) {
	is, _ := pass(t, building(t), "t1", 3)
	if _, _, err := Pass(is, Default(), "developer", "t1", 2, true, file("x"), now); err == nil {
		t.Fatal("a second pass on an unchanged tree was recorded")
	}
}

// spec: B-BUG-01
func TestABugIsApprovedOnlyAgainstASpecID(t *testing.T) {
	is := Issue{ID: 2, Type: "bug", State: mustStart(t, "bug")}
	is = mustMove(t, is, "reproducing", "tester", Proof{})
	if _, _, err := Move(is, Default(), "cited", "tester", Proof{}, now); err == nil {
		t.Fatal("bug marked reproduced without a failing test")
	}
	is = mustMove(t, is, "cited", "tester", file("repro"))
	if _, _, err := Move(is, Default(), "approved", "pm", reason("I added B-API-03 to the spec"), now); err == nil {
		t.Fatal("a sentence claiming a spec change was accepted in place of a spec ID")
	}
	mustMove(t, is, "approved", "pm", specID("B-API-03"))
}

// spec: B-BUG-01
func TestABugTheSpecCannotSettleGoesToAPerson(t *testing.T) {
	is := Issue{ID: 2, State: "cited"}
	is = mustMove(t, is, NeedsPerson, "pm", reason("spec says nothing about empty input"))
	if Default().Next(is.State) != "person" {
		t.Fatal("spec gap did not reach a person")
	}
}

// spec: B-BRANCH-03
func TestReturnedWorkMayNotDeclareNothingLearned(t *testing.T) {
	is := Issue{ID: 1, Returns: map[string]int{"verifying>building": 1}}
	if err := LearnedNoneRefused(is, true); err == nil {
		t.Fatal("a returned issue declared Learned: none")
	}
	if err := LearnedNoneRefused(is, false); err != nil {
		t.Fatalf("a named record was refused: %v", err)
	}
	if err := LearnedNoneRefused(Issue{ID: 2}, true); err != nil {
		t.Fatalf("a clean issue may declare none: %v", err)
	}
}

// spec: B-GRAPH-03
func TestReadySkipsBlockedAndDoneWork(t *testing.T) {
	all := []Issue{
		{ID: 1, State: "building"},
		{ID: 2, State: "approved", BlockedBy: []int{1}},
		{ID: 3, State: "done"},
		{ID: 4, State: "approved", BlockedBy: []int{3}},
	}
	r := Ready(all, func(Issue) Workflow { return Default() })
	if len(r["developer"]) != 1 || len(r["architect"]) != 1 || r["architect"][0].ID != 4 {
		t.Fatalf("got %+v", r)
	}
}

// spec: B-GRAPH-06
func TestOverlapWithWorkWaitingToMergeBlocks(t *testing.T) {
	self := Issue{ID: 2, Repo: "r"}
	others := []Issue{
		{ID: 1, Repo: "r", State: "merge-ready", Branch: "bug/1"},
		{ID: 3, Repo: "r", State: "building", Branch: "feat/3"},
		{ID: 4, Repo: "other", State: "merge-ready"},
		{ID: 5, Repo: "r", State: "done"},
	}
	theirs := map[int][]string{1: {"eval.go", "main.go"}, 3: {"eval.go"}, 4: {"eval.go"}, 5: {"eval.go"}}
	blocking, warnings := Overlaps(self, []string{"eval.go", "eval_test.go"}, others, theirs, func(o Issue) bool { return Default().WaitsForMerge(o.State) })
	if len(blocking) != 1 || !strings.Contains(blocking[0], "#1") || len(warnings) != 1 || !strings.Contains(warnings[0], "#3") {
		t.Fatalf("blocking=%v warnings=%v", blocking, warnings)
	}
}

// spec: B-GRAPH-08
func TestAPersonCanPullAnyOpenIssue(t *testing.T) {
	is := Issue{ID: 1, State: "approved"}
	if _, _, err := Move(is, Default(), NeedsPerson, "pm", reason("I want to stop this"), now); err == nil {
		t.Fatal("an agent pulled an issue to needs-person without an edge")
	}
	if _, _, err := Move(is, Default(), NeedsPerson, "person", Proof{}, now); err == nil {
		t.Fatal("a person pulled an issue without saying why")
	}
	is = mustMove(t, is, NeedsPerson, "person", reason("its spec ID collides with #2"))
	mustMove(t, is, "cited", "person", reason("renumber the spec item, then approve again"))
	if _, _, err := Move(Issue{ID: 2, State: "done"}, Default(), NeedsPerson, "person", reason("reopen it please"), now); err == nil {
		t.Fatal("a done issue was pulled")
	}
}

// A move to the state the issue is already in records nothing, so it is
// refused rather than written to the history (where the audit rejects it).
// spec: B-AUDIT-01
func TestAMoveToTheSameStateIsRefused(t *testing.T) {
	is := Issue{ID: 1, Type: "feature", State: NeedsPerson}
	if _, _, err := Move(is, Default(), NeedsPerson, "person", Proof{Kind: ReasonEv, Ref: "pulled aside once more"}, time.Now()); err == nil {
		t.Fatal("needs-person → needs-person was accepted")
	}
}

func mustStart(t *testing.T, typ string) string {
	t.Helper()
	s, err := Default().StartOf(typ)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// spec: I-LOOP-01
// A person who sends a stuck issue back to building gives it a fresh start:
// the pass count begins again, as it does on every other way into building.
func TestThePersonReturningAnIssueToBuildingResetsItsPasses(t *testing.T) {
	w := Default()
	now := time.Now()
	gate := Proof{Kind: FileEv, Ref: "gate.txt", Hash: "g"}
	is := Issue{ID: 1, Type: "feature", State: "building"}
	is, _, _ = Pass(is, w, "developer", "t1", 0, true, gate, now)
	is, note, _ := Pass(is, w, "developer", "t2", 1, true, gate, now)
	if is.State != NeedsPerson || note == "" {
		t.Fatalf("a pass with more failures should stop the issue: %s, %q", is.State, note)
	}
	is, _, err := Move(is, w, "building", "person", Proof{Kind: ReasonEv, Ref: "try the failing test first"}, now)
	if err != nil {
		t.Fatal(err)
	}
	is, note, err = Pass(is, w, "developer", "t3", 1, true, gate, now)
	if err != nil || note != "" || is.State != "building" || is.Passes != 1 {
		t.Fatalf("after the person's return: state %s, pass %d, note %q, err %v", is.State, is.Passes, note, err)
	}
}

// spec: I-LOOP-01
// Without a failure_line, a failing pass knows only that it failed, not how
// many cases did, so only the pass cap stops the build.
func TestUncountedFailuresStopOnlyAtThePassCap(t *testing.T) {
	w := Default()
	gate := Proof{Kind: FileEv, Ref: "gate.txt", Hash: "g"}
	is := Issue{ID: 1, Type: "feature", State: "building"}
	for i := 1; i <= w.MaxPasses; i++ {
		var note string
		var err error
		is, note, err = Pass(is, w, "developer", fmt.Sprintf("t%d", i), 1, false, gate, now)
		if err != nil || note != "" {
			t.Fatalf("pass %d of %d stopped the build: %q %v", i, w.MaxPasses, note, err)
		}
	}
	is, note, _ := Pass(is, w, "developer", "last", 1, false, gate, now)
	if is.State != NeedsPerson || !strings.Contains(note, "passes without finishing") {
		t.Fatalf("the pass cap should still stop the build: %s %q", is.State, note)
	}
}

// spec: I-LOOP-01
func TestThePersonSaysWhyWhenTakingAnIssueOutOfNeedsPerson(t *testing.T) {
	is := Issue{ID: 1, Type: "feature", State: NeedsPerson}
	if _, _, err := Move(is, Default(), "building", "person", Proof{}, time.Now()); err == nil {
		t.Fatal("an issue left needs-person without a reason")
	}
	if _, _, err := Move(is, Default(), "building", "person", Proof{Kind: ReasonEv, Ref: "the fix is clear now"}, time.Now()); err != nil {
		t.Fatal(err)
	}
}
