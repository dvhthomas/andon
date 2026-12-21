// Package prpolicy decides what a pull request needs from the person: their
// approval when it changes the factory's own rules, and their word before a
// check is skipped. It reads only data GitHub records, never the pull
// request's code, so CI can run it from the base branch.
package prpolicy

import (
	"fmt"
	"strings"
	"time"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/glob"
	"github.com/dvhthomas/andon/internal/tracker"
)

// Comment is one comment on a pull request, as GitHub records it.
type Comment = tracker.PRComment

// PR is what the policy reads from a pull request.
type PR = tracker.PR

// Guarded are the files that set the factory's rules: andon's settings and
// hooks, the CI that enforces them, and the agent harness's settings.
var Guarded = append(append([]string{}, config.SettingsPaths...), ".github/workflows/**", ".claude/settings.json")

// minSkipWords is the shortest reason a /skip may give.
const minSkipWords = 3

// Check lists what stops the pull request: each guarded file it changes,
// unless person approved it. Empty means it may merge, as far as the
// policy goes.
func Check(pr PR, person string) []string {
	var guarded []string
	for _, f := range pr.Files {
		if glob.Any(Guarded, f) {
			guarded = append(guarded, f)
		}
	}
	if len(guarded) == 0 {
		return nil
	}
	why := approvalProblem(pr, person)
	if why == "" {
		return nil
	}
	var out []string
	for _, f := range guarded {
		out = append(out, fmt.Sprintf("pr-check: %s is one of the person's files; @%s approves this pull request with a /approve comment typed on GitHub (%s)", f, person, why))
	}
	return out
}

// approvalProblem is why pr has no approval from person, or "".
func approvalProblem(pr PR, person string) string {
	if pr.PushedAt == "" {
		return "andon cannot tell when the head was pushed, so no comment can approve it"
	}
	why := "there is none"
	for _, c := range pr.Comments {
		if !strings.EqualFold(c.Login, person) || command(c.Body) != "/approve" {
			continue
		}
		switch {
		case c.App != "":
			why = fmt.Sprintf("the /approve at %s was posted through the %s app, not typed by the person", c.CreatedAt, c.App)
		case !after(c.CreatedAt, pr.PushedAt):
			why = fmt.Sprintf("the /approve at %s came before the latest push; approve again", c.CreatedAt)
		default:
			return ""
		}
	}
	return why
}

// Skip is the person's reason for skipping check on this head: their
// newest comment, typed on GitHub after the head was pushed, whose first
// line is `/skip <check> <reason>`.
func Skip(pr PR, person, check string) (reason string, ok bool) {
	if pr.PushedAt == "" {
		return "", false
	}
	for _, c := range pr.Comments {
		if !strings.EqualFold(c.Login, person) || c.App != "" || !after(c.CreatedAt, pr.PushedAt) {
			continue
		}
		fields := strings.Fields(firstLine(c.Body))
		if len(fields) < 2+minSkipWords || fields[0] != "/skip" || fields[1] != check {
			continue
		}
		reason, ok = strings.Join(fields[2:], " "), true
	}
	return reason, ok
}

func firstLine(body string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	return strings.TrimSpace(first)
}

func command(body string) string {
	verb, _, _ := strings.Cut(firstLine(body), " ")
	return verb
}

// after: a is later than b. A time that does not parse is never later, so
// a malformed record approves nothing.
func after(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	return errA == nil && errB == nil && ta.After(tb)
}
