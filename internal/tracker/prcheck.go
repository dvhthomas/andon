package tracker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// CheckRun is one CI check on a commit, as GitHub reports it.
type CheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// PRRun is a branch's open pull request and the checks on its head.
type PRRun struct {
	Found  bool
	Number int
	Head   string
	Checks []CheckRun
}

// passing are the conclusions that count as a pass (B-WORKFLOW-05).
var passing = map[string]bool{"success": true, "neutral": true, "skipped": true}

// PRGreen says why a pull request run is not yet evidence, or nil when its
// head is the commit checked out (local) and every check on it passed.
func PRGreen(r PRRun, local string) error {
	if !r.Found {
		return fmt.Errorf("pr-green: no open pull request for this branch; push it and open one")
	}
	if r.Head != local {
		return fmt.Errorf("pr-green: pull request #%d is at %.10s, not this commit %.10s; push, then wait for its checks", r.Number, r.Head, local)
	}
	if len(r.Checks) == 0 {
		return fmt.Errorf("pr-green: pull request #%d has no checks on this commit yet; wait for CI", r.Number)
	}
	var running, failed []string
	for _, c := range r.Checks {
		switch {
		case c.Status != "completed":
			running = append(running, c.Name)
		case !passing[c.Conclusion]:
			failed = append(failed, c.Name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("pr-green: failed: %s (pull request #%d)", strings.Join(failed, ", "), r.Number)
	}
	if len(running) > 0 {
		return fmt.Errorf("pr-green: still running: %s (pull request #%d); wait for them", strings.Join(running, ", "), r.Number)
	}
	return nil
}

// PRRun reads the open pull request from branch and the check runs on its
// head commit.
func (g GitHub) PRRun(branch string) (PRRun, error) {
	owner, _, _ := strings.Cut(g.Repo, "/")
	q := url.Values{"head": {owner + ":" + branch}, "state": {"open"}}
	out, err := g.api("GET", fmt.Sprintf("repos/%s/pulls?%s", g.Repo, strings.NewReplacer("%3A", ":", "%2F", "/").Replace(q.Encode())), nil, "")
	if err != nil {
		return PRRun{}, err
	}
	var pulls []struct {
		Number int `json:"number"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.Unmarshal(out, &pulls); err != nil {
		return PRRun{}, fmt.Errorf("reading pull requests: %w", err)
	}
	if len(pulls) == 0 {
		return PRRun{}, nil
	}
	run := PRRun{Found: true, Number: pulls[0].Number, Head: pulls[0].Head.SHA}
	out, err = g.api("GET", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", g.Repo, run.Head), nil, "")
	if err != nil {
		return PRRun{}, err
	}
	var checks struct {
		Runs []CheckRun `json:"check_runs"`
	}
	if err := json.Unmarshal(out, &checks); err != nil {
		return PRRun{}, fmt.Errorf("reading check runs: %w", err)
	}
	run.Checks = checks.Runs
	return run, nil
}
