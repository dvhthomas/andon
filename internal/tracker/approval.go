package tracker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/dvhthomas/andon/internal/text"
)

// Approval is a person's move confirmed by a comment they wrote on the
// GitHub issue (person_confirm: github). GitHub says who wrote it, so it
// is a stronger record than a dialog or relayed words.
type Approval struct {
	URL    string // the comment
	Login  string // its author, as GitHub has it
	App    string // the app it was posted through, e.g. an agent's; "" when typed on GitHub
	Verb   string // "approve" or "revise"
	Reason string // for revise: the words after it
}

// Record is how the approval is kept on the move and shown.
func (a Approval) Record() string {
	s := fmt.Sprintf("/%s by @%s: %s", a.Verb, a.Login, a.URL)
	if a.App != "" {
		s += fmt.Sprintf(" (posted through the %s app, relayed for the person)", a.App)
	}
	return s
}

// approvalComment is a comment as `gh api` returns it, shaped by its jq.
type approvalComment struct {
	URL       string `json:"url"`
	Login     string `json:"login"`
	App       string `json:"app"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	IssueURL  string `json:"issue_url"`
}

// Approval reads comment id and checks that it confirms the person's next
// move on issue: written by person, on this issue, after its latest andon
// record (so it answers the state the issue is in now, and no comment
// confirms two moves), and starting with /approve, or /revise and a reason.
func (g GitHub) Approval(issue int, id int64, person string) (Approval, error) {
	raw, err := g.api("GET", fmt.Sprintf("repos/%s/issues/comments/%d", g.Repo, id), nil,
		`{url: .html_url, login: .user.login, app: (.performed_via_github_app.slug // ""), body, created_at, issue_url}`)
	if err != nil {
		return Approval{}, fmt.Errorf("reading comment %d: %w", id, err)
	}
	var c approvalComment
	if err := json.Unmarshal(bytes.TrimSpace(raw), &c); err != nil {
		return Approval{}, fmt.Errorf("comment %d: %w", id, err)
	}
	recs, err := g.records(issue)
	if err != nil {
		return Approval{}, err
	}
	if len(recs) == 0 {
		return Approval{}, fmt.Errorf("issue #%d in %s has no andon record", issue, g.Repo)
	}
	return checkApproval(c, issue, person, recs[len(recs)-1].CreatedAt)
}

// checkApproval is Approval's decision, given the comment and the time
// of the issue's latest record.
func checkApproval(c approvalComment, issue int, person, since string) (Approval, error) {
	on, err := strconv.Atoi(c.IssueURL[strings.LastIndex(c.IssueURL, "/")+1:])
	switch {
	case err != nil:
		return Approval{}, fmt.Errorf("comment %s: no issue number in %q", c.URL, c.IssueURL)
	case on != issue:
		return Approval{}, fmt.Errorf("comment %s is on #%d, not #%d", c.URL, on, issue)
	case !strings.EqualFold(c.Login, person):
		return Approval{}, fmt.Errorf("comment %s is by @%s; only @%s, the person named in andon.yaml, confirms a person move", c.URL, c.Login, person)
	case !later(c.CreatedAt, since):
		return Approval{}, fmt.Errorf("comment %s was posted before #%d reached its current state; the person comments again to confirm this move", c.URL, issue)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(c.Body), "\n")
	verb, rest, _ := strings.Cut(strings.TrimSpace(first), " ")
	a := Approval{URL: c.URL, Login: c.Login, App: c.App}
	switch verb {
	case "/approve":
		a.Verb = "approve"
	case "/revise":
		a.Verb = "revise"
		reason, err := text.Clean("the /revise reason", strings.TrimSpace(rest), text.MaxWords, false)
		if err != nil || len(strings.Fields(reason)) < 3 {
			return Approval{}, fmt.Errorf("comment %s: /revise needs a reason of three words or more after it, e.g. /revise the phone layout is missing", c.URL)
		}
		a.Reason = reason
	default:
		return Approval{}, fmt.Errorf("comment %s does not confirm a move: its first line starts with /approve or /revise and a reason", c.URL)
	}
	return a, nil
}

// PersonComment finds the person's newest comment on issue since its
// latest andon record whose first line is a command, /approve or /revise:
// the move the person asked for and nobody has made yet. ok is false when
// there is none. Approval then checks it in full.
func (g GitHub) PersonComment(issue int, person string) (id int64, ok bool, err error) {
	out, err := g.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d/comments", g.Repo, issue), "--paginate",
		"--jq", ".[] | {id, body, created_at, login: .user.login}")
	if err != nil {
		return 0, false, err
	}
	var since string
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var c struct {
			ID        int64  `json:"id"`
			Body      string `json:"body"`
			CreatedAt string `json:"created_at"`
			Login     string `json:"login"`
		}
		if err := dec.Decode(&c); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return 0, false, fmt.Errorf("issue #%d comments: %w", issue, err)
		}
		switch {
		case strings.HasPrefix(c.Body, recordMarker):
			since, id, ok = c.CreatedAt, 0, false // a newer record answers everything before it
		case strings.EqualFold(c.Login, person) && isCommand(c.Body) && (since == "" || later(c.CreatedAt, since)):
			id, ok = c.ID, true
		}
	}
	return id, ok, nil
}

// isCommand: a comment whose first line starts /approve or /revise.
func isCommand(body string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	verb, _, _ := strings.Cut(strings.TrimSpace(first), " ")
	return verb == "/approve" || verb == "/revise"
}

// AnswerComment reads a comment the person wrote on issue: who and how it
// was posted, and its text. It is how an answer the person typed on GitHub
// is recorded in their own words.
func (g GitHub) AnswerComment(issue int, id int64, person string) (Approval, string, error) {
	raw, err := g.api("GET", fmt.Sprintf("repos/%s/issues/comments/%d", g.Repo, id), nil,
		`{url: .html_url, login: .user.login, app: (.performed_via_github_app.slug // ""), body, created_at, issue_url}`)
	if err != nil {
		return Approval{}, "", fmt.Errorf("reading comment %d: %w", id, err)
	}
	var c approvalComment
	if err := json.Unmarshal(bytes.TrimSpace(raw), &c); err != nil {
		return Approval{}, "", fmt.Errorf("comment %d: %w", id, err)
	}
	return checkPersonComment(c, issue, person)
}

func checkPersonComment(c approvalComment, issue int, person string) (Approval, string, error) {
	on, err := strconv.Atoi(c.IssueURL[strings.LastIndex(c.IssueURL, "/")+1:])
	switch {
	case err != nil:
		return Approval{}, "", fmt.Errorf("comment %s: no issue number in %q", c.URL, c.IssueURL)
	case on != issue:
		return Approval{}, "", fmt.Errorf("comment %s is on #%d, not #%d", c.URL, on, issue)
	case !strings.EqualFold(c.Login, person):
		return Approval{}, "", fmt.Errorf("comment %s is by @%s; only @%s, the person named in andon.yaml, answers for the person", c.URL, c.Login, person)
	}
	body, err := text.Clean("the comment", c.Body, text.MaxWords, false)
	if err != nil {
		return Approval{}, "", err
	}
	return Approval{URL: c.URL, Login: c.Login, App: c.App, Verb: "answer"}, body, nil
}

// Comment posts text on the issue as a plain comment, for the person to
// read: andon's records are separate comments, and this one is not one.
func (g GitHub) Comment(issue int, body string) error {
	_, err := g.api("POST", fmt.Sprintf("repos/%s/issues/%d/comments", g.Repo, issue), map[string]string{"body": body}, "")
	return err
}
