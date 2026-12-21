package tracker

import (
	"encoding/json"
	"fmt"
	"slices"
)

// PRComment is one comment on a pull request, as GitHub records it.
type PRComment struct {
	Login     string // its author
	App       string // the app it was posted through; "" when typed on GitHub
	Body      string
	CreatedAt string // RFC 3339, GitHub's clock
}

// PR is what andon's pull request policy reads.
type PR struct {
	Number   int
	Head     string      // the head commit
	PushedAt string      // when GitHub first saw the head (its first check suite); "" if unknown
	Files    []string    // the changed files
	Comments []PRComment // oldest first
}

// perPage is the page size for listing a pull request's files and comments.
const perPage = 100

// PullRequest reads what the PR policy judges: the head, its changed files,
// its comments with who posted them and how, and when GitHub first saw the
// head, which is when GitHub created its first check suite. The author
// cannot set that time, unlike a commit's own date.
func (g GitHub) PullRequest(n int) (PR, error) {
	pr := PR{Number: n}
	raw, err := g.api("GET", fmt.Sprintf("repos/%s/pulls/%d", g.Repo, n), nil, "")
	if err != nil {
		return pr, err
	}
	var head struct {
		Head struct{ SHA string } `json:"head"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return pr, fmt.Errorf("pull request #%d in %s: %w", n, g.Repo, err)
	}
	if head.Head.SHA == "" {
		return pr, fmt.Errorf("pull request #%d in %s has no head commit", n, g.Repo)
	}
	pr.Head = head.Head.SHA

	if err := g.pages(fmt.Sprintf("repos/%s/pulls/%d/files", g.Repo, n), func(raw []byte) (int, error) {
		var files []struct{ Filename string }
		err := json.Unmarshal(raw, &files)
		for _, f := range files {
			pr.Files = append(pr.Files, f.Filename)
		}
		return len(files), err
	}); err != nil {
		return pr, err
	}

	if err := g.pages(fmt.Sprintf("repos/%s/issues/%d/comments", g.Repo, n), func(raw []byte) (int, error) {
		var cs []struct {
			User      struct{ Login string }
			Body      string
			CreatedAt string                 `json:"created_at"`
			App       *struct{ Slug string } `json:"performed_via_github_app"`
		}
		err := json.Unmarshal(raw, &cs)
		for _, c := range cs {
			pc := PRComment{Login: c.User.Login, Body: c.Body, CreatedAt: c.CreatedAt}
			if c.App != nil {
				pc.App = c.App.Slug
				if pc.App == "" {
					pc.App = "unnamed"
				}
			}
			pr.Comments = append(pr.Comments, pc)
		}
		return len(cs), err
	}); err != nil {
		return pr, err
	}

	raw, err = g.api("GET", fmt.Sprintf("repos/%s/commits/%s/check-suites?per_page=%d", g.Repo, pr.Head, perPage), nil, "")
	if err != nil {
		return pr, err
	}
	var suites struct {
		CheckSuites []struct {
			CreatedAt string `json:"created_at"`
		} `json:"check_suites"`
	}
	if err := json.Unmarshal(raw, &suites); err != nil {
		return pr, fmt.Errorf("check suites of %s: %w", pr.Head, err)
	}
	var times []string
	for _, s := range suites.CheckSuites {
		if s.CreatedAt != "" {
			times = append(times, s.CreatedAt)
		}
	}
	if len(times) > 0 {
		pr.PushedAt = slices.Min(times) // RFC 3339 in UTC sorts as text
	}
	return pr, nil
}

// pages calls read on each page of a list until a short page.
func (g GitHub) pages(path string, read func([]byte) (int, error)) error {
	for page := 1; ; page++ {
		raw, err := g.api("GET", fmt.Sprintf("%s?per_page=%d&page=%d", path, perPage, page), nil, "")
		if err != nil {
			return err
		}
		n, err := read(raw)
		if err != nil {
			return fmt.Errorf("%s page %d: %w", path, page, err)
		}
		if n < perPage {
			return nil
		}
	}
}

// statusContext is the commit status pr-check sets, which a ruleset requires.
const statusContext = "andon"

// maxStatusDescription is GitHub's limit on a status description.
const maxStatusDescription = 140

// SetStatus sets the andon commit status on sha: success or failure.
func (g GitHub) SetStatus(sha, state, description string) error {
	if r := []rune(description); len(r) > maxStatusDescription {
		description = string(r[:maxStatusDescription-1]) + "…"
	}
	_, err := g.api("POST", fmt.Sprintf("repos/%s/statuses/%s", g.Repo, sha),
		map[string]string{"state": state, "context": statusContext, "description": description}, "")
	return err
}
