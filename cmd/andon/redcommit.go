package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/config"
)

// cmdRedCommit tells a pre-commit hook whether the staged change is the
// branch's red commit: the first since it left main that changes code,
// which the red check takes as the failing tests (B-RED-01). The hook may
// skip its test run for that commit only; the red check proves later that
// those tests fail without the code.
func cmdRedCommit(args []string) error {
	if len(args) > 0 {
		return callErr("hook red-commit", "`andon hook red-commit` takes no arguments")
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	current, err := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(current) == cfg.Main {
		return fmt.Errorf("not a red commit: this is %s, and failing tests are committed on a branch", cfg.Main)
	}
	staged, err := gitOut(".", "diff", "--cached", "--name-only")
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(strings.Fields(staged), func(f string) bool { return cfg.KindOf(f) == config.Code }) {
		return errors.New("not a red commit: it stages no code")
	}
	fork := branch.ForkPoint(".", "HEAD", cfg.Main)
	if fork == "" {
		return fmt.Errorf("not a red commit: the branch shares no history with %s", cfg.Main)
	}
	commits, err := branch.Read(".", fork)
	if err != nil {
		return err
	}
	for _, c := range commits {
		if slices.ContainsFunc(c.Files, func(f string) bool { return cfg.KindOf(f) == config.Code }) {
			return fmt.Errorf("not a red commit: %.10s already changed code on this branch, so this commit runs the tests", c.Hash)
		}
	}
	fmt.Println("red commit: the branch's first code commit, the failing tests on their own; the red check proves they fail")
	return nil
}
