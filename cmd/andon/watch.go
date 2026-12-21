package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// watchWorkflow is the GitHub Actions workflow andon watch writes.
const watchWorkflow = ".github/workflows/andon-watch.yml"

// watchSecret is the repository secret the workflow's agent signs in with.
const watchSecret = "CLAUDE_CODE_OAUTH_TOKEN"

// watchAPIKeySecret is the other way in: an Anthropic API key, which the
// person can make in a browser when they have no terminal for
// `claude setup-token`. The workflow uses whichever is set.
const watchAPIKeySecret = "ANTHROPIC_API_KEY"

// apiKeyPrefix starts every Anthropic API key; a subscription token does
// not start with it.
const apiKeyPrefix = "sk-ant-api"

// watchTemplate is the workflow, for the person's GitHub login (%[1]s), the
// token's secret (%[2]s), the andon version to install (%[3]s) and the API
// key's secret (%[4]s). It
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
%[5]s
permissions: {}

jobs:
  work:
    if: >-
      github.event_name == 'issue_comment' &&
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
        run: go install github.com/dvhthomas/andon/cmd/andon@%[3]s

      - name: Work the issue
        uses: anthropics/claude-code-action@v1
        with:
          claude_code_oauth_token: ${{ secrets.%[2]s }}
          anthropic_api_key: ${{ secrets.%[4]s }}
          claude_args: "--max-turns 400 --allowedTools Bash,Read,Edit,MultiEdit,Write,Glob,Grep"
          prompt: >-
            Run andon issue brief ${{ github.event.issue.number }} and follow
            it as the role it names. Then run the brief again for the next
            role, and keep going until the issue is done or andon says it is
            the person's turn. Never make the person's moves yourself.
%[6]s`

// reworkTrigger and reworkJob are the watch workflow's parts that send a
// red pull request back to an agent (B-REWORK-01). The trigger takes the
// workflows to watch, as quoted names; the job takes the token's secret,
// the API key's secret and the andon version, as watchTemplate does.
const reworkTrigger = `  workflow_run:
    workflows: [%[1]s]
    types: [completed]
`

const reworkJob = `
  rework:
    if: >-
      github.event_name == 'workflow_run' &&
      github.event.workflow_run.event == 'pull_request' &&
      github.event.workflow_run.conclusion == 'failure' &&
      github.event.workflow_run.pull_requests[0] != null
    runs-on: ubuntu-latest
    timeout-minutes: 120
    concurrency: andon-pr-${{ github.event.workflow_run.pull_requests[0].number }}
    permissions:
      contents: write
      issues: write
      pull-requests: write
      checks: read
      id-token: write
      actions: read
    steps:
      - uses: actions/checkout@v5
        with:
          ref: ${{ github.event.workflow_run.head_branch }}
          fetch-depth: 0

      - uses: actions/setup-go@v6
        with:
          go-version: stable

      - name: Install andon
        run: go install github.com/dvhthomas/andon/cmd/andon@%[3]s

      # Exits 3, and so stops here, once the pull request has been sent
      # back three times: then it is the person's to decide.
      - name: Decide
        id: rework
        env:
          GH_TOKEN: ${{ github.token }}
          PR: ${{ github.event.workflow_run.pull_requests[0].number }}
        run: |
          {
            echo 'prompt<<ANDON_EOF'
            andon rework --pr "$PR"
            echo 'ANDON_EOF'
          } >> "$GITHUB_OUTPUT"

      - name: Fix the pull request
        uses: anthropics/claude-code-action@v1
        with:
          claude_code_oauth_token: ${{ secrets.%[1]s }}
          anthropic_api_key: ${{ secrets.%[2]s }}
          claude_args: "--max-turns 300 --allowedTools Bash,Read,Edit,MultiEdit,Write,Glob,Grep"
          prompt: ${{ steps.rework.outputs.prompt }}
`

// prWorkflows are the names of the repo's workflows that run on pull
// requests, which the watcher sends back to an agent when they fail.
func prWorkflows(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
	more, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
	var names []string
	for _, f := range append(files, more...) {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var wf struct {
			Name string    `yaml:"name"`
			On   yaml.Node `yaml:"on"`
		}
		if yaml.Unmarshal(raw, &wf) != nil || wf.Name == "" || !onPullRequest(wf.On) {
			continue
		}
		names = append(names, wf.Name)
	}
	return names
}

// onPullRequest: a workflow's on: names the pull_request event, as a
// word, a list entry or a key.
func onPullRequest(on yaml.Node) bool {
	switch on.Kind {
	case yaml.ScalarNode:
		return on.Value == "pull_request"
	case yaml.SequenceNode:
		for _, n := range on.Content {
			if n.Value == "pull_request" {
				return true
			}
		}
	case yaml.MappingNode:
		for i := 0; i < len(on.Content); i += 2 {
			if on.Content[i].Value == "pull_request" {
				return true
			}
		}
	}
	return false
}

// watchFile is the workflow for this repo: the approval job, and the
// rework job when some workflow runs on pull requests.
func watchFile(person, version string) []byte {
	trigger, job := "", ""
	if names := prWorkflows(filepath.Dir(watchWorkflow)); len(names) > 0 {
		quoted := make([]string, len(names))
		for i, n := range names {
			quoted[i] = strconv.Quote(n)
		}
		trigger = fmt.Sprintf(reworkTrigger, strings.Join(quoted, ", "))
		job = fmt.Sprintf(reworkJob, watchSecret, watchAPIKeySecret, version)
	}
	return fmt.Appendf(nil, watchTemplate, person, watchSecret, version, watchAPIKeySecret, trigger, job)
}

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
		if err := os.WriteFile(watchWorkflow, watchFile(cfg.PersonGitHub, watchVersion(buildVersion())), 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote: %s (commit it to the main branch)\n", watchWorkflow)
	}
	token, err := askSecret("Paste the agent's token (from `claude setup-token`) or an Anthropic API key, or press Enter to skip: ")
	switch {
	case errors.Is(err, errNoTerminal) || (err == nil && strings.TrimSpace(token) == ""):
		fmt.Printf("secret: not set. Store one, once. In your own terminal:\n  claude setup-token\n  gh secret set %s --repo %s\n"+
			"or, with no terminal, make an Anthropic API key and add it as %s at https://github.com/%s/settings/secrets/actions/new\n",
			watchSecret, repo, watchAPIKeySecret, repo)
		return nil
	case err != nil:
		return err
	}
	token = strings.TrimSpace(token)
	name := secretFor(token)
	if err := setSecret(repo, name, token); err != nil {
		return err
	}
	fmt.Printf("secret: %s stored in %s\n", name, repo)
	return nil
}

// secretFor is the secret a pasted value belongs in: an API key's, or the
// subscription token's.
func secretFor(token string) string {
	if strings.HasPrefix(token, apiKeyPrefix) {
		return watchAPIKeySecret
	}
	return watchSecret
}

// buildVersion is the version this andon was built as: a release's, or
// the module version Go recorded ("" when it recorded none).
func buildVersion() string {
	if version != "dev" {
		return "v" + strings.TrimPrefix(version, "v")
	}
	if info := buildInfo(); info != nil {
		return info.Main.Version
	}
	return ""
}

// watchVersion is what the workflow installs: the version that wrote it,
// so the agent's andon reads the comment the way this one would, or main
// when this build has no version go install can fetch (a local build, or
// one with uncommitted changes).
func watchVersion(build string) string {
	if !strings.HasPrefix(build, "v") || strings.Contains(build, "+dirty") {
		return "main"
	}
	return build
}
