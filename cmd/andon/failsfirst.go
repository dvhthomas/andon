package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/glob"
	itemproof "github.com/dvhthomas/andon/internal/proof"
	"github.com/dvhthomas/andon/internal/prpolicy"
	"github.com/dvhthomas/andon/internal/red"
)

// noTestNeeded is the PR-body line that says why a code change has no
// failing test. It must give a reason after the colon (B-PR-01).
var noTestNeeded = regexp.MustCompile(`(?im)^\s*no failing test needed:\s*\S`)

type failsFirstOpts struct {
	prTarget
	base  string
	code  list
	prove list
}

func (o *failsFirstOpts) define(fs *flag.FlagSet) {
	o.prTarget.define(fs)
	fs.StringVar(&o.base, "base", "origin/main", "The `ref` the pull request merges into; its tests are run on the commit where the branch left it.")
	fs.Var(&o.code, "code", "A `glob` of files that are code; a changed file matching it, and no test rule, needs a test. Repeatable.")
	fs.Var(&o.prove, "prove", "A test rule, `glob=command`, as in andon.yaml's prove: ({files}, {dirs}). Added to andon.yaml's rules, or used alone where there is no andon.yaml. Repeatable.")
}

// proveRules are andon.yaml's prove rules, if there is one, then the
// --prove flags.
func proveRules(flags []string) ([]itemproof.Rule, error) {
	var rules []itemproof.Rule
	if cfg, err := config.Load("."); err == nil {
		rules = append(rules, cfg.Prove...)
	}
	for _, f := range flags {
		g, cmd, ok := strings.Cut(f, "=")
		if !ok || g == "" || cmd == "" {
			return nil, callErr("fails-first", "--prove %q is not glob=command", f)
		}
		rules = append(rules, itemproof.Rule{Tests: []string{g}, Run: cmd})
	}
	return rules, nil
}

// testsAndCode splits the changed files into tests (a prove rule matches)
// and code (a --code glob matches, and no prove rule does).
func testsAndCode(changed []string, rules []itemproof.Rule, code []string) (tests, codeFiles []string) {
	for _, f := range changed {
		isTest := false
		for _, r := range rules {
			if glob.Any(r.Tests, f) {
				isTest = true
				break
			}
		}
		switch {
		case isTest:
			tests = append(tests, f)
		case glob.Any(code, f):
			codeFiles = append(codeFiles, f)
		}
	}
	return tests, codeFiles
}

const failsFirstHow = `Write a test that shows the bug or the new behaviour, see it fail on the
base, then change the code until it passes. If nothing a user or a caller
can observe changed (a refactor, a version bump), say so in the pull request
body on a line of its own:

  No failing test needed: <why>`

const failsFirstPersonHow = `Write a test that shows the bug or the new behaviour, see it fail on the
base, then change the code until it passes. If nothing a user or a caller
can observe changed (a refactor, a version bump), @%s can let it through
with a comment typed on the pull request:

  /skip fails-first <why>`

// personSkip is the person's typed /skip fails-first on the pull request.
func personSkip(o prTarget) (string, bool, error) {
	if err := o.resolve("fails-first"); err != nil {
		return "", false, err
	}
	pr, err := openPRs(o.repo).PullRequest(o.pr)
	if err != nil {
		return "", false, err
	}
	reason, ok := prpolicy.Skip(pr, o.person, "fails-first")
	return reason, ok, nil
}

// cmdFailsFirst judges a pull request: a change to code must come with a
// test that fails without it and passes with it (B-PR-01).
func cmdFailsFirst(args []string) error {
	var o failsFirstOpts
	if _, err := parseFlags("fails-first", o.define, args); err != nil {
		return err
	}
	if len(o.code) == 0 {
		return callErr("fails-first", "name the code with at least one --code glob")
	}
	rules, err := proveRules(o.prove)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return callErr("fails-first", "no test rules: add prove: to andon.yaml or give --prove glob=command")
	}
	mergeBase, err := gitOut(".", "merge-base", o.base, "HEAD")
	if err != nil {
		return fmt.Errorf("fails-first: finding where HEAD left %s: %w", o.base, err)
	}
	all, err := gitOut(".", "diff", "--name-only", mergeBase, "HEAD")
	if err != nil {
		return err
	}
	kept, err := gitOut(".", "diff", "--name-only", "--diff-filter=d", mergeBase, "HEAD")
	if err != nil {
		return err
	}
	_, codeFiles := testsAndCode(strings.Fields(all), rules, o.code)
	tests, _ := testsAndCode(strings.Fields(kept), rules, o.code)

	if len(codeFiles) == 0 {
		fmt.Println("fails-first: no code changed")
		return nil
	}
	how := failsFirstHow
	if o.pr > 0 {
		reason, skipped, err := personSkip(o.prTarget)
		if err != nil {
			return err
		}
		if skipped {
			fmt.Printf("fails-first: @%s skipped it: %s\n", o.person, reason)
			return nil
		}
		how = fmt.Sprintf(failsFirstPersonHow, o.person)
	} else if noTestNeeded.MatchString(os.Getenv("PR_BODY")) {
		fmt.Println("fails-first: the pull request says no failing test is needed")
		return nil
	}
	if len(tests) == 0 {
		return fmt.Errorf("fails-first: %s changed, but no test did.\n\n%s", strings.Join(codeFiles, ", "), how)
	}
	cmds, _, _ := itemproof.Commands(rules, tests)
	before, err := red.RunAt(".", mergeBase, tests, cmds)
	if err != nil {
		return err
	}
	if !before.Failed {
		return fmt.Errorf("fails-first: the tests this change adds (%s) pass without the change, so they do not show it.\n\n%s", strings.Join(tests, ", "), how)
	}
	after, err := red.RunAt(".", "HEAD", tests, cmds)
	if err != nil {
		return err
	}
	if after.Failed {
		return fmt.Errorf("fails-first: the tests this change adds (%s) still fail with the change:\n%s", strings.Join(tests, ", "), after.Output)
	}
	fmt.Printf("fails-first: %s fail without the change and pass with it\n", strings.Join(tests, ", "))
	return nil
}
