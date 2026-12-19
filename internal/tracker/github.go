package tracker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dvhthomas/andon/internal/trace"
	"io"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// GitHub keeps issues in a GitHub repo, through `gh api` (GitHub's REST
// API) and nothing else: agent sandboxes that block gh's other commands
// still allow it. Andon is
// its only writer (docs/adr/2026-12-13-andon-writes-to-the-tracker.md):
//
//   - each issue is a GitHub issue labelled `andon` and `andon:<state>`;
//   - andon's full record of the issue is a comment it posts on every
//     change, so the latest record comment is the issue, and the earlier ones
//     are its history on GitHub;
//   - blockers and the parent use GitHub's own dependencies and sub-issues;
//   - a done issue is closed.
//
// Run executes gh with the given stdin; tests replace it.
type GitHub struct {
	Repo string
	Run  func(stdin []byte, args ...string) ([]byte, error)
	// Flow is the workflow an issue follows, for the plain-language status
	// in its description. Nil: the built-in workflow.
	Flow func(Issue) (Workflow, error)
	// Approver is the person's GitHub login when they confirm moves with a
	// comment (person_confirm: github); the description then says so.
	Approver string
}

// Backend is what andon needs from a tracker. Local and GitHub are the
// two there are.
type Backend interface {
	All() ([]Issue, error)
	Get(id int) (Issue, error)
	Create(fn func(id int) Issue) (Issue, error)
	Update(id int, fn func(Issue) (Issue, error)) (Issue, error)
}

// Verifier is a backend that can tell whether its own records were changed
// around andon. The audit asks it.
type Verifier interface {
	Verify(is Issue) []string
}

const (
	recordMarker = "<!-- andon-record -->"
	baseLabel    = "andon"
	statePrefix  = "andon:"
)

func stateLabel(state string) string { return statePrefix + state }

func (g GitHub) gh(stdin []byte, args ...string) ([]byte, error) {
	out, err := g.Run(stdin, args...)
	if err != nil {
		return out, fmt.Errorf("gh %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return out, nil
}

// api runs one REST call. A non-nil body is sent as JSON on standard input,
// so no value in it is ever read as a gh argument; jq, if given, shapes the
// answer.
func (g GitHub) api(method, path string, body any, jq string) ([]byte, error) {
	args := []string{"api", "-X", method, path}
	var stdin []byte
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		stdin = raw
		args = append(args, "--input", "-")
	}
	if jq != "" {
		args = append(args, "--jq", jq)
	}
	return g.gh(stdin, args...)
}

const labelDescription = "managed by andon; change it only with `andon issue move`"

// ensureLabel creates the label, or, when it exists, sets its description.
func (g GitHub) ensureLabel(name string) error {
	_, err := g.api("POST", fmt.Sprintf("repos/%s/labels", g.Repo),
		map[string]string{"name": name, "color": "ededed", "description": labelDescription}, "")
	if err == nil || !strings.Contains(err.Error(), "HTTP 422") {
		return err
	}
	_, err = g.api("PATCH", fmt.Sprintf("repos/%s/labels/%s", g.Repo, url.PathEscape(name)),
		map[string]string{"description": labelDescription}, "")
	return err
}

// issueID is the id GitHub links issues by (dependencies, sub-issues),
// which is not the issue's number.
func (g GitHub) issueID(n int) (int64, error) {
	out, err := g.api("GET", fmt.Sprintf("repos/%s/issues/%d", g.Repo, n), nil, ".id")
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
}

// All reads every issue andon manages in the repo.
func (g GitHub) All() ([]Issue, error) {
	out, err := g.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues?labels=%s&state=all&per_page=100", g.Repo, baseLabel),
		"--paginate", "--jq", ".[] | select(.pull_request == null) | .number")
	if err != nil {
		return nil, err
	}
	var nums []int
	for f := range strings.FieldsSeq(string(out)) {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil, fmt.Errorf("issue number %q: %w", f, err)
		}
		nums = append(nums, n)
	}
	// GitHub's label listing lags a new issue by seconds. The newest issues
	// of any kind show a just-filed one, and a lookup by number above the
	// newest of those sees one that is newer still. Neither depends on how
	// many issues the repo has.
	recent, err := g.recent(nums)
	if err != nil {
		return nil, err
	}
	var all []Issue
	for _, n := range append(nums, recent...) {
		is, err := g.Get(n)
		if err != nil {
			return nil, err
		}
		all = append(all, is)
	}
	slices.SortFunc(all, func(a, b Issue) int { return a.ID - b.ID })
	return all, nil
}

