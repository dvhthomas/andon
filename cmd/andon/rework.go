package main

import (
	"fmt"
	"strings"

	"github.com/dvhthomas/andon/internal/tracker"
)

// maxReworks is how many times a red pull request goes back to an agent
// before andon stops it for the person (B-REWORK-01, I-LOOP-01).
const maxReworks = 3

// reworkStopCode is rework's exit status when it stopped the work: the
// workflow starts no agent.
const reworkStopCode = exitStopped

// reworkMarker and stopMarker mark andon's own comments on the pull
// request, which are how it counts tries and says it stopped only once.
const (
	reworkMarker = "<!-- andon:rework -->"
	stopMarker   = "<!-- andon:stopped -->"
)

// stopped is the error for work andon handed to the person.
type stopped struct{ msg string }

func (s stopped) Error() string { return s.msg }

// reworkPrompt is what the agent that fixes the pull request is told.
const reworkPrompt = `The checks on pull request #%d failed: %s (try %d of %d).
1. Read the failing logs: gh api repos/%s/commits/%s/check-runs, then each run's details.
2. Show the failure with a failing test before you change code; a check
   that fails without a test that shows why is not fixed.
3. Fix the cause and push to the pull request's branch.
4. A flaky test is a bug to fix. Never re-run a check until it passes,
   never skip or disable a test, and never push an empty commit.
If an andon issue is on this branch, run andon issue brief for it first.`

// cmdRework decides what happens after a check fails on a pull request:
// back to an agent, or, after maxReworks tries, stop for the person.
func cmdRework(args []string) error {
	var o prTarget
	if _, err := parseFlags("rework", o.define, args); err != nil {
		return err
	}
	if o.pr <= 0 {
		return callErr("rework", "name the pull request with --pr N")
	}
	if err := o.resolve("rework"); err != nil {
		return err
	}
	src := openPRs(o.repo)
	pr, err := src.PullRequest(o.pr)
	if err != nil {
		return err
	}
	runs, err := src.HeadChecks(pr.Head)
	if err != nil {
		return err
	}
	failed := tracker.Failed(runs)
	if len(failed) == 0 {
		fmt.Printf("rework: #%d has no failed check at %.10s; nothing to rework\n", o.pr, pr.Head)
		return nil
	}
	tries, announced := 0, false
	for _, c := range pr.Comments {
		tries += strings.Count(c.Body, reworkMarker)
		announced = announced || strings.Contains(c.Body, stopMarker)
	}
	names := strings.Join(failed, ", ")
	if tries >= maxReworks {
		msg := fmt.Sprintf("@%s: the checks on this pull request failed %d times. andon has stopped; it is yours to decide.", o.person, maxReworks)
		if !announced {
			if err := src.Comment(o.pr, stopMarker+"\n"+msg+"\n\nFailing now: "+names+"."); err != nil {
				return err
			}
		}
		return stopped{"rework: " + msg}
	}
	try := tries + 1
	if err := src.Comment(o.pr, fmt.Sprintf("%s\nandon: checks failed: %s. Sending it back to an agent (try %d of %d).", reworkMarker, names, try, maxReworks)); err != nil {
		return err
	}
	fmt.Printf(reworkPrompt+"\n", o.pr, names, try, maxReworks, o.repo, pr.Head)
	return nil
}
