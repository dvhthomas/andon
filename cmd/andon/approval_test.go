package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/tracker"
)

// approvingStore is a tracker whose GitHub comments are given: the comment
// checks themselves are the tracker's, tested beside it.
type approvingStore struct {
	tracker.Backend
	comments map[int64]tracker.Approval
	asked    []int64
}

func (a *approvingStore) Approval(issue int, id int64, person string) (tracker.Approval, error) {
	a.asked = append(a.asked, id)
	c, ok := a.comments[id]
	if !ok || !strings.EqualFold(c.Login, person) {
		return tracker.Approval{}, errors.New("not the person's comment")
	}
	return c, nil
}

func githubPerson(t *testing.T) {
	t.Helper()
	personConfirm(t, "github\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
}

// spec: I-PERSON-03
func TestThePersonsCommentOnTheIssueMakesTheirMove(t *testing.T) {
	labRepo(t)
	githubPerson(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = "/nonexistent/tty"
	local, _ := store()
	url := "https://github.com/lab/issues/issues/1#issuecomment-"
	s := &approvingStore{Backend: local, comments: map[int64]tracker.Approval{
		11: {URL: url + "11", Login: "dvhthomas", Verb: "approve"},
		12: {URL: url + "12", Login: "dvhthomas", Verb: "revise", Reason: "the phone layout is missing"},
		13: {URL: url + "13", Login: "dvhthomas", App: "claude", Verb: "approve"},
	}}
	newIssue := func() string {
		is, _ := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
		})
		return strconv.Itoa(is.ID)
	}

	n := newIssue()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{n, "approved", "--as", "pm", "--comment", "11"}, "--comment"},
		{[]string{n, "approved", "--as", "person", "--comment", "eleven"}, "comment ID or its URL"},
		{[]string{n, "approved", "--as", "person", "--comment", "99"}, "not the person's comment"},
		{[]string{n, "approved", "--as", "person", "--comment", "12"}, "/approve"},
		{[]string{n, "specifying", "--as", "person", "--comment", "11"}, "/revise"},
		{[]string{n, "approved", "--as", "person", "--comment", "11", "--said", "yes"}, "one of --said and --comment"},
	} {
		if err := issueMove(s, c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("issue move %v: want a refusal containing %q, got %v", c.args, c.want, err)
		}
	}
	if got, _ := s.Get(1); got.State != "spec-review" {
		t.Fatalf("a refused move changed the issue: %s", got.State)
	}

	if err := issueMove(s, []string{n, "approved", "--as", "person", "--comment", url + "11"}); err != nil {
		t.Fatalf("the person's /approve comment did not make the move: %v", err)
	}
	got, _ := s.Get(1)
	if e := got.History[len(got.History)-1]; got.State != "approved" || e.Approved != "/approve by @dvhthomas: "+url+"11" {
		t.Fatalf("state %s, event %+v", got.State, e)
	}
	out := captureStdout(t, func() error { return run([]string{"issue", "show", n}) })
	if !strings.Contains(out, "confirmed on GitHub: /approve by @dvhthomas") {
		t.Fatalf("issue show hides how the move was confirmed:\n%s", out)
	}

	n = newIssue()
	if err := issueMove(s, []string{n, "specifying", "--as", "person", "--comment", "12"}); err != nil {
		t.Fatalf("the person's /revise comment did not send the spec back: %v", err)
	}
	got, _ = s.Get(2)
	if e := got.History[len(got.History)-1]; got.State != "specifying" || e.Evidence != "the phone layout is missing" {
		t.Fatalf("a /revise did not record its reason: state %s, event %+v", got.State, e)
	}

	n = newIssue()
	if err := issueMove(s, []string{n, "approved", "--as", "person", "--comment", "13"}); err != nil {
		t.Fatalf("an approval relayed through an app was refused: %v", err)
	}
	got, _ = s.Get(3)
	if e := got.History[len(got.History)-1]; !strings.Contains(e.Approved, "through the claude app") {
		t.Fatalf("a relayed approval is not marked as relayed: %+v", e)
	}
}

// spec: I-PERSON-03
func TestACommentConfirmsNothingUnlessTheRepoSaysSo(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	local, _ := store()
	s := &approvingStore{Backend: local, comments: map[int64]tracker.Approval{11: {Login: "dvhthomas", Verb: "approve"}}}
	is, _ := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
	})
	err := issueMove(s, []string{strconv.Itoa(is.ID), "approved", "--as", "person", "--comment", "11"})
	if err == nil || !strings.Contains(err.Error(), "person_github") {
		t.Fatalf("a comment confirmed a move in a repo that names no person_github: %v", err)
	}
	if len(s.asked) > 0 {
		t.Fatal("andon read a comment it was never going to accept")
	}
}

