package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// command is one thing `andon` does, with everything an agent or a person
// needs to use it correctly. The table below is the only place commands are
// described: `andon help`, `andon <command> --help` and the guide are
// all printed from it, and run() dispatches from it, so a command cannot
// exist without its documentation.
type command struct {
	Name     string // as typed after `andon`, e.g. "issue move"
	Synopsis string // what follows the name, e.g. "N STATE --as ROLE [flags]"
	Group    string
	Summary  string // one line, for the command list
	About    string // what it does, when to use it, what it changes; paragraphs split by a blank line
	Args     []argDoc
	Flags    func(fs *flag.FlagSet) // declares the flags; nil when it takes none
	Env      []string               // environment variables it reads, from envDocs
	Examples []example
	Run      func(args []string) error
}

type argDoc struct{ Name, Doc string }

type example struct{ Cmd, Says string }

const (
	groupRepo   = "Setting up a repo"
	groupChecks = "Checking work"
	groupIssues = "Issues (kept where andon.yaml's tracker says)"
)

// envDocs describes every environment variable andon or its hooks
// read.
var envDocs = []argDoc{
	{"ANDON_TRACKER", "Overrides andon.yaml's `tracker` for this shell: where issues are kept. `github:OWNER/REPO` keeps them as GitHub Issues in that repository, through the `gh` command, which must be logged in; a folder path keeps each issue as a JSON file there (created if missing; keep it outside the repo). With neither set, issues are kept in .git/andon/issues, which every worktree of the clone shares and git never commits."},
	{"ANDON_EVIDENCE", "The folder evidence files are copied into, each named by the hash of its contents, so a changed or lost file is noticed. By default .git/andon/evidence, shared by every worktree of the clone, or evidence/ in a tracker folder you named. Set it to a shared folder to audit from another machine."},
	{"ANDON_ROLE", "The role an agent session works as, for `andon guard`: set it in the harness's environment for that session, e.g. ANDON_ROLE=tester, so guard also refuses files outside that role's lane. Never set it to person."},
	{"ANDON_ACT_FOR_PERSON", "Only for testing andon itself with no person present: the reason, at least three words, that an agent is making a person's move. The move is recorded as made on the person's behalf, with this reason. Never set it in real work; a person's move normally needs the person at a terminal."},
	{"ANDON_VERBOSE", "Set to 1 to have every command print, to stderr, what it does: where its settings came from, each process it starts (git, gh, the gate's commands) with its folder, time and outcome, and how long the command took. The same as giving -v or --verbose to any command. Normal output on stdout does not change, so it is safe in scripts and hooks."},
	{"ANDON_BIN", "Read by the git hooks in .githooks, not by andon itself: the path to the andon binary when it is not on PATH."},
}

// Every flag's help names its value in backquotes, e.g. "`ROLE`", which
// flag.UnquoteUsage turns into the placeholder shown after the flag.

type initOpts struct {
	name, main, tracker, skill string
	gate, red                  list
	yes                        bool
}

func (o *initOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.main, "main", "", "The `BRANCH` finished work merges into. By default origin's default branch, else a main or master branch that exists; never the branch a worktree has checked out. Rebase, the red check and merge readiness all compare against it.")
	fs.StringVar(&o.tracker, "tracker", "", "Where issues are kept, written to andon.yaml as `WHERE`: github:OWNER/REPO for that repository's GitHub Issues (gh must be logged in), a folder path for one JSON file per issue, or `local` for a folder in git's own directory (.git/andon/issues), shared by every worktree and never committed. By default github:OWNER/REPO when origin is on github.com, otherwise local.")
	fs.StringVar(&o.name, "name", "", "The repo's name, written to andon.yaml as `NAME`; by default the name of the repository origin points at, else the main checkout's folder (never a worktree's folder). Issues record it, so issues for different repos in one tracker can be told apart; use something short and stable, such as the repository's directory name.")
	fs.Var(&o.gate, "gate", "May be given more than once; replaces the gate init works out. One `COMMAND` the gate runs, through the shell, from the repo's root; the gate passes only if every command exits 0, run in the order given. Quote it, e.g. --gate 'go test ./...'. Typically formatting, lint and tests.")
	fs.Var(&o.red, "red", "May be given more than once; replaces the red command init works out. One `COMMAND` the red check runs to show the branch's tests fail without its code: the files the tester committed are laid over the code from before the change, and the commands must exit with a failure. Give it when the gate also lints or formats, e.g. --red 'go test ./...'; without it, the red check runs the gate.")
	fs.StringVar(&o.skill, "skill", "", "Also write andon's agent skill to `DIR`/andon/SKILL.md, for agent tools that load skills from a folder; give the folder your tool reads skills from (its documentation names it). The skill only sends the agent to AGENTS.md, `andon issue brief` and `andon guide`, so the rules stay in one place. Without it no skill is written; an existing SKILL.md there is never overwritten. The path is relative to the repo's top folder.")
	fs.BoolVar(&o.yes, "yes", false, "Accept the settings init works out, and make every offered change to files the repo already had (AGENTS.md, CLAUDE.md, GEMINI.md), without asking. Without it, init asks at the terminal; with no terminal it writes nothing. A change to an existing file you decline is printed so you can make it yourself.")
}

type baseOpts struct{ base string }

func (o *baseOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.base, "base", "", "The git `REV` (a commit, branch or tag) the branch is compared against. Default: the newest of where the branch left the main branch (its merge-base with the local main and with origin's copy, so a local main that was never pulled does not matter) and the commit the repo adopted andon at, when the branch contains it; on the main branch itself, the adoption commit.")
}

type gateOpts struct {
	out   string
	issue int
	as    string
}