// recentWindow is how many of the repo's newest issues and pull requests
// are checked for an andon issue the label listing does not show yet: far
// more than are filed in the seconds a listing lags.
const recentWindow = 20

// recent returns the andon issues among the repo's newest that listed does
// not have, then those numbered above the newest, up to the first number
// GitHub has not used yet.
func (g GitHub) recent(listed []int) ([]int, error) {
	raw, err := g.Run(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues?state=all&sort=created&direction=desc&per_page=%d", g.Repo, recentWindow),
		"--jq", `.[] | {n: .number, labels: [.labels[].name], pr: (.pull_request != null)}`)
	if err != nil {
		return nil, fmt.Errorf("gh api newest issues: %w: %s", err, bytes.TrimSpace(raw))
	}
	var out []int
	newest := slices.Max(append(slices.Clone(listed), 0))
	for line := range bytes.Lines(raw) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var meta struct {
			N      int
			Labels []string
			PR     bool
		}
		if err := json.Unmarshal(line, &meta); err != nil {
			return nil, fmt.Errorf("newest issues: %w", err)
		}
		newest = max(newest, meta.N)
		if !meta.PR && slices.Contains(meta.Labels, baseLabel) && !slices.Contains(listed, meta.N) {
			out = append(out, meta.N)
		}
	}
	above, err := g.unlisted(newest + 1)
	if err != nil {
		return nil, err
	}
	return append(out, above...), nil
}

// unlisted returns the andon issues numbered from n up to the first number
// GitHub has not used yet. Pull requests share the numbering and are skipped,
// as are deleted issues.
func (g GitHub) unlisted(n int) ([]int, error) {
	var out []int
	for ; ; n++ {
		raw, err := g.Run(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d", g.Repo, n),
			"--jq", `{labels: [.labels[].name], pr: (.pull_request != null)}`)
		switch {
		case err != nil && bytes.Contains(raw, []byte("HTTP 404")):
			return out, nil
		case err != nil && bytes.Contains(raw, []byte("HTTP 410")):
			continue // deleted
		case err != nil:
			return nil, fmt.Errorf("gh api issue %d: %w: %s", n, err, bytes.TrimSpace(raw))
		}
		var meta struct {
			Labels []string
			PR     bool
		}
		if err := json.Unmarshal(bytes.TrimSpace(raw), &meta); err != nil {
			return nil, fmt.Errorf("issue %d: %w", n, err)
		}
		if !meta.PR && slices.Contains(meta.Labels, baseLabel) {
			out = append(out, n)
		}
	}
}

// comment is a comment as the GitHub API returns it.
type comment struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (g GitHub) records(id int) ([]comment, error) {
	out, err := g.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d/comments", g.Repo, id), "--paginate",
		"--jq", ".[] | {id, body, created_at, updated_at}")
	if err != nil {
		return nil, err
	}
	var recs []comment
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var c comment
		if err := dec.Decode(&c); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("issue #%d comments: %w", id, err)
		}
		if strings.HasPrefix(c.Body, recordMarker) {
			recs = append(recs, c)
		}
	}
	return recs, nil
}

func parseRecord(body string) (Issue, error) {
	_, rest, ok := strings.Cut(body, "```json\n")
	raw, _, closed := strings.Cut(rest, "\n```")
	if !ok || !closed {
		return Issue{}, fmt.Errorf("record comment has no JSON block")
	}
	var is Issue
	return is, json.Unmarshal([]byte(raw), &is)
}

func recordBody(is Issue) ([]byte, error) {
	// The checkout path is the writer's machine's; every reader works in
	// its own clone, and the path would only leak where it lives.
	is.Dir = ""
	raw, err := json.MarshalIndent(is, "", "  ")
	if err != nil {
		return nil, err
	}
	what := fmt.Sprintf("#%d is %s", is.ID, is.State)
	if n := len(is.History); n > 0 {
		e := is.History[n-1]
		what = fmt.Sprintf("#%d: %s → %s by %s", is.ID, e.From, e.To, e.Actor)
	}
	return fmt.Appendf(nil, "%s\n**andon record %d.** %s. Written by `andon`; do not edit, the audit checks it.\n\n<details><summary>Record</summary>\n\n```json\n%s\n```\n\n</details>\n",
		recordMarker, is.Version, what, raw), nil
}

