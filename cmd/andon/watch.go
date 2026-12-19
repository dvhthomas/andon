package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// watchWorkflow is the GitHub Actions workflow andon watch writes.
const watchWorkflow = ".github/workflows/andon-watch.yml"

// watchSecret is the repository secret the workflow's agent signs in with.
const watchSecret = "CLAUDE_CODE_OAUTH_TOKEN"

// watchTemplate is the workflow, for the person's GitHub login (%[1]s). It
// is an adapter for one agent (Claude Code's GitHub action); andon's core
// only writes it.
const watchTemplate = `name: andon watch

# Written by andon watch. When @%[1]s comments /approve or /revise on an
# issue, an agent runs andon issue brief, which records the comment as the
# person's move (andon checks who wrote it), and carries on role after role
# until the issue is done or it is the person's turn again. Without this
# file nothing is lost: the next agent that runs andon picks the comment up.

on:
  issue_comment:
    types: [created]

permissions: {}

jobs:
  work:
    if: >-
      !github.event.issue.pull_request &&
      github.event.comment.user.login == '%[1]s' &&
      (startsWith(github.event.comment.body, '/approve') || startsWith(github.event.comment.body, '/revise'))
    runs-on: ubuntu-latest
    timeout-minutes: 180
    concurrency: andon-issue-${{ github.event.issue.number }}
    permissions:
      contents: write
      issues: write
      pull-requests: write
      id-token: write
      actions: read
    steps:
      - uses: actions/checkout@v5
        with:
          fetch-depth: 0

      - uses: actions/setup-go@v6
        with:
          go-version: stable

      - name: Install andon
        run: go install github.com/dvhthomas/andon/cmd/andon@latest

      - name: Work the issue
        uses: anthropics/claude-code-action@v1
        with:
          claude_code_oauth_token: ${{ secrets.%[2]s }}
          claude_args: "--max-turns 400 --allowedTools Bash,Read,Edit,MultiEdit,Write,Glob,Grep"
          prompt: >-
            Run andon issue brief ${{ github.event.issue.number }} and follow
            it as the role it names. Then run the brief again for the next
            role, and keep going until the issue is done or andon says it is
            the person's turn. Never make the person's moves yourself.
`

// askSecret asks the person for the agent's token at the terminal. Tests
// replace it.
var askSecret = func(question string) (string, error) { return askAtTerminal(question) }

// setSecret stores value as the repository secret name, through gh. Tests
// replace it.
var setSecret = func(repo, name, value string) error {
	cmd := exec.Command("gh", "secret", "set", name, "--repo", repo)
	cmd.Stdin = strings.NewReader(value)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("gh secret set %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// cmdWatch sets up, once, the workflow that starts an agent when the
// person comments /approve or /revise on an issue, and its secret.
func cmdWatch(args []string) error {
	if len(args) > 0 {
		return callErr("watch", "`andon watch` takes no arguments")
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	repo, ok := strings.CutPrefix(cfg.Tracker, "github:")
	if !ok {
		return errors.New("andon watch starts an agent on a comment on a GitHub issue, and this repo's issues are not on GitHub: andon.yaml needs tracker: github:OWNER/REPO")
	}
	if cfg.PersonGitHub == "" {
		return errors.New("andon watch starts an agent on the person's own comment, and andon.yaml names no person_github: the person adds their GitHub login there first")
	}
	if fileExists(watchWorkflow) {
		fmt.Printf("kept: %s (already there; delete it to have andon write it again)\n", watchWorkflow)
	} else {
		if err := os.MkdirAll(filepath.Dir(watchWorkflow), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(watchWorkflow, fmt.Appendf(nil, watchTemplate, cfg.PersonGitHub, watchSecret), 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote: %s (commit it to the main branch)\n", watchWorkflow)
	}
	command := fmt.Sprintf("gh secret set %s --repo %s", watchSecret, repo)
	token, err := askSecret(fmt.Sprintf("Paste the agent's token for %s (from `claude setup-token`), or press Enter to skip: ", watchSecret))
	switch {
	case errors.Is(err, errNoTerminal) || (err == nil && strings.TrimSpace(token) == ""):
		fmt.Printf("secret: not set. Store the agent's token once, in your own terminal:\n  claude setup-token\n  %s\n", command)
		return nil
	case err != nil:
		return err
	}
	if err := setSecret(repo, watchSecret, strings.TrimSpace(token)); err != nil {
		return err
	}
	fmt.Printf("secret: %s stored in %s\n", watchSecret, repo)
	return nil
}
