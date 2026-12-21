package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/prpolicy"
	"github.com/dvhthomas/andon/internal/tracker"
)

// prSource is GitHub as the pull request policy sees it.
type prSource interface {
	PullRequest(n int) (tracker.PR, error)
	SetStatus(sha, state, description string) error
	HeadChecks(sha string) ([]tracker.CheckRun, error)
	Comment(n int, body string) error
}

// openPRs reaches a repo's pull requests; tests replace it.
var openPRs = func(repo string) prSource { return tracker.GitHub{Repo: repo, Run: tracker.GHCLI} }

// prTarget names a pull request and the person who speaks for it.
type prTarget struct {
	pr     int
	repo   string
	person string
}

func (o *prTarget) define(fs *flag.FlagSet) {
	fs.IntVar(&o.pr, "pr", 0, "The pull request `number` on GitHub; its comments are where the person approves a change or skips a check.")
	fs.StringVar(&o.repo, "repo", "", "The repository as `OWNER/REPO`. Left out, it is andon.yaml's github: tracker, or else the GITHUB_REPOSITORY variable that Actions sets.")
	fs.StringVar(&o.person, "person", "", "The person's GitHub `login`, the only account whose typed comments count. Left out, it is andon.yaml's person_github.")
}

// resolve fills the repo and person from andon.yaml and the environment.
func (o *prTarget) resolve(cmd string) error {
	cfg, cfgErr := config.Load(".")
	if o.repo == "" && cfgErr == nil {
		o.repo, _ = strings.CutPrefix(cfg.Tracker, "github:")
		if o.repo == cfg.Tracker {
			o.repo = ""
		}
	}
	if o.repo == "" {
		o.repo = os.Getenv("GITHUB_REPOSITORY")
	}
	if o.person == "" && cfgErr == nil {
		o.person = cfg.PersonGitHub
	}
	switch {
	case o.repo == "":
		return callErr(cmd, "name the repository with --repo OWNER/REPO")
	case o.person == "":
		return callErr(cmd, "name the person with --person LOGIN, or set person_github in andon.yaml")
	}
	return nil
}

type prCheckOpts struct {
	prTarget
	status bool
}

func (o *prCheckOpts) define(fs *flag.FlagSet) {
	o.prTarget.define(fs)
	fs.BoolVar(&o.status, "status", false, "Also set the commit status `andon` on the head commit, so a ruleset on main can require it before any merge.")
}

// cmdPRCheck judges a pull request from what GitHub records, never its
// code: a change to the factory's rules needs the person's approval (B-PR-02).
func cmdPRCheck(args []string) error {
	var o prCheckOpts
	if _, err := parseFlags("pr-check", o.define, args); err != nil {
		return err
	}
	if o.pr <= 0 {
		return callErr("pr-check", "name the pull request with --pr N")
	}
	if err := o.resolve("pr-check"); err != nil {
		return err
	}
	src := openPRs(o.repo)
	pr, err := src.PullRequest(o.pr)
	if err != nil {
		return err
	}
	problems := prpolicy.Check(pr, o.person)
	if o.status {
		state, desc := "success", "the person's files are unchanged or approved"
		if len(problems) > 0 {
			state, desc = "failure", problems[0]
		}
		if err := src.SetStatus(pr.Head, state, desc); err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	fmt.Printf("pr-check: #%d passes\n", pr.Number)
	return nil
}
