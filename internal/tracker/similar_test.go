package tracker

import "testing"

// Titles from lab run 2, where two testers filed the same question.
const (
	t7 = `Should a line whose value is 0 carry "value":0 in the /api/eval JSON? Today omitempty drops it, so 'a = 0' comes back with no value field, the same shape B-EVAL-15 uses for 'no value'.`
	t8 = `A line whose value is 0 sends no "value" key from /api/eval (Line.Value is omitempty), the same JSON as a line with no value (B-EVAL-15). Must 0 be sent as "value":0?`
	t2 = `Parentheses group an expression, e.g. a = (1 + 2) * 3`
	t3 = `A power operator: a = 2 ^ 10 is 1024`
)

// spec: B-GRAPH-09
func TestANewIssueLikeAnOpenOneIsFlagged(t *testing.T) {
	open := []Issue{
		{ID: 7, Repo: "calc", State: "proposed", Title: t7},
		{ID: 2, Repo: "calc", State: "building", Title: t2},
		{ID: 9, Repo: "calc", State: "done", Title: t8},       // done: not a duplicate of open work
		{ID: 10, Repo: "other", State: "proposed", Title: t8}, // another repo
	}
	got := Similar("calc", t8, open)
	if len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("want #7 only, got %v", got)
	}
	if got := Similar("calc", t3, open); len(got) != 0 {
		t.Errorf("an unrelated title was flagged: %v", got)
	}
}

// spec: B-TRACK-07
func TestAnIssueIsFoundFromPlainWords(t *testing.T) {
	all := []Issue{
		{ID: 1, Title: "Dates in exports use the wrong time zone", State: "approved"},
		{ID: 2, Title: "Export a document as PDF", State: "planning"},
		{ID: 3, Title: "Fix the date picker on phones", State: "building"},
		{ID: 4, Title: "Date parsing crash", State: Done},
	}
	next := func(is Issue) string { return Default().Next(is.State) }

	got := Find(all, "the date bug in exports", "", next)
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 3 {
		t.Fatalf("best match first, done issues left out: %+v", got)
	}
	got = Find(all, "", "architect", next)
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatalf("no words: every open issue waiting on the role: %+v", got)
	}
	if got = Find(all, "date", "developer", next); len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("words and a role together: %+v", got)
	}
	if got = Find(all, "invoices", "", next); len(got) != 0 {
		t.Fatalf("nothing should match: %+v", got)
	}
}