// Get reads an issue: the latest record comment.
func (g GitHub) Get(id int) (Issue, error) {
	recs, err := g.records(id)
	if err != nil {
		return Issue{}, err
	}
	if len(recs) == 0 {
		return Issue{}, fmt.Errorf("issue #%d in %s has no andon record", id, g.Repo)
	}
	return parseRecord(recs[len(recs)-1].Body)
}

func (g GitHub) post(is Issue) error {
	body, err := recordBody(is)
	if err != nil {
		return err
	}
	_, err = g.api("POST", fmt.Sprintf("repos/%s/issues/%d/comments", g.Repo, is.ID), map[string]string{"body": string(body)}, "")
	return err
}

// Create opens a GitHub issue, then posts the first record. GitHub assigns
// the number, so fn is called once for the title and once with the number.
func (g GitHub) Create(fn func(id int) Issue) (Issue, error) {
	draft := fn(0)
	for _, l := range []string{baseLabel, stateLabel(draft.State)} {
		if err := g.ensureLabel(l); err != nil {
			return Issue{}, err
		}
	}
	out, err := g.api("POST", fmt.Sprintf("repos/%s/issues", g.Repo), map[string]any{
		"title":  draft.Title,
		"body":   "Managed by `andon`. Its state and history are andon record comments below; change it only with `andon issue move`.",
		"labels": []string{baseLabel, stateLabel(draft.State)},
	}, "{number, id}")
	if err != nil {
		return Issue{}, err
	}
	var made struct {
		Number int
		ID     int64
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &made); err != nil || made.Number == 0 {
		return Issue{}, fmt.Errorf("creating an issue returned %q, not an issue", bytes.TrimSpace(out))
	}
	n := made.Number
	is := fn(n)
	is.ID, is.Version = n, 1
	if err := g.post(is); err != nil {
		return Issue{}, err
	}
	if err := g.sync(is); err != nil {
		return is, err
	}
	for _, b := range is.BlockedBy {
		id, err := g.issueID(b)
		if err != nil {
			return is, err
		}
		if _, err := g.api("POST", fmt.Sprintf("repos/%s/issues/%d/dependencies/blocked_by", g.Repo, n), map[string]int64{"issue_id": id}, ""); err != nil {
			return is, err
		}
	}
	if is.Parent != 0 {
		if _, err := g.api("POST", fmt.Sprintf("repos/%s/issues/%d/sub_issues", g.Repo, is.Parent), map[string]int64{"sub_issue_id": made.ID}, ""); err != nil {
			return is, err
		}
	}
	return is, nil
}

// Update reads the latest record, applies fn, and posts the result. Just
// before posting it reads again: if another writer posted in between, the
// update is refused rather than overwriting that change.
func (g GitHub) Update(id int, fn func(Issue) (Issue, error)) (Issue, error) {
	cur, err := g.Get(id)
	if err != nil {
		return Issue{}, err
	}
	next, err := fn(cur)
	if err != nil {
		return Issue{}, err
	}
	next.Version = cur.Version + 1
	latest, err := g.Get(id)
	if err != nil {
		return Issue{}, err
	}
	if latest.Version != cur.Version {
		return Issue{}, fmt.Errorf("#%d changed while this move was being made (record %d is now %d); run it again", id, cur.Version, latest.Version)
	}
	if next.State != cur.State {
		if err := g.ensureLabel(stateLabel(next.State)); err != nil {
			return Issue{}, err
		}
	}
	if err := g.post(next); err != nil {
		return Issue{}, err
	}
	return next, g.sync(next)
}

// ghMeta is an issue's GitHub state and label names.
type ghMeta struct {
	State  string
	Labels []string
}

func (g GitHub) meta(id int) (ghMeta, error) {
	raw, err := g.api("GET", fmt.Sprintf("repos/%s/issues/%d", g.Repo, id), nil, "{state, labels: [.labels[].name]}")
	if err != nil {
		return ghMeta{}, err
	}
	var m ghMeta
	if err := json.Unmarshal(bytes.TrimSpace(raw), &m); err != nil {
		return ghMeta{}, fmt.Errorf("#%d: %w", id, err)
	}
	return m, nil
}

