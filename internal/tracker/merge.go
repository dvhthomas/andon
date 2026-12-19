package tracker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// MergedActor is who the move to done is recorded as when GitHub shows the
// issue closed by a merged pull request (B-WORKFLOW-04): the merge, not a
// role.
const MergedActor = "merged"

// MergeEv is the evidence for that move: the pull request's URL.
const MergeEv = "merge"

// mergeGrace is how long after a merge GitHub may take to close the issue
// the pull request referenced.
const mergeGrace = time.Minute

// mergeRef is a merged pull request that referenced the issue.
type mergeRef struct {
	URL      string `json:"url"`
	MergedAt string `json:"merged_at"`
}

// moveByMerge is the one move a merge makes: to done, from a state whose
// move there asks for no evidence, with the pull request named.
func moveByMerge(is Issue, w Workflow, to string, p Proof, now time.Time) (Issue, string, error) {
	if to != Done {
		return is, "", fmt.Errorf("a merge only finishes an issue; it cannot move #%d to %s", is.ID, to)
	}
	e, err := w.Edge(is.State, Done)
	if err != nil {
		return is, "", err
	}
	if len(e.Accepts) > 0 {
		return is, "", fmt.Errorf("%s → %s needs %s, which a merge does not give", e.From, e.To, strings.Join(e.Accepts, " or "))
	}
	if p.Kind != MergeEv || p.Ref == "" {
		return is, "", errors.New("a merge finishes an issue only with the pull request that closed it")
	}
	return record(is, Done, MergedActor, p, "closed by a merged pull request", now), "", nil
}

// ClosedByMerge reports the pull request whose merge closed issue id: one
// in this repo that referenced it and merged as it closed.
func (g GitHub) ClosedByMerge(id int) (string, bool, error) {
	raw, err := g.api("GET", fmt.Sprintf("repos/%s/issues/%d", g.Repo, id), nil, `{state, closed_at: (.closed_at // "")}`)
	if err != nil {
		return "", false, err
	}
	var m struct {
		State    string `json:"state"`
		ClosedAt string `json:"closed_at"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &m); err != nil {
		return "", false, fmt.Errorf("#%d: %w", id, err)
	}
	if m.State != "closed" {
		return "", false, nil
	}
	out, err := g.gh(nil, "api", "-X", "GET", fmt.Sprintf("repos/%s/issues/%d/timeline", g.Repo, id), "--paginate",
		"--jq", `.[] | select(.event == "cross-referenced" and .source.issue.pull_request.merged_at != null) | {url: .source.issue.html_url, merged_at: .source.issue.pull_request.merged_at, repo: .source.issue.repository.full_name}`)
	if err != nil {
		return "", false, err
	}
	var refs []mergeRef
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var r struct {
			mergeRef
			Repo string `json:"repo"`
		}
		if err := dec.Decode(&r); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return "", false, fmt.Errorf("#%d timeline: %w", id, err)
		}
		if strings.EqualFold(r.Repo, g.Repo) {
			refs = append(refs, r.mergeRef)
		}
	}
	url, ok := closedByMerge(m.ClosedAt, refs)
	return url, ok, nil
}

// closedByMerge picks the pull request merged as the issue closed: at or
// before closedAt, by no more than mergeGrace.
func closedByMerge(closedAt string, refs []mergeRef) (string, bool) {
	closed, err := time.Parse(time.RFC3339, closedAt)
	if err != nil {
		return "", false
	}
	for _, r := range refs {
		merged, err := time.Parse(time.RFC3339, r.MergedAt)
		if err != nil {
			continue
		}
		if d := closed.Sub(merged); d >= 0 && d <= mergeGrace {
			return r.URL, true
		}
	}
	return "", false
}