// spec: I-PERSON-03
func TestARepoTakesChatWordsAndCommentsAlike(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	local, _ := store()
	s := &approvingStore{Backend: local, comments: map[int64]tracker.Approval{11: {Login: "dvhthomas", Verb: "approve", URL: "https://github.com/lab/issues/issues/1#issuecomment-11"}}}
	for range 2 {
		if _, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := issueMove(s, []string{"1", "approved", "--as", "person", "--comment", "11"}); err != nil {
		t.Fatalf("the person's comment, in a repo that also takes chat words: %v", err)
	}
	if err := issueMove(s, []string{"2", "approved", "--as", "person", "--said", "yes, the plan is good, ship it"}); err != nil {
		t.Fatalf("the person's chat words, in a repo that also takes comments: %v", err)
	}
	for _, id := range []int{1, 2} {
		if is, _ := s.Get(id); is.State != "approved" {
			t.Fatalf("#%d is %s", id, is.State)
		}
	}
}

// newest gives the person's newest command comment on each issue.
type findingStore struct {
	*approvingStore
	newest map[int]int64
}

func (f findingStore) PersonComment(issue int, person string) (int64, bool, error) {
	id, ok := f.newest[issue]
	return id, ok, nil
}

// spec: I-PERSON-05
func TestTheBriefPicksUpThePersonsComment(t *testing.T) {
	labRepo(t)
	githubPerson(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	t.Setenv("ANDON_ACT_FOR_PERSON", "")
	defer func(p string) { ttyPath = p }(ttyPath)
	ttyPath = "/nonexistent/tty"
	local, _ := store()
	url := "https://github.com/lab/issues/issues/1#issuecomment-"
	s := findingStore{
		approvingStore: &approvingStore{Backend: local, comments: map[int64]tracker.Approval{
			11: {URL: url + "11", Login: "dvhthomas", Verb: "approve"},
			12: {URL: url + "12", Login: "dvhthomas", Verb: "revise", Reason: "the phone layout is missing"},
		}},
		newest: map[int]int64{1: 11, 2: 12},
	}
	for range 3 {
		if _, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "spec-review"}
		}); err != nil {
			t.Fatal(err)
		}
	}
	out := captureStdout(t, func() error { return issueBrief(s, []string{"1"}) })
	if is, _ := s.Get(1); is.State != "approved" || !strings.Contains(out, "/approve by @dvhthomas") || !strings.Contains(out, "architect") {
		t.Fatalf("the brief did not record the /approve and brief the architect: %s\n%s", is.State, out)
	}
	captureStdout(t, func() error { return issueBrief(s, []string{"2"}) })
	if is, _ := s.Get(2); is.State != "specifying" || !strings.Contains(is.History[len(is.History)-1].Approved, "/revise") {
		t.Fatalf("the /revise was not recorded: %s", is.State)
	}
	if err := issueBrief(s, []string{"3"}); err == nil || !strings.Contains(err.Error(), "person's") {
		t.Fatalf("with no comment the brief should say it is the person's turn: %v", err)
	}
}

// mergedStore is a tracker on which a merged pull request closed some
// issues.
type mergedStore struct {
	tracker.Backend
	closedBy map[int]string
}

func (m mergedStore) ClosedByMerge(issue int) (string, bool, error) {
	url, ok := m.closedBy[issue]
	return url, ok, nil
}

// spec: B-WORKFLOW-04
func TestTheBriefFinishesAnIssueAMergeClosed(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	local, _ := store()
	pr := "https://github.com/lab/issues/pull/9"
	s := mergedStore{Backend: local, closedBy: map[int]string{1: pr, 2: pr}}
	for _, state := range []string{"merge-ready", "building"} {
		if _, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: state}
		}); err != nil {
			t.Fatal(err)
		}
	}
	out := captureStdout(t, func() error { return issueBrief(s, []string{"1"}) })
	is, _ := s.Get(1)
	if is.State != tracker.Done || is.History[len(is.History)-1].Evidence != pr || !strings.Contains(out, pr) {
		t.Fatalf("the merge did not finish #1: %s\n%s", is.State, out)
	}
	captureStdout(t, func() error { return issueBrief(s, []string{"2"}) })
	if is, _ := s.Get(2); is.State != "building" {
		t.Fatalf("a merge finished an issue whose state has no move to done: %s", is.State)
	}
}

// spec: B-WORKFLOW-04
func TestAnyRolesMoveToDoneRecordsTheMerge(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", t.TempDir())
	local, _ := store()
	pr := "https://github.com/lab/issues/pull/9"
	s := mergedStore{Backend: local, closedBy: map[int]string{1: pr}}
	if _, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: "t", Type: "feature", Repo: "x", Dir: ".", State: "merge-ready"}
	}); err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() error { return issueMove(s, []string{"1", "done", "--as", "reviewer"}) })
	if is, _ := s.Get(1); is.State != tracker.Done || is.History[len(is.History)-1].Actor != tracker.MergedActor {
		t.Fatalf("the reviewer's move to done did not record the merge: %s", is.State)
	}
}