// sync makes GitHub show the record: its one state label, closed exactly
// when it is done, and the plain-language status as its description. It
// also undoes a state label or close made by hand.
func (g GitHub) sync(is Issue) error {
	m, err := g.meta(is.ID)
	if err != nil {
		return err
	}
	w := Default()
	if g.Flow != nil {
		if w, err = g.Flow(is); err != nil {
			return err
		}
	}
	// The labels are set whole: every label the issue has that is not a
	// stale state label, plus the record's.
	want := stateLabel(is.State)
	labels := []string{}
	for _, l := range m.Labels {
		if !strings.HasPrefix(l, statePrefix) || l == want {
			labels = append(labels, l)
		}
	}
	if !slices.Contains(labels, want) {
		labels = append(labels, want)
	}
	state := "open"
	if is.State == Done {
		state = "closed"
	}
	_, err = g.api("PATCH", fmt.Sprintf("repos/%s/issues/%d", g.Repo, is.ID),
		map[string]any{"body": StatusFor(is, w, g.Approver), "labels": labels, "state": state}, "")
	return err
}

// Verify reports what was changed on GitHub around andon: record
// comments edited or deleted, state labels the records do not explain, and
// an open or closed issue against its state. is is the record as read.
//
// A person's move to needs-person is the record that they looked at the
// issue, so edits and labels from before it are not reported again. Its time
// is GitHub's, from the record comment, so the two clocks are the same.
func (g GitHub) Verify(is Issue) []string {
	var out []string
	report := func(format string, args ...any) {
		out = append(out, fmt.Sprintf("#%d on GitHub: ", is.ID)+fmt.Sprintf(format, args...))
	}
	recs, err := g.records(is.ID)
	if err != nil {
		return []string{err.Error()}
	}
	// The records are the issue's states in order; each is one version on.
	var states []string
	parsed := make([]Issue, len(recs))
	parseErr := make([]error, len(recs))
	ack := ""
	for i, c := range recs {
		parsed[i], parseErr[i] = parseRecord(c.Body)
		if h := parsed[i].History; parseErr[i] == nil && len(h) > 0 && h[len(h)-1].To == NeedsPerson && h[len(h)-1].Actor == "person" {
			ack = c.CreatedAt
		}
	}
	acknowledged := func(at string) bool { return ack != "" && !later(at, ack) }
	for i, c := range recs {
		if c.UpdatedAt != c.CreatedAt && !acknowledged(c.UpdatedAt) {
			report("record comment %d was edited at %s", c.ID, c.UpdatedAt)
		}
		if parseErr[i] != nil {
			report("record comment %d: %v", c.ID, parseErr[i])
			continue
		}
		r := parsed[i]
		if r.Version != i+1 {
			report("record %d is version %d; a record was deleted or posted by hand", i+1, r.Version)
		}
		if len(states) == 0 || states[len(states)-1] != r.State {
			states = append(states, r.State)
		}
	}
	if n := len(recs); n == 0 || is.Version != n {
		report("the record read (version %d) is not andon's latest (%d records)", is.Version, n)
	}

	// Every state label added must be a state the records entered, in order.
	tl, err := g.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d/timeline", g.Repo, is.ID), "--paginate",
		"--jq", `.[] | select(.event == "labeled" or .event == "unlabeled") | {event, label: .label.name, created_at}`)
	if err != nil {
		return append(out, err.Error())
	}
	dec := json.NewDecoder(bytes.NewReader(tl))
	next := 0
	for {
		var e struct {
			Event, Label string
			CreatedAt    string `json:"created_at"`
		}
		if err := dec.Decode(&e); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return append(out, fmt.Sprintf("#%d timeline: %v", is.ID, err))
		}
		if e.Event != "labeled" || !strings.HasPrefix(e.Label, statePrefix) {
			continue
		}
		state := strings.TrimPrefix(e.Label, statePrefix)
		if next < len(states) && states[next] == state {
			next++
			continue
		}
		if acknowledged(e.CreatedAt) {
			continue
		}
		report("label %s was added, but andon's records do not move the issue there", e.Label)
	}

	// Now: one state label, the record's, and closed exactly when done.
	m, err := g.meta(is.ID)
	if err != nil {
		return append(out, err.Error())
	}
	for _, l := range m.Labels {
		if strings.HasPrefix(l, statePrefix) && l != stateLabel(is.State) {
			report("has label %s, but its state is %s", l, is.State)
		}
	}
	if closed := m.State == "closed"; closed != (is.State == "done") {
		report("is %s but its state is %s", m.State, is.State)
	}
	return out
}

// GHCLI runs the gh CLI. On failure the error carries gh's stderr.
func GHCLI(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("gh", args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := trace.Output(cmd)
	if err != nil {
		return append(out, stderr.Bytes()...), err
	}
	return out, nil
}

// later reports whether GitHub time a is after b. An unreadable time counts
// as later, so it is reported rather than excused.
func later(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return true
	}
	return ta.After(tb)
}
