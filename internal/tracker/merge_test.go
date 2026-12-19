package tracker

import (
	"testing"
	"time"
)

// spec: B-WORKFLOW-04
func TestAnIssueClosedByAMergedPullRequestIsFound(t *testing.T) {
	refs := []mergeRef{
		{URL: "https://github.com/lab/issues/pull/7", MergedAt: "2026-12-19T00:10:00Z"},
		{URL: "https://github.com/lab/issues/pull/9", MergedAt: "2026-12-19T01:07:58Z"},
	}
	if url, ok := closedByMerge("2026-12-19T01:07:59Z", refs); !ok || url != refs[1].URL {
		t.Fatalf("got %q %v, want the pull request merged as the issue closed", url, ok)
	}
	if _, ok := closedByMerge("2026-12-19T03:00:00Z", refs); ok {
		t.Fatal("an issue closed long after any merge was taken as closed by one")
	}
	if _, ok := closedByMerge("2026-12-19T01:07:59Z", nil); ok {
		t.Fatal("an issue with no merged pull request was taken as closed by one")
	}
}

// spec: B-WORKFLOW-04
func TestAMergeFinishesAnIssueWhoeverItWasWaitingOn(t *testing.T) {
	w := Default()
	w.Approvals = []string{"spec-review", "merge-ready"} // the person's turn at merge-ready
	is := Issue{ID: 3, State: "merge-ready"}
	got, _, err := Move(is, w, Done, MergedActor, Proof{Kind: MergeEv, Ref: "https://github.com/lab/issues/pull/9"}, time.Now())
	if err != nil {
		t.Fatalf("the merge did not finish the issue: %v", err)
	}
	if got.State != Done || got.History[len(got.History)-1].Evidence != "https://github.com/lab/issues/pull/9" {
		t.Fatalf("got %+v", got.History)
	}
	if _, _, err := Move(Issue{ID: 3, State: "reviewing"}, w, "merge-ready", MergedActor, Proof{Kind: MergeEv, Ref: "x"}, time.Now()); err == nil {
		t.Fatal("a merge made a move other than the one to done")
	}
	if _, _, err := Move(is, w, Done, MergedActor, Proof{}, time.Now()); err == nil {
		t.Fatal("a merge with no pull request finished the issue")
	}
}

// spec: B-WORKFLOW-04
func TestTheAuditAcceptsTheMergesMove(t *testing.T) {
	w := Default()
	is := Issue{ID: 3, State: "merge-ready"}
	done, _, err := Move(is, w, Done, MergedActor, Proof{Kind: MergeEv, Ref: "https://github.com/lab/issues/pull/9"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if bad := legal(w, done.History[0], map[string]int{}); bad != "" {
		t.Fatalf("the audit refused the merge's move: %s", bad)
	}
	forged := Event{From: "reviewing", To: "merge-ready", Actor: MergedActor, Evidence: "x"}
	if legal(w, forged, map[string]int{}) == "" {
		t.Fatal("the audit took a merge's move to a state other than done")
	}
}
