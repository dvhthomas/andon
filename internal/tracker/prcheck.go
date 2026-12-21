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
	StartedAt  string `json:"started_at"` // RFC 3339; a re-run starts later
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
	if run.Checks, err = g.HeadChecks(run.Head); err != nil {
		return PRRun{}, err
	}
	return run, nil
}

// HeadChecks are the check runs on commit sha.
func (g GitHub) HeadChecks(sha string) ([]CheckRun, error) {
	out, err := g.api("GET", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", g.Repo, sha), nil, "")
	if err != nil {
		return nil, err
	}
	var checks struct {
		Runs []CheckRun `json:"check_runs"`
	}
	if err := json.Unmarshal(out, &checks); err != nil {
		return nil, fmt.Errorf("reading check runs: %w", err)
	}
	return checks.Runs, nil
}

// Failed are the names of the checks whose latest run failed: a re-run
// that passed, or a run cancelled for a newer one, clears an older failure.
func Failed(runs []CheckRun) []string {
	latest := map[string]CheckRun{}
	var order []string
	for _, r := range runs {
		was, seen := latest[r.Name]
		if !seen {
			order = append(order, r.Name)
		}
		if !seen || r.StartedAt > was.StartedAt {
			latest[r.Name] = r
		}
	}
	var out []string
	for _, name := range order {
		if r := latest[name]; r.Status == "completed" && !passing[r.Conclusion] && r.Conclusion != "cancelled" {
			out = append(out, name)
		}
	}
	return out
}
