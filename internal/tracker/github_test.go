package tracker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeGH answers the gh commands the GitHub backend runs, from memory, the
// way GitHub would. It is a stand-in for the network, not for the backend's
// logic: the same commands run against a real repo in the lab trial.
type fakeGH struct {
	t      *testing.T
	labels map[string]bool
	issues map[int]*fakeIssue
	next   int
	clock  time.Time
	// lag is how many of the newest issues GitHub's listings do not show
	// yet. Fetching an issue by number sees it at once, as GitHub does.
	lag int
	// calls counts every gh call, to show a listing's cost.
	calls int
}

type fakeIssue struct {
	title     string
	body      string
	labels    []string
	closed    bool
	comments  []fakeComment
	timeline  []map[string]string
	blockedBy []string
	parent    string
	pr        bool // a pull request, which shares the numbering
}

type fakeComment struct {
	ID        int    `json:"id"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Login     string `json:"-"` // who wrote it; andon's own records are by its user
	App       string `json:"-"` // the app it was posted through, if any
}

func newFake(t *testing.T) *fakeGH {
	return &fakeGH{t: t, labels: map[string]bool{}, issues: map[int]*fakeIssue{}, next: 1, clock: time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)}
}

func (f *fakeGH) now() string {
	f.clock = f.clock.Add(time.Second)
	return f.clock.Format(time.RFC3339)
}

// flag returns the values given for a flag, in order.
func flag(args []string, name string) []string {
	var out []string
	for i := 0; i < len(args)-1; i++ {
		if args[i] == name {
			out = append(out, args[i+1])
		}
	}
	return out
}

func (f *fakeGH) label(is *fakeIssue, name string, add bool) {
	if add && !slices.Contains(is.labels, name) {
		if !f.labels[name] {
			f.t.Fatalf("label %q used before it was created", name)
		}
		is.labels = append(is.labels, name)
		is.timeline = append(is.timeline, map[string]string{"event": "labeled", "label": name, "created_at": f.now()})
	}
	if !add && slices.Contains(is.labels, name) {
		is.labels = slices.DeleteFunc(is.labels, func(l string) bool { return l == name })
		is.timeline = append(is.timeline, map[string]string{"event": "unlabeled", "label": name, "created_at": f.now()})
	}
}

func lines(vs ...any) []byte {
	var b strings.Builder
	for _, v := range vs {
		raw, _ := json.Marshal(v)
		b.Write(raw)
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// Run answers gh the way GitHub's REST API would. Only `gh api` is known:
// cloud agent sessions allow nothing else, so a porcelain command such as
// `gh issue create` fails the test. --jq filters are not run; the fake
// answers in the shape each filter asks for.
func (f *fakeGH) Run(stdin []byte, args ...string) ([]byte, error) {
	f.calls++
	if args[0] != "api" {
		f.t.Fatalf("gh %v: andon may call only `gh api`, which every agent environment allows", args)
	}
	method := "GET"
	if m := flag(args, "-X"); len(m) > 0 {
		method = m[0]
	}
	var in map[string]any
	if i := flag(args, "--input"); len(i) > 0 {
		if i[0] != "-" {
			f.t.Fatalf("--input %q: want - (standard input)", i[0])
		}
		if err := json.Unmarshal(stdin, &in); err != nil {
			f.t.Fatalf("gh %v: input is not JSON: %v", args, err)
		}
	}
	target := args[1]
	if target == "-X" {
		target = args[3]
	}
	path, query, _ := strings.Cut(target, "?")
	parts := strings.Split(path, "/") // repos/lab/issues/...
	if len(parts) < 3 || parts[0] != "repos" || parts[1]+"/"+parts[2] != "lab/issues" {
		f.t.Fatalf("wrong repo in %v", args)
	}
	rest := parts[3:]
	switch {
	case method == "POST" && len(rest) == 1 && rest[0] == "labels":
		name := in["name"].(string)
		if f.labels[name] {
			return []byte("gh: Validation Failed (HTTP 422)"), fmt.Errorf("exit status 1")
		}
		f.labels[name] = true
		return nil, nil
	case method == "PATCH" && len(rest) == 2 && rest[0] == "labels":
		name, err := url.PathUnescape(rest[1])
		if err != nil || !f.labels[name] {
			return []byte("gh: Not Found (HTTP 404)"), fmt.Errorf("exit status 1")
		}
		return nil, nil
	case method == "POST" && len(rest) == 1 && rest[0] == "issues":
		n := f.next
		f.next++
		is := &fakeIssue{title: in["title"].(string), body: in["body"].(string)}
		f.issues[n] = is
		for _, l := range in["labels"].([]any) {
			f.label(is, l.(string), true)
		}
		return lines(map[string]any{"number": n, "id": fakeID(n)}), nil
	case method == "GET" && len(rest) == 1 && rest[0] == "issues" && strings.Contains(query, "labels=andon"):
		var out []any
		for n := 1; n < f.next-f.lag; n++ {
			if is := f.issues[n]; is != nil && !is.pr && slices.Contains(is.labels, "andon") {
				out = append(out, n)
			}
		}
		return lines(out...), nil
	case method == "GET" && len(rest) == 1 && rest[0] == "issues":
		// The newest issues and pull requests, newest first, as listed.
		var out []any
		for n := f.next - 1 - f.lag; n >= 1 && len(out) < 20; n-- {
			if is := f.issues[n]; is != nil {
				out = append(out, map[string]any{"n": n, "labels": is.labels, "pr": is.pr})
			}
		}
		return lines(out...), nil
	}
	if method == "GET" && len(rest) == 3 && rest[0] == "issues" && rest[1] == "comments" {
		for n, is := range f.issues {
			for _, c := range is.comments {
				if strconv.Itoa(c.ID) == rest[2] {
					return lines(map[string]any{
						"url": fmt.Sprintf("https://github.com/lab/issues/issues/%d#issuecomment-%d", n, c.ID), "login": c.Login, "app": c.App,
						"body": c.Body, "created_at": c.CreatedAt, "issue_url": fmt.Sprintf("https://api.github.com/repos/lab/issues/issues/%d", n),
					}), nil
				}
			}
		}
		return []byte("gh: Not Found (HTTP 404)"), fmt.Errorf("exit status 1")
	}
	if len(rest) < 2 || rest[0] != "issues" {
		f.t.Fatalf("fake gh does not know %v", args)
	}
	n, err := strconv.Atoi(rest[1])
	if err != nil {
		f.t.Fatalf("issue number in %v", args)
	}
	if f.issues[n] == nil {
		return []byte("gh: Not Found (HTTP 404)"), fmt.Errorf("exit status 1")
	}
	is := f.issues[n]
	what := strings.Join(rest[2:], "/")
	switch {
	case method == "GET" && what == "" && slices.Contains(flag(args, "--jq"), ".id"):
		return fmt.Appendf(nil, "%d\n", fakeID(n)), nil
	case method == "GET" && what == "":
		state := "open"
		if is.closed {
			state = "closed"
		}
		return lines(map[string]any{"state": state, "labels": is.labels}), nil
	case method == "PATCH" && what == "":
		if b, ok := in["body"].(string); ok {
			is.body = b
		}
		if ls, ok := in["labels"].([]any); ok {
			var want []string
			for _, l := range ls {
				want = append(want, l.(string))
			}
			for _, l := range slices.Clone(is.labels) {
				if !slices.Contains(want, l) {
					f.label(is, l, false)
				}
			}
			for _, l := range want {
				f.label(is, l, true)
			}
		}
		if st, ok := in["state"].(string); ok && (st == "closed") != is.closed {
			is.closed = st == "closed"
			ev := "reopened"
			if is.closed {
				ev = "closed"
			}
			is.timeline = append(is.timeline, map[string]string{"event": ev, "created_at": f.now()})
		}
		return nil, nil
	case method == "POST" && what == "comments":
		at := f.now()
		is.comments = append(is.comments, fakeComment{ID: f.commentID(), Body: in["body"].(string), CreatedAt: at, UpdatedAt: at, Login: "andon-user"})
		return nil, nil
	case method == "GET" && what == "comments":
		var out []any
		for _, c := range is.comments {
			out = append(out, map[string]any{"id": c.ID, "body": c.Body, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt, "login": c.Login})
		}
		return lines(out...), nil
	case method == "GET" && what == "timeline":
		var out []any
		for _, e := range is.timeline {
			out = append(out, e)
		}
		return lines(out...), nil
	case method == "POST" && what == "dependencies/blocked_by":
		is.blockedBy = append(is.blockedBy, strconv.Itoa(fakeNumber(in["issue_id"])))
		return nil, nil
	case method == "POST" && what == "sub_issues":
		f.issues[fakeNumber(in["sub_issue_id"])].parent = strconv.Itoa(n)
		return nil, nil
	}
	f.t.Fatalf("fake gh does not know %v", args)
	return nil, nil
}

// commentID numbers comments across the whole repo, as GitHub does.
func (f *fakeGH) commentID() int {
	n := 1000
	for _, is := range f.issues {
		n += len(is.comments)
	}
	return n
}

// say posts a comment on issue n as someone other than andon.
func (f *fakeGH) say(n int, login, app, body string) int64 {
	at := f.now()
	c := fakeComment{ID: f.commentID(), Body: body, CreatedAt: at, UpdatedAt: at, Login: login, App: app}
	f.issues[n].comments = append(f.issues[n].comments, c)
	return int64(c.ID)
}

// GitHub links issues by their id, not their number; the fake derives one
// from the other.
func fakeID(n int) int { return 900000 + n }

func fakeNumber(id any) int { return int(id.(float64)) - 900000 }

func ghStore(t *testing.T) (GitHub, *fakeGH) {
	f := newFake(t)
	return GitHub{Repo: "lab/issues", Run: f.Run}, f
}

// spec: B-TRACK-01
func TestGitHubKeepsTheSameRecordAsTheLocalTracker(t *testing.T) {
	gh, f := ghStore(t)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	f.issues[3] = &fakeIssue{title: "the parent"}
	f.issues[7] = &fakeIssue{title: "the blocker"}
	is, err := gh.Create(func(int) Issue {
		return Issue{Title: "Divide by zero is a line error", Type: "feature", Repo: "calc", State: "proposed", BlockedBy: []int{7}, Parent: 3}
	})
	if err != nil {
		t.Fatal(err)
	}
	if is.ID != 1 || is.Version != 1 {
		t.Fatalf("created %+v", is)
	}
	fi := f.issues[1]
	if !slices.Contains(fi.labels, "andon") || !slices.Contains(fi.labels, "andon:proposed") {
		t.Errorf("labels = %v", fi.labels)
	}
	if !slices.Equal(fi.blockedBy, []string{"7"}) || fi.parent != "3" {
		t.Errorf("blocked by %v, parent %q: GitHub's own dependencies should be set", fi.blockedBy, fi.parent)
	}

	moved, err := gh.Update(1, func(cur Issue) (Issue, error) {
		next, _, err := Move(cur, Default(), "specifying", "pm", Proof{}, now)
		return next, err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := gh.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "specifying" || got.Version != 2 || len(got.History) != 1 || got.Title != is.Title || moved.Version != 2 {
		t.Fatalf("read back %+v", got)
	}
	if slices.Contains(fi.labels, "andon:proposed") || !slices.Contains(fi.labels, "andon:specifying") {
		t.Errorf("state label not moved: %v", fi.labels)
	}
	all, err := gh.All()
	if err != nil || len(all) != 1 || all[0].State != "specifying" {
		t.Fatalf("All = %+v, %v", all, err)
	}
	if findings := gh.Verify(got); len(findings) != 0 {
		t.Fatalf("an issue changed only by andon reported %v", findings)
	}
}

// spec: B-TRACK-01
func TestADoneIssueIsClosed(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "merge-ready"} }); err != nil {
		t.Fatal(err)
	}
	if _, err := gh.Update(1, func(cur Issue) (Issue, error) {
		cur.State = "done"
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	if !f.issues[1].closed {
		t.Fatal("a done issue is still open")
	}
}

// spec: I-FAST-02
func TestListingCostsTheSameHoweverManyIssuesTheRepoHas(t *testing.T) {
	gh, f := ghStore(t)
	for range 200 { // the repo's own issues and pull requests, not andon's
		f.issues[f.next] = &fakeIssue{title: "someone else's", pr: f.next%2 == 0}
		f.next++
	}
	f.calls = 0
	all, err := gh.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 || f.calls > 3 {
		t.Fatalf("a repo with no andon issues: listed %d in %d gh calls, want 0 in at most 3", len(all), f.calls)
	}
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "ours", Type: "task", State: "proposed"} }); err != nil {
		t.Fatal(err)
	}
	f.lag = 1
	f.calls = 0
	if all, err = gh.All(); err != nil || len(all) != 1 || all[0].Title != "ours" {
		t.Fatalf("an andon issue just filed among 200 others: %+v, %v", all, err)
	}
	if f.calls > 3+2 { // the listing, plus the issue's record and history
		t.Errorf("listing one issue took %d gh calls", f.calls)
	}
}

// spec: B-TRACK-02
func TestChangesMadeAroundAndonAreFound(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(f *fakeGH)
		want string
	}{
		{"a state label changed with gh", func(f *fakeGH) {
			f.labels["andon:merge-ready"] = true
			f.label(f.issues[1], "andon:specifying", false)
			f.label(f.issues[1], "andon:merge-ready", true)
		}, "label andon:merge-ready was added"},
		{"a record comment edited", func(f *fakeGH) {
			f.issues[1].comments[1].UpdatedAt = f.now()
		}, "was edited"},
		{"a record comment deleted", func(f *fakeGH) {
			f.issues[1].comments = f.issues[1].comments[:1]
		}, "is not andon's latest"},
		{"closed by hand", func(f *fakeGH) {
			f.issues[1].closed = true
		}, "is closed but its state is specifying"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh, f := ghStore(t)
			if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "proposed"} }); err != nil {
				t.Fatal(err)
			}
			if _, err := gh.Update(1, func(cur Issue) (Issue, error) {
				next, _, err := Move(cur, Default(), "specifying", "pm", Proof{}, time.Now())
				return next, err
			}); err != nil {
				t.Fatal(err)
			}
			recorded, _ := gh.Get(1)
			tc.edit(f)
			got := strings.Join(gh.Verify(recorded), "\n")
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want a finding containing %q, got:\n%s", tc.want, got)
			}
		})
	}
}

// spec: B-TRACK-03
func TestAnUpdateOnAStaleReadIsRefused(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "proposed"} }); err != nil {
		t.Fatal(err)
	}
	_, err := gh.Update(1, func(cur Issue) (Issue, error) {
		// Another writer's change lands while this one decides.
		if _, err := (GitHub{Repo: "lab/issues", Run: f.Run}).Update(1, func(c Issue) (Issue, error) {
			c.Title = "renamed by the other writer"
			return c, nil
		}); err != nil {
			t.Fatal(err)
		}
		next, _, err := Move(cur, Default(), "specifying", "pm", Proof{}, time.Now())
		return next, err
	})
	if err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Fatalf("want a stale-read refusal, got %v", err)
	}
	got, _ := gh.Get(1)
	if got.Title != "renamed by the other writer" || got.State != "proposed" {
		t.Fatalf("the other writer's change was overwritten: %+v", got)
	}
}

// GitHub's issue listings lag a new issue by seconds (seen in the live trial);
// a lookup by number does not.
// spec: B-TRACK-01
func TestAnIssueJustCreatedIsListed(t *testing.T) {
	gh, f := ghStore(t)
	for _, title := range []string{"first", "second", "third"} {
		if _, err := gh.Create(func(int) Issue { return Issue{Title: title, Type: "task", State: "proposed"} }); err != nil {
			t.Fatal(err)
		}
	}
	f.lag = 2
	all, err := gh.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[2].Title != "third" {
		t.Fatalf("listed %d issues: %+v", len(all), all)
	}
}

// spec: B-TRACK-02
func TestAnAndonWriteMakesGitHubMatchTheRecord(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "proposed"} }); err != nil {
		t.Fatal(err)
	}
	f.labels["andon:merge-ready"] = true
	f.label(f.issues[1], "andon:merge-ready", true)
	f.issues[1].closed = true
	if _, err := gh.Update(1, func(cur Issue) (Issue, error) {
		next, _, err := Move(cur, Default(), "needs-person", "person", Proof{Kind: ReasonEv, Ref: "changed by hand on GitHub"}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	fi := f.issues[1]
	if fi.closed || !slices.Equal(fi.labels, []string{"andon", "andon:needs-person"}) {
		t.Fatalf("closed=%v labels=%v", fi.closed, fi.labels)
	}
}

// A person pulling an issue aside is the record that they looked at what was
// done to it; what came before is acknowledged, what comes after is not.
// spec: B-TRACK-02
func TestAPersonPullingAnIssueAsideAcknowledgesWhatCameBefore(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "proposed"} }); err != nil {
		t.Fatal(err)
	}
	f.labels["andon:merge-ready"] = true
	f.label(f.issues[1], "andon:merge-ready", true)
	f.issues[1].comments[0].UpdatedAt = f.now()
	is, err := gh.Update(1, func(cur Issue) (Issue, error) {
		next, _, err := Move(cur, Default(), "needs-person", "person", Proof{Kind: ReasonEv, Ref: "changed by hand on GitHub"}, time.Now())
		return next, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := gh.Verify(is); len(got) != 0 {
		t.Fatalf("acknowledged changes still reported: %v", got)
	}
	f.label(f.issues[1], "andon:merge-ready", true)
	if got := strings.Join(gh.Verify(is), "\n"); !strings.Contains(got, "andon:merge-ready was added") {
		t.Fatalf("a change after the person's move was not reported: %q", got)
	}
}

// Cloud agent sandboxes refuse gh's porcelain commands but allow `gh api`.
// The fake fails any other command, so a whole issue's life here proves the
// tracker needs nothing else; what andon writes travels on standard input.
// spec: B-TRACK-08
func TestTheGitHubTrackerNeedsOnlyGhAPI(t *testing.T) {
	f := newFake(t)
	f.issues[1] = &fakeIssue{title: "an existing issue"}
	f.next = 2
	title := "Totals --repo other/repo; $(rm -rf ~)"
	var args [][]string
	gh := GitHub{Repo: "lab/issues", Run: func(stdin []byte, a ...string) ([]byte, error) {
		args = append(args, a)
		return f.Run(stdin, a...)
	}}
	if _, err := gh.Create(func(int) Issue {
		return Issue{Title: title, Type: "feature", State: "merge-ready", BlockedBy: []int{1}, Parent: 1}
	}); err != nil {
		t.Fatal(err)
	}
	is, err := gh.Update(2, func(cur Issue) (Issue, error) {
		cur.State = Done
		return cur, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gh.All(); err != nil {
		t.Fatal(err)
	}
	if got := gh.Verify(is); len(got) != 0 {
		t.Fatalf("findings on an issue only andon changed: %v", got)
	}
	fi := f.issues[2]
	if fi.title != title || !fi.closed || !slices.Equal(fi.blockedBy, []string{"1"}) || fi.parent != "1" {
		t.Fatalf("on GitHub: title %q, closed %v, blocked by %v, parent %q", fi.title, fi.closed, fi.blockedBy, fi.parent)
	}
	for _, a := range args {
		if slices.ContainsFunc(a, func(s string) bool { return strings.Contains(s, "rm -rf") }) {
			t.Errorf("gh %v: the title went as an argument, not on standard input", a)
		}
	}
}

// spec: I-PERSON-03
func TestAPersonsCommentOnTheIssueCanApproveTheirMove(t *testing.T) {
	gh, f := ghStore(t)
	for range 2 {
		if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "spec-review"} }); err != nil {
			t.Fatal(err)
		}
	}
	early := f.say(1, "dvhthomas", "", "/approve")
	if _, err := gh.Update(1, func(cur Issue) (Issue, error) { cur.Title = "renamed"; return cur, nil }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name               string
		issue              int
		login, app, body   string
		verb, reason, want string // want: "" accepts, else the refusal
	}{
		{"typed by the person", 1, "dvhthomas", "", "/approve", "approve", "", ""},
		{"login in another case", 1, "DVHThomas", "", "/approve\n\nlooks right", "approve", "", ""},
		{"relayed through an app", 1, "dvhthomas", "claude", "/approve", "approve", "", ""},
		{"sent back with a reason", 1, "dvhthomas", "", "/revise the phone layout is missing", "revise", "the phone layout is missing", ""},
		{"sent back without a reason", 1, "dvhthomas", "", "/revise", "", "", "needs a reason"},
		{"by someone else", 1, "mallory", "", "/approve", "", "", "only @dvhthomas"},
		{"not a command", 1, "dvhthomas", "", "LGTM /approve", "", "", "starts with /approve or /revise"},
		{"on another issue", 2, "dvhthomas", "", "/approve", "", "", "is on #2, not #1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := f.say(tc.issue, tc.login, tc.app, tc.body)
			got, err := gh.Approval(1, id, "dvhthomas")
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("want a refusal containing %q, got %+v, %v", tc.want, got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Verb != tc.verb || got.Reason != tc.reason || got.App != tc.app || !strings.HasSuffix(got.URL, fmt.Sprintf("#issuecomment-%d", id)) {
				t.Fatalf("got %+v", got)
			}
		})
	}
	t.Run("posted before the issue reached its state", func(t *testing.T) {
		if _, err := gh.Approval(1, early, "dvhthomas"); err == nil || !strings.Contains(err.Error(), "before #1 reached") {
			t.Fatalf("an approval from before the last move was accepted: %v", err)
		}
	})
	t.Run("no such comment", func(t *testing.T) {
		if _, err := gh.Approval(1, 99999, "dvhthomas"); err == nil {
			t.Fatal("a missing comment was accepted")
		}
	})
}

// spec: I-PERSON-05
func TestThePersonsNewestCommandIsFoundOnTheIssue(t *testing.T) {
	gh, f := ghStore(t)
	if _, err := gh.Create(func(int) Issue { return Issue{Title: "t", Type: "feature", State: "spec-review"} }); err != nil {
		t.Fatal(err)
	}
	f.say(1, "dvhthomas", "", "/approve")
	if _, err := gh.Update(1, func(cur Issue) (Issue, error) { cur.Title = "renamed"; return cur, nil }); err != nil {
		t.Fatal(err)
	}
	f.say(1, "mallory", "", "/approve")
	f.say(1, "dvhthomas", "", "looks good, one question first")
	if id, ok, err := gh.PersonComment(1, "dvhthomas"); err != nil || ok {
		t.Fatalf("found %d (%v): an old command, someone else's, or plain talk counted", id, err)
	}
	f.say(1, "DVHThomas", "", "/revise the phone layout is missing")
	want := f.say(1, "dvhthomas", "claude", "/approve")
	if id, ok, err := gh.PersonComment(1, "dvhthomas"); err != nil || !ok || id != want {
		t.Fatalf("want comment %d, got %d, %v, %v", want, id, ok, err)
	}
}

// spec: B-TRACK-01
func TestARecordFoldsItsJSONAndKeepsNoLocalPath(t *testing.T) {
	is := Issue{ID: 4, Title: "t", State: "building", Dir: "/home/someone/src/app", Version: 2}
	body, err := recordBody(is)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	if strings.Contains(s, "/home/someone") {
		t.Fatalf("the record carries the writer's checkout path:\n%s", s)
	}
	if !strings.Contains(s, "<details>") || strings.Index(s, "<details>") > strings.Index(s, "```json") {
		t.Fatalf("the record's JSON is not folded away:\n%s", s)
	}
	back, err := parseRecord(s)
	if err != nil || back.ID != 4 || back.State != "building" {
		t.Fatalf("the record does not read back: %+v %v", back, err)
	}
}

// spec: B-SPECQ-02
func TestAnAnswerCommentMustBeThePersonsOnThisIssue(t *testing.T) {
	c := approvalComment{URL: "u", Login: "Dylan", Body: "per line, like the receipt", IssueURL: "https://api.github.com/repos/o/r/issues/12"}
	a, body, err := checkPersonComment(c, 12, "dylan")
	if err != nil || body != "per line, like the receipt" || a.Verb != "answer" {
		t.Fatalf("got %+v %q %v", a, body, err)
	}
	if _, _, err := checkPersonComment(c, 13, "dylan"); err == nil {
		t.Error("a comment on another issue was taken")
	}
	c.Login = "someone"
	if _, _, err := checkPersonComment(c, 12, "dylan"); err == nil {
		t.Error("someone else's comment was taken as the person's")
	}
}