func (o *gateOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.out, "out", "", "Also write the gate's evidence to `FILE`: on a pass, a short record naming the exact committed tree that passed; on a failure, the full output. This is the file `issue move --evidence` takes. Written whether the gate passes or fails.")
	fs.IntVar(&o.issue, "issue", 0, "Record this run as a gate pass on issue `N`, which must be in its build state (building, by default) and checked out on the current branch. Each pass counts toward the cap and must have fewer failures than the last. Needs --as and ANDON_TRACKER.")
	fs.StringVar(&o.as, "as", "", "With --issue: the `ROLE` recording the pass. Must be the role whose turn it is in the build state (developer, by default); any other role is refused. Ignored without --issue.")
}

type newOpts struct {
	as, typ, blocked, branch string
	parent                   int
}

func (o *newOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.as, "as", "", "Required. The `ROLE` filing the issue: one of the repo's roles (pm, architect, developer, tester, reviewer by default) or person. It is recorded as the issue's creator.")
	fs.StringVar(&o.typ, "type", "feature", "The issue's `TYPE`, which decides the state it starts in. Built-in types: feature (starts proposed), bug (starts reported) and task (handled like a feature). A repo's andon.yaml may define others under workflow.start.")
	fs.IntVar(&o.parent, "parent", 0, "The number `N` of an existing issue this one belongs to. A parent only groups issues: it blocks nothing, and finishing the parent does not finish this one.")
	fs.StringVar(&o.blocked, "blocked-by", "", "Issue numbers, comma-separated with no spaces, e.g. 4,7 (`N,M`), that must be done before this one can start. A blocked issue is left out of `issue ready` until every blocker is done.")
	fs.StringVar(&o.branch, "branch", "", "The git `BRANCH` the work happens on, if it already exists. Usually left out: the branch is recorded automatically when the issue moves into its build state from a branch other than main.")
}

type guardOpts struct {
	as   string
	json bool
}

func (o *guardOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.as, "as", "", "The agent `ROLE` making the change, one of the repo's roles; a path outside that role's lane is then refused too. Left out, ANDON_ROLE is used; with neither, only the person's own files are refused, for any agent.")
	fs.BoolVar(&o.json, "json", false, "Read the tool call from stdin as JSON, the way a harness hands it to a hook, instead of taking paths as arguments. Every file path field (file_path, path and the like) and every shell `command` field in it is checked, wherever it sits.")
}

type moveOpts struct {
	as, evidence, reason, spec, spinOff, said, comment string
	then                                               list
}

func (o *moveOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.as, "as", "", "Required. The `ROLE` making the move. It must be the role whose turn it is in the issue's current state, which `andon issue show N` prints after `next:`. A move as person needs the person at a terminal to confirm it, or their own words relayed with --said.")
	fs.StringVar(&o.evidence, "evidence", "", "A non-empty `FILE` handed over as proof, such as test output, a spec, or the --out file of `andon gate`. It is copied into the evidence store under its hash. A move takes one file: to hand over several, such as a video and its test output, put them in one archive (tar -czf proof.tgz video.mp4 out.txt). Andon checks only that the file is not empty, not what it holds. Give at most one of --evidence, --reason and --spec.")
	fs.StringVar(&o.reason, "reason", "", "A written reason (`TEXT`) of at least three words and at most 2000 characters, in quotes so the shell passes it as one argument, or - to read it from standard input (not both --reason - and --said -). Control characters other than line breaks and tabs, and characters that reorder text, are refused. It is for a move whose evidence is a reason: sending work back to specifying, pulling an issue to needs-person, or explaining a plan. Give at most one of --evidence, --reason and --spec.")
	fs.StringVar(&o.spec, "spec", "", "A spec item `ID`, such as B-LOGIN-02, that is in the repo's committed standing spec. Used by the pm to say which spec item a reproduced bug breaks. Run from inside the issue's repo. Give at most one of --evidence, --reason and --spec.")
	fs.StringVar(&o.said, "said", "", "Only with --as person, made by an agent: the person's own `WORDS`, exactly as they said them to you in this conversation, in quotes, e.g. --said \"yes, approve it\", or - to read them from standard input, which needs no shell quoting (printf '%s' \"$words\" | andon issue move 9 approved --as person --said -). At most 2000 characters; line breaks and tabs are kept, and any other control character, or one that reorders text, is refused. The move then needs no terminal; the words are recorded on the move and shown wherever it is shown, as relayed by an agent. Never put words in the person's mouth: ask them, and relay only their answer.")
	fs.StringVar(&o.comment, "comment", "", "Only with --as person, in a repo whose andon.yaml names person_github: the `COMMENT` on this issue that confirms the move, as its ID or its URL (https://github.com/OWNER/REPO/issues/N#issuecomment-ID). andon reads it from GitHub and accepts it only if the person named by person_github wrote it, on this issue, after the issue reached its current state, and its first line starts with /approve (to move it on) or /revise and a reason (to send it back; the reason becomes the move's). The move then needs no terminal; the comment's link is recorded on the move, marked as relayed when an app such as an agent's posted it.")
	fs.Var(&o.then, "then", "Only with --as person; may be given more than once. After the move to STATE, also move to this `STATE`, in order, with the same evidence and one confirmation for them all, e.g. --then done. Every move in the chain is checked before the person is asked; if any is not allowed, none is made.")
	fs.StringVar(&o.spinOff, "spin-off", "", "After the move, also file a new feature issue with this `TITLE`, for work found along the way that this issue should not grow to include. The new issue's parent is this one, and it starts where a new feature starts. One line of at most 200 characters, with no control characters.")
}

type findOpts struct{ next string }

func (o *findOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.next, "next", "", "Only issues waiting on this `ROLE`: one of the repo's roles (pm, architect, developer, tester, reviewer by default), or person for those waiting on the person. Default: every open issue.")
}

type briefOpts struct{ dir string }

func (o *briefOpts) define(fs *flag.FlagSet) {
	fs.StringVar(&o.dir, "dir", "", "The checkout `DIR` the agent will work in, printed in the brief and used to read the repo's role instructions. Default: the worktree where the issue's branch is checked out, else the checkout this command runs in when it belongs to the issue's repo (so a brief asked from a worktree sends the agent there), else the repo's main checkout.")
}

func commands() []command {
	return []command{
		{
			Name: "init", Group: groupRepo,
			Synopsis: "[--name NAME] [--gate COMMAND] [--red COMMAND] [--yes]",
			Summary:  "set a repo up for andon; never overwrites a file",
			About: "Run once by the person, from the root of a git repo, new or existing. It writes andon.yaml (the repo's settings, with the built-in roles and workflow spelled out and every key explained), each role's instructions in andon/roles/, AGENTS.md, SPEC.md, the docs folders, and the git hooks in .githooks, and points git at those hooks (core.hooksPath).\n\n" +
				"With no flags, init works the settings out from the repo and shows each with where it came from, then asks before writing: the name is the repo's folder; the gate is the Taskfile's check or test task, the Makefile's check or test target, or the language's own tests (go.mod, package.json, Cargo.toml); the red command is the test task or target beside a check gate; and a docs folder whose every file is dated (plans, reports) is ignored. A flag replaces that one setting. If the repo shows no gate, init stops and asks for --gate.\n\n" +
				"A file that already exists is never overwritten; it is listed as kept. In a repo with commits, andon adopts the current commit: earlier history is not judged. The main branch work merges into is origin's default branch, else a main or master branch that exists (see --main); never a worktree's branch. If AGENTS.md, CLAUDE.md or GEMINI.md already exist, init offers the one change each needs so agents find andon, and asks first unless --yes is given.",
			Flags: func(fs *flag.FlagSet) { (&initOpts{}).define(fs) },
			Examples: []example{
				{"andon init", "show the settings worked out from the repo, and write them after a yes"},
				{"andon init --gate 'make ci'", "the same, but with this gate instead of the one found"},
				{"andon init --name shop --gate 'go vet ./...' --gate 'go test ./...' --red 'go test ./...'", "give every setting; nothing is worked out or asked"},
				{"andon init --yes", "accept the settings worked out, and the offered edits to existing files, without asking"},
			},
			Run: cmdInit,
		},
		{
			Name: "roles diff", Group: groupRepo,
			Summary: "how this repo's role instructions differ from the built-in ones",
			About: "For each role file built into this version of andon (the shared instructions and the five roles), says whether the repo's copy is the same, missing, or different, and prints the difference (- built-in, + this repo). Roles the repo added are listed too. The built-in files are in roles/ at the top of andon's own repo, github.com/dvhthomas/andon.\n\n" +
				"It changes nothing. Use it after upgrading andon, to see whether the built-in instructions changed in a way worth copying into your own files.",
			Examples: []example{{"andon roles diff", "compare andon/roles/*.md with the built-in instructions"}},
			Run:      cmdRoles,
		},
		{
			Name: "guide", Group: groupRepo,
			Summary: "print the whole process, for agents and people",
			About: "Prints the guide: what andon is, the words it uses, the workflow as a diagram and as a table of every move with its evidence and guards, what each role may change, how to change roles and the workflow, and every command.\n\n" +
				"Run inside a repo, it describes that repo's own roles and workflow from its andon.yaml; elsewhere, the built-in ones. Start here if you are new.",
			Examples: []example{{"andon guide > guide.md", "save the guide as Markdown to read"}},
			Run:      func([]string) error { return cmdGuide() },
		},
		{
			Name: "watch", Group: groupRepo,
			Summary: "once: start an agent when the person approves on a GitHub issue",
			About: "Sets up, once, what starts an agent as soon as the person comments /approve or /revise on a GitHub issue. It writes " + "`" + watchWorkflow + "`" + ", a GitHub Actions workflow that runs only on a new comment by andon.yaml's person_github starting with one of those, and has the agent run `andon issue brief N` (which records the comment as the person's move) and carry on role after role. Then it asks for the agent's token (from `claude setup-token`) and stores it as the repository secret " + watchSecret + " with `gh secret set`; with no terminal, or nothing pasted, it prints that command for the person to run.\n\n" +
				"Needs tracker: github:OWNER/REPO and person_github in andon.yaml. An existing workflow file is never overwritten. It is optional: without it, the next agent that runs andon on the issue picks the comment up.",
			Examples: []example{{"andon watch", "write the workflow and store the agent's token"}},
			Run:      cmdWatch,
		},
		{
			Name: "version", Group: groupRepo,
			Summary:  "the version this binary was released as",
			About:    "Prints the release version and the commit it was built from. Use it to say which andon you ran when reporting a problem, or to check an upgrade took. A binary built with `go install` prints the module version it was installed at; one built with `go build` in a checkout prints `dev` with the commit, marked modified if the checkout had uncommitted changes. `andon --version` and `andon -v` do the same. The guide names this version too.",
			Examples: []example{{"andon version", "e.g. andon 0.4.0 (a1b2c3d)"}},
			Run:      func([]string) error { return cmdVersion() },
		},
		{
			Name: "check", Group: groupChecks,
			Summary: "the repo's description of itself is still true",
			About: "Checks, without running any code, that what the repo says about itself holds: AGENTS.md exists and is within its size cap (agents_cap_bytes in andon.yaml), every nested AGENTS.md is listed in the root one, every repo path written in `code` in the docs exists (a path under one of the repo's top-level folders, one starting ./ or ../, or a bare file name found anywhere; import paths and the like are not paths), knowledge notes and decisions are well formed, and every spec item a test cites is in the spec.\n\n" +
				"Prints each problem with its rule and place, and exits non-zero if there are any. The gate runs it too, so a doc that names a missing file fails the build like a failing test.",
			Examples: []example{{"andon check", "e.g. references: docs/ops/run.md:4: `scripts/deploy.sh` does not exist"}},
			Run:      func([]string) error { return cmdCheck() },
		},
		{
			Name: "proof", Group: groupChecks,
			Synopsis: "[--issue N]",
			Summary:  "prove each spec item this branch adds: fails before, passes after",
			About: "For each standing spec item the branch adds or changes, runs only the tests that cite it, with the commands andon.yaml's prove gives for those files, twice: where the branch left main with the branch's tests laid over it (they must fail, naming one of the item's test files) and at the branch's last commit (they must pass). Prints a table of item, tests, before and after, then each item's text and output, and exits non-zero unless every item is proven.\n\n" +
				"With --issue it also adds the item a bug was cited to, and compares the items with the spec the person approved: an item changed or added since, or one approved and missing, is not proven. The move to merge-ready runs the same proof (check proven), records it and posts the table on the issue. It changes nothing.",
			Flags: func(fs *flag.FlagSet) { (&proofOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon proof", "the table for this branch"},
				{"andon proof --issue 12", "the same, checked against the spec the person approved for #12"},
			},
			Run: cmdProof,
		},
		{
			Name: "escapes", Group: groupChecks,
			Synopsis: "[--since PERIOD] [--window DURATION]",
			Summary:  "count changes that rewrote code merged shortly before them",
			About:    "Looks at each change on the main branch in the period and blames the lines it removed or rewrote. A change that rewrote lines another change merged less than --window before it is listed, with both changes and the files: most often a fix for work that was not done when it merged. Prints the share of changes that did so. It reads git only and changes nothing; run it over time to see whether quality is holding.",
			Flags:    func(fs *flag.FlagSet) { (&escapesOpts{}).define(fs) },
			Examples: []example{{"andon escapes", "the last 14 days, with a 48 hour window"}, {"andon escapes --since 30d --window 72h", "a longer look"}},
			Run:      cmdEscapes,
		},
		{
			Name: "fails-first", Group: groupChecks,
			Synopsis: "--code GLOB... [--base REF] [--prove GLOB=COMMAND...]",
			Summary:  "refuse a pull request whose code change has no test that fails without it",
			About:    "For CI on any pull request, with or without an andon issue. Code files are the changed files matching a --code glob that no test rule matches; tests are the changed files a prove: rule matches (andon.yaml's, or --prove, which needs no andon.yaml). If code changed, the pull request must change a test; laid over the merge base its tests must fail, and at the head they must pass. A line `No failing test needed: <why>` in the PR_BODY environment variable lets a refactor or version bump through, in plain sight. With --pr, only the person can: a comment `/skip fails-first <why>` they typed on the pull request after the latest push, and the body line is ignored.",
			Flags:    func(fs *flag.FlagSet) { (&failsFirstOpts{}).define(fs) },
			Examples: []example{{"PR_BODY=\"$BODY\" andon fails-first --base origin/main --code 'internal/**' --code 'cmd/**'", "uses andon.yaml's prove: rules"}, {"andon fails-first --code '**/*.go' --prove '**/*_test.go=go test {dirs}'", "no andon.yaml needed"}},
			Run:      cmdFailsFirst,
		},
		{
			Name: "pr-check", Group: groupChecks,
			Synopsis: "--pr N [--repo OWNER/REPO] [--person LOGIN] [--status]",
			Summary:  "refuse a pull request that changes the factory's rules without the person's approval",
			About:    "For CI, run from the base branch's copy of the workflow (workflow_run or issue_comment; GitHub blocks pull_request_target in public repos) so a pull request cannot change the check that judges it. It reads only what GitHub records, never the pull request's code. A pull request that changes andon's settings, andon/**, .githooks/**, .github/workflows/** or .claude/settings.json needs a comment from the person whose first line is /approve, typed on GitHub (not posted through an app) after the head was pushed. --status sets the commit status `andon` on the head, so a ruleset on main can require it, including when a comment started the run.",
			Flags:    func(fs *flag.FlagSet) { (&prCheckOpts{}).define(fs) },
			Examples: []example{{"andon pr-check --pr \"$PR\" --status", "in a workflow_run workflow, with andon.yaml"}, {"andon pr-check --pr 40 --repo acme/app --person octocat", "no andon.yaml needed"}},
			Run:      cmdPRCheck,
		},
		{
			Name: "rework", Group: groupChecks,
			Synopsis: "--pr N [--repo OWNER/REPO] [--person LOGIN]",
			Summary:  "send a pull request with a failed check back to an agent, or stop it for the person",
			About:    "Run by the watch workflow when a workflow run started by a pull request fails. With no failed check on the head it does nothing. Otherwise it comments which checks failed and prints the instructions for the agent that fixes them; after three tries it comments once to the person that the work has stopped, and exits with status 3 so no agent starts.",
			Flags:    func(fs *flag.FlagSet) { (&prTarget{}).define(fs) },
			Examples: []example{{"andon rework --pr \"$PR\"", "in andon-watch.yml's rework job, which andon watch writes"}},
			Run:      cmdRework,
		},
		{
			Name: "spec", Group: groupChecks,
			Summary:  "which spec items are proven, and by which tests",
			About:    "Lists every item in the standing spec (SPEC.md by default) as proven, with the test files that cite it in a `spec: <ID>` comment, or UNPROVEN. Reads the files in the working tree, including ones not yet committed. It reports; it does not fail on unproven items.",
			Examples: []example{{"andon spec", "e.g. proven    B-LOGIN-01   internal/auth/login_test.go"}},
			Run:      func([]string) error { return cmdSpec() },
		},
		{
			Name: "branch", Group: groupChecks,
			Synopsis: "[--base REV]",
			Summary:  "the current branch keeps the rules: lanes, proven spec items, the learned line",
			About: "Checks every commit on the current branch since --base: each names a known role in its `Role:` line and changes only files that role may change; spec items proven before the branch are still proven; and a branch that changes code has a `Learned:` line naming what it recorded for next time: a note, decision or runbook, or a spec item it wrote and a test proves (or `Learned: none` with a reason).\n\n" +
				"Prints each problem and exits non-zero if there are any. The reviewer's move to merge-ready runs it.",
			Flags:    func(fs *flag.FlagSet) { (&baseOpts{}).define(fs) },
			Examples: []example{{"andon branch", "check the branch against where it left main"}, {"andon branch --base v1.2.0", "check every commit since the tag v1.2.0"}},
			Run:      cmdBranch,
		},
		{
			Name: "gate", Group: groupChecks,
			Synopsis: "[--out FILE] [--issue N --as ROLE]",
			Summary:  "run the repo's gate once per committed tree; with --issue, record a gate pass",
			About: "Runs `andon check`, a scan for passwords and keys, then each gate command in andon.yaml, on the committed code. Uncommitted changes are refused: commit first, so the result belongs to one exact version. A tree that already passed is not run again; the earlier pass is reused.\n\n" +
				"Exits non-zero if anything fails, printing the output. With --issue it also records the run as a gate pass on that issue, which the move out of the build state needs.",
			Flags: func(fs *flag.FlagSet) { (&gateOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon gate", "run the gate on the committed code"},
				{"andon gate --issue 12 --as developer --out /tmp/gate-12.txt", "record a gate pass on #12, keeping the evidence for `issue move`"},
			},
			Run: cmdGate,
		},
		{
			Name: "verify", Group: groupChecks,
			Synopsis: "[--base REV]",
			Summary:  "check + branch + audit, then the gate if those pass; what pre-push runs",
			About:    "Runs `andon check`, `andon branch`, `andon audit` and, if check and branch passed, `andon gate`, and reports every failure together. The pre-push hook runs it, so a push that breaks a rule is refused before it leaves the machine.",
			Flags:    func(fs *flag.FlagSet) { (&baseOpts{}).define(fs) },
			Env:      []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{{"andon verify", "everything, before pushing"}},
			Run:      cmdVerify,
		},
		{
			Name: "audit", Group: groupChecks,
			Summary: "recheck every commit since adoption, and every issue's history and evidence",
			About: "Rechecks every commit since the repo adopted andon against the commit rules (a role, files in its lane, no passwords or keys), which catches a commit made with the hook skipped. It also replays every issue's history through its workflow and checks each evidence file still matches its hash, and, for GitHub, that no record was edited.\n\n" +
				"Prints each finding and exits non-zero if there are any. An issue with a finding can only be moved by the person.",
			Env:      []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{{"andon audit", "every commit since adoption, and every issue in the tracker"}},
			Run:      func([]string) error { return cmdAudit() },
		},
		{
			Name: "context", Group: groupChecks,
			Synopsis: "PATH...",
			Summary:  "what to read before changing PATH",
			About:    "Lists what an agent should read before changing the given files, and why: the root AGENTS.md, any nested AGENTS.md in the folders above them, and the knowledge notes whose applies_to patterns match them. Everything else can stay unread.",
			Args:     []argDoc{{"PATH", "One or more files or folders, relative to the repo's root, that you are about to change."}},
			Examples: []example{{"andon context internal/auth/login.go", "e.g. docs/knowledge/session-cookies.md  applies_to internal/auth/**"}},
			Run:      cmdContext,
		},
		{
			Name: "rebase", Group: groupChecks,
			Summary: "move the branch onto the latest main when git needs no decisions",
			About: "Rebases the current branch onto the main branch, for when the reviewer's move needs the branch to include the latest main. If git reports any conflict, the rebase is undone and the branch left exactly as it was: resolving a conflict is a decision, so it goes back to whoever owns the work.\n\n" +
				"Refused on the main branch itself. Run the gate again afterwards: the code is now a new version.",
			Examples: []example{{"andon rebase", "then: andon gate --issue 12 --as developer --out /tmp/gate-12.txt"}},
			Run:      func([]string) error { return cmdRebase() },
		},
		{
			Name: "hook commit-msg", Group: groupChecks,
			Synopsis: "FILE",
			Summary:  "the commit check, run by .githooks/commit-msg",
			About:    "Refuses a commit whose message has no `Role:` line in its last paragraph naming a known role, that changes a file outside that role's lane, or that adds anything that looks like a password or key. A `Role: person` commit that changes andon's settings (andon.yaml, andon/**, .githooks/**) also needs the person to confirm it in a dialog or at a terminal, whatever person_confirm says; the hook then adds a `Person-Confirmed:` line, which the audit looks for. Git runs it on every commit through the hook init installs; you do not normally run it yourself.",
			Args:     []argDoc{{"FILE", "The file holding the commit message, as git passes it to the commit-msg hook."}},
			Env:      []string{"ANDON_BIN"},
			Examples: []example{{"andon hook commit-msg .git/COMMIT_EDITMSG", "check a message against the staged files"}},
			Run:      cmdHook,
		},
		{
			Name: "evidence share", Group: groupChecks,
			Summary:  "send this machine's evidence files to the tracker's shared copy",
			About:    "With a GitHub tracker, andon shares each evidence file it stores, so any clone or machine can read it. Files this machine stored before that are only in its own folder; this sends every one of them, skipping those already shared. Without a GitHub tracker, or with ANDON_EVIDENCE set, there is no shared copy and it says so.",
			Examples: []example{{"andon evidence share", "after upgrading, on each machine that recorded evidence"}},
			Run:      cmdEvidenceShare,
		},
		{
			Name: "hook red-commit", Group: groupChecks,
			Summary:  "say whether a pre-commit hook may let this commit's tests fail",
			About:    "Exits 0 when the staged change would be the branch's red commit: on a branch other than main, the first commit since it left main that changes code. The red check takes that commit as the failing tests on their own, so a pre-commit hook that runs the tests can skip them for it, and only it: `andon hook red-commit || <your test command>`. The red check proves later that those tests fail without the code, and every later commit runs them. Exits 1, saying why, for any other commit.",
			Examples: []example{{"andon hook red-commit || task test", "in a pre-commit hook or the task it runs"}},
			Run:      cmdRedCommit,
		},
		{
			Name: "guard", Group: groupChecks,
			Synopsis: "[--as ROLE] [--json] [PATH...]",
			Summary:  "check an agent's edit before it happens, for a harness hook",
			About: "Checks, before an agent's tool call runs, that it does not change the person's own files (andon.yaml, andon.json, andon/** and .githooks/**), does not write outside the agent's lane when its role is known, and does not commit or push without the repo's git hooks. It exits 0 when the call may go ahead, and 2 with the reason on stderr when it must not, the code most agent harnesses read as \"block this tool call\".\n\n" +
				"Wire it into your agent harness as a hook that runs before every file edit and shell command, as `andon guard --json`; the guide's section on keeping agents out of the person's files shows how. Outside a git repo, or in a repo with no andon.yaml, it allows everything. It cannot see what a shell command writes; the commit hook catches that at commit time.\n\n" +
				"For the person's own move, a shell command `andon issue move N STATE --as person`, guard answers the harness with `ask` when the harness's permission_mode shows the person each command first (default, acceptEdits or plan): the harness shows the person that exact command, and if they allow it, andon makes the move with no dialog or terminal and records that they confirmed it in the prompt. In any other mode, or with none given, guard refuses the move, so the person makes it another way.",
			Args:  []argDoc{{"PATH", "A file the agent is about to write, relative to the current directory or absolute. Give several to check them all; leave them out with --json."}},
			Flags: func(fs *flag.FlagSet) { (&guardOpts{}).define(fs) },
			Env:   []string{"ANDON_ROLE"},
			Examples: []example{
				{"andon guard andon.yaml", "refused: the person's own file"},
				{"andon guard --as tester src/app.go", "refused: outside the tester's lane"},
				{"andon guard --json", "the harness pipes the tool call in"},
				{"andon guard --json < call.json", "a person move in a prompting mode: answers the harness with ask"},
			},
			Run: cmdGuard,
		},
		{
			Name: "issue new", Group: groupIssues,
			Synopsis: "--as ROLE [--type TYPE] [--parent N] [--blocked-by N,M] [--branch BRANCH] TITLE",
			Summary:  "file an issue",
			About: "Files a new issue in the tracker and prints it with its number. It starts in the state its type starts in, and keeps a copy of the repo's current workflow: later changes to andon.yaml do not affect it. Run it inside the repo the issue is for.\n\n" +
				"Every flag must come before the title. If an open issue has a similar title, a warning names it, so the same work is not filed twice.",
			Args:  []argDoc{{"TITLE", "What the issue is about, in a few words; the rest of the command line after the flags. Quote it or not; the words are joined with spaces. One line of at most 200 characters; control characters, and characters that reorder text, are refused."}},
			Flags: func(fs *flag.FlagSet) { (&newOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon issue new --as pm --type feature Export a document as PDF", "a feature, starting in proposed"},
				{"andon issue new --as tester --type bug --blocked-by 4 Totals ignore discounts", "a bug that waits for #4"},
			},
			Run: withStore(issueNew),
		},
		{
			Name: "issue move", Group: groupIssues,
			Synopsis: "N STATE --as ROLE [--evidence FILE | --reason TEXT | --spec ID] [--said WORDS | --comment COMMENT] [--then STATE] [--spin-off TITLE]",
			Summary:  "move an issue to another state, handing over the evidence that move needs",
			About: "Moves issue N from its current state to STATE. The move must be one the issue's workflow allows, made by the role whose turn it is, with the evidence that move needs; `andon guide` lists every move. Before an agent's move andon rechecks the issue's whole history; before some moves it also runs checks such as the red check. A refused move changes nothing and says why.\n\n" +
				"Moving work backwards (rework) is capped per issue; past the cap the issue goes to needs-person. The person can move any issue to needs-person, and out of it to any state, with a reason.",
			Args: []argDoc{
				{"N", "The issue's number, e.g. 12. A leading # is accepted, so #12 works too."},
				{"STATE", "The state to move to, e.g. verifying. `andon issue show N` prints the current state and whose turn it is; `andon guide` lists the moves out of each state."},
			},
			Flags: func(fs *flag.FlagSet) { (&moveOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE", "ANDON_ACT_FOR_PERSON"},
			Examples: []example{
				{"andon issue move 12 verifying --as developer --evidence /tmp/gate-12.txt", "hand the built code to the tester, with a gate pass"},
				{"andon issue move 12 specifying --as tester --reason \"the spec does not say what happens offline\"", "send it back: the spec is wrong"},
				{"andon issue move 15 approved --as pm --spec B-TOTALS-03", "the reproduced bug breaks spec item B-TOTALS-03"},
				{"andon issue move 9 approved --as person --said \"yes, approve it\"", "the person approved the spec in chat; the agent relays their words"},
				{"andon issue move 9 approved --as person --comment 2468013579", "the person commented /approve on the GitHub issue (andon.yaml names person_github)"},
			},
			Run: withStore(issueMove),
		},
		{
			Name: "issue answer", Group: groupIssues,
			Synopsis: "N --question TEXT [--point POINT] [--said WORDS | --comment COMMENT]",
			Summary:  "record the person's answer to a question about the spec",
			About: "Records, on issue N, the person's answer to one question the pm asked while writing the spec: the question, their own words, how they came, and the challenger point it settles if any. The spec cannot go to the person for review until it quotes enough recorded answers (andon.yaml's min_questions, 3 by default) and every point a challenger marked (ask) has one.\n\n" +
				"The words come from the person: relayed from your conversation with --said (needs person_confirm: agent), or read from their comment on the GitHub issue with --comment (needs person_github). Ask one question at a time, propose an answer they can accept or correct, and record only what they said.",
			Args:  []argDoc{{"N", "The issue's number, e.g. 12. A leading # is accepted, so #12 works too."}},
			Flags: func(fs *flag.FlagSet) { (&answerOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon issue answer 12 --question \"Round per line or per total?\" --said \"per line, like the receipt\"", "the person's answer from your chat, in their words"},
				{"andon issue answer 12 --question \"What does a negative price do?\" --point tester-1 --comment 2468013579", "their comment on the issue answers a point the tester raised"},
			},
			Run: withStore(issueAnswer),
		},
		{
			Name: "issue brief", Group: groupIssues,
			Synopsis: "N [--dir DIR]",
			Summary:  "the instructions for whoever acts next on issue N",
			About: "Prints everything the agent whose turn it is needs, and nothing else: which role it is playing, where to work and on which branch, how to set up its shell, the issue and its history, then the shared instructions and that role's own instructions, read from the repo's andon/roles files.\n\n" +
				"Give it to an agent at the start of its work. Refused when the next step is the person's.",
			Args:  []argDoc{{"N", "The issue's number, e.g. 12. A leading # is accepted, so #12 works too."}},
			Flags: func(fs *flag.FlagSet) { (&briefOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon issue brief 12", "the brief for #12's next step"},
				{"andon issue brief 12 --dir ../shop-issue-12", "the same, for an agent working in another checkout"},
			},
			Run: withStore(issueBrief),
		},
		{
			Name: "issue show", Group: groupIssues,
			Synopsis: "N",
			Summary:  "one issue with its full history",
			About:    "Prints the issue, whose turn it is next, its branch and parent, every move in its history with who made it and the evidence's hash, and how many times each kind of rework has been used.",
			Args:     []argDoc{{"N", "The issue's number, e.g. 12. A leading # is accepted, so #12 works too."}},
			Env:      []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{{"andon issue show 12", "#12, in full"}},
			Run:      withStore(issueShow),
		},
		{
			Name: "issue list", Group: groupIssues,
			Summary:  "every issue, one line each",
			About:    "Prints every issue in the tracker, one line each, done ones included: its number, state, title, type, repo and whose turn it is next. Use `issue ready` to see only what can be worked on now.",
			Env:      []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{{"andon issue list", "everything in the tracker"}},
			Run:      withStore(issueList),
		},
		{
			Name: "issue find", Group: groupIssues,
			Synopsis: "[--next ROLE] [WORDS...]",
			Summary:  "the open issues a person means, from their own words",
			About: "Lists the open issues whose titles share words with WORDS, best match first, one line each with its state and whose turn it is. With no WORDS it lists every open issue (or every one waiting on --next). Words of under three letters and common words such as \"the\" are ignored.\n\n" +
				"Use it when the person asks for something in plain words, such as \"make a plan for the PDF export\": turn what they ask into the role whose step it is (spec: pm, plan: architect, build: developer, test or reproduce: tester, review or merge: reviewer, approve: person), and find the issue. One match: say which and go on. Several: ask the person, proposing one. None: propose filing one with `andon issue new`.",
			Args:  []argDoc{{"WORDS", "What the person said, or its key words, unquoted or quoted, e.g. pdf export."}},
			Flags: func(fs *flag.FlagSet) { (&findOpts{}).define(fs) },
			Env:   []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{
				{"andon issue find --next architect pdf export", "the PDF export issue waiting for a plan"},
				{"andon issue find --next person", "everything waiting on the person"},
			},
			Run: withStore(issueFind),
		},
		{
			Name: "issue ready", Group: groupIssues,
			Summary:  "the issues someone can act on now, grouped by whose turn it is",
			About:    "Lists the open issues that are not blocked by an unfinished issue, grouped by the role whose turn it is. Use it to pick the next piece of work.",
			Env:      []string{"ANDON_TRACKER", "ANDON_EVIDENCE"},
			Examples: []example{{"andon issue ready", "e.g. developer: #12 [building] Export a document as PDF"}},
			Run:      withStore(issueReady),
		},
	}
}

// find returns the command named by the start of args, and the rest.
func find(args []string) (command, []string, bool) {
	for _, c := range commands() {
		words := strings.Fields(c.Name)
		if len(args) >= len(words) && slices.Equal(args[:len(words)], words) {
			return c, args[len(words):], true
		}
	}
	return command{}, args, false
}

func wantsHelp(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == "-h" || a == "--help" || a == "-help" })
}

// parseFlags parses a command's flags. On a mistake it points at --help.
func parseFlags(name string, define func(*flag.FlagSet), args []string) (*flag.FlagSet, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the error is returned, with a pointer to --help
	define(fs)
	if err := fs.Parse(args); err != nil {
		return fs, usageErr(fmt.Sprintf("`andon %s --help` shows every flag, with examples", name), "%v", err)
	}
	return fs, onlyOnce(fs, name, args)
}

// onlyOnce refuses a flag that takes one value but was given more than
// once: flag keeps the last value silently, so the earlier one would be
// lost without a word.
func onlyOnce(fs *flag.FlagSet, name string, args []string) error {
	seen := map[string]bool{}
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		key, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f := fs.Lookup(key)
		if f == nil {
			continue
		}
		if _, many := f.Value.(*list); many {
			continue
		}
		if seen[key] {
			return callErr(name, "--%s was given more than once; it takes one value, and the earlier one would be lost", key)
		}
		seen[key] = true
	}
	return nil
}

// helpWidth is the column help text wraps at.
const helpWidth = 78

func wrap(w *strings.Builder, text, indent string) {
	for i, para := range strings.Split(text, "\n\n") {
		if i > 0 {
			fmt.Fprintln(w)
		}
		line := indent
		for word := range strings.FieldsSeq(para) {
			if len(line) > len(indent) && len(line)+1+len(word) > helpWidth {
				fmt.Fprintln(w, line)
				line = indent
			}
			if len(line) > len(indent) {
				line += " "
			}
			line += word
		}
		fmt.Fprintln(w, line)
	}
}

func envDoc(name string) string {
	for _, e := range envDocs {
		if e.Name == name {
			return e.Doc
		}
	}
	return ""
}

// printHelp writes one command's full help.
func printHelp(w io.Writer, c command) error {
	_, err := io.WriteString(w, helpText(c))
	return err
}

// helpText is one command's full help.
func helpText(c command) string {
	var b strings.Builder
	w := &b
	fmt.Fprintf(w, "andon %s %s\n\n", c.Name, c.Synopsis)
	wrap(w, strings.ToUpper(c.Summary[:1])+c.Summary[1:]+".", "")
	fmt.Fprintln(w)
	wrap(w, c.About, "")
	if len(c.Args) > 0 {
		fmt.Fprintln(w, "\nArguments:")
		for _, a := range c.Args {
			fmt.Fprintf(w, "  %s\n", a.Name)
			wrap(w, a.Doc, "      ")
		}
	}
	if c.Flags != nil {
		fmt.Fprintln(w, "\nFlags:")
		fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
		c.Flags(fs)
		fs.VisitAll(func(f *flag.Flag) {
			value, usage := flag.UnquoteUsage(f)
			if _, isBool := f.Value.(interface{ IsBoolFlag() bool }); isBool {
				value = ""
			}
			fmt.Fprintf(w, "  --%s %s\n", f.Name, value)
			if f.DefValue != "" && f.DefValue != "0" && f.DefValue != "false" {
				usage += " Default: " + f.DefValue + "."
			}
			wrap(w, usage, "      ")
		})
	}
	if len(c.Env) > 0 {
		fmt.Fprintln(w, "\nEnvironment:")
		for _, e := range c.Env {
			fmt.Fprintf(w, "  %s\n", e)
			wrap(w, envDoc(e), "      ")
		}
	}
	fmt.Fprintln(w, "\nExamples:")
	for _, e := range c.Examples {
		fmt.Fprintf(w, "  %s\n", e.Cmd)
		wrap(w, e.Says, "      ")
	}
	return b.String()
}

// usageText is the command list: what `andon` and `andon help` print.
func usageText() string {
	var b strings.Builder
	b.WriteString("andon: rules and checks for building software with AI agents\n\n")
	b.WriteString("Start with `andon guide`: the whole process, for agents and people.\n")
	b.WriteString("Every command explains itself: `andon COMMAND --help`, or `andon help COMMAND`.\n")
	for _, g := range []string{groupRepo, groupChecks, groupIssues} {
		fmt.Fprintf(&b, "\n%s:\n", g)
		for _, c := range commands() {
			if c.Group == g {
				fmt.Fprintf(&b, "  %-18s %s\n", c.Name, c.Summary)
			}
		}
	}
	b.WriteString("\nAny command:\n")
	fmt.Fprintf(&b, "  %-18s %s\n", "-h, --help", "that command's purpose, flags, arguments and examples")
	fmt.Fprintf(&b, "  %-18s %s\n", "-v, --verbose", "also print to stderr each process run, with its time and outcome")
	b.WriteString("\nExit status:\n")
	for _, s := range []struct {
		code  int
		means string
	}{
		{exitOK, "done; every check passed"},
		{exitFailed, "a check found problems, or something andon ran failed: fix the work"},
		{exitRefused, "guard refused a write (agent hooks read 2 as blocked)"},
		{exitUsage, "the call was wrong (command, flag, argument, folder or variable): fix the command line; the hint says how"},
	} {
		fmt.Fprintf(&b, "  %-3d %s\n", s.code, s.means)
	}
	b.WriteString("\nEnvironment:\n")
	for _, e := range envDocs {
		fmt.Fprintf(&b, "  %s\n", e.Name)
		wrap(&b, e.Doc, "      ")
	}
	return b.String()
}

// reference is every command's full help, for the guide.
func reference() string {
	var b strings.Builder
	for i, c := range commands() {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(helpText(c))
	}
	return b.String()
}

func cmdHelp(w io.Writer, args []string) error {
	if len(args) == 0 {
		_, err := io.WriteString(w, usageText())
		return err
	}
	c, rest, ok := find(args)
	if !ok || len(rest) > 0 {
		return noCommand(args)
	}
	return printHelp(w, c)
}
