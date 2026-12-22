# Setting up andon

## What andon is

`andon` is a command-line tool. It runs software work the way a small
team would: a PM agent writes the spec, an architect plans, a developer
builds, a tester checks, a reviewer reviews and merges, and you (the person)
approve the spec. You can add other stops, such as approving each merge.

The tool is the referee. Each piece of work is an issue, and the tool only
lets an issue move to its next step when the evidence is there: a spec
before planning, tests that fail before the code exists, a passing test run
before review. If an agent skips a rule, the move is refused. Afterwards, an
audit re-checks every commit and every issue's record against the rules.

It works with any agent (Claude, Codex, Gemini, Antigravity) because the
rules live in your repo and in this tool, not in one agent's settings.

## What setup adds to your repo

Running `andon init` in a repo adds these files. You commit them like any
other file.

| File | What it is for |
|---|---|
| `andon.yaml` | Settings: the repo's name, the commands that must pass (the "gate"), which files are code and which are tests, the roles, and the workflow. Every key is explained in a comment. |
| andon/roles/ | Each role's instructions, one Markdown file per role. Edit them to change what a role is told. The defaults they start from are in [roles/](../roles/) in andon's own repo. |
| `AGENTS.md` | The first file every agent reads: where things are and the rules for every change. |
| `SPEC.md` | What the product must do. Each item gets an ID, and a test proves it. Starts empty. |
| `docs/knowledge/` | Lessons learned, one per file, in a checked format. |
| `docs/adr/` | Decisions, one per file, dated. |
| `docs/ops/` | How to run and operate the product. |
| `specs/` | One folder per feature in progress: its spec, plan and tasks. |
| `.specify/memory/constitution.md` | Principles every change must keep, each with the check that enforces it. Starts as a short template for you to fill in. |
| `.githooks/` | Git hooks that check every commit and push. `init` also points git at this folder. |

The tool itself is not added. You install it once per machine, like `git`.

## Decide these first

### 1. Is your product one repo, or several?

| If | Then | Because |
|---|---|---|
| One repo | Run setup in that repo. Done. | |
| Several repos (say, a library and an app that uses it) | Run setup in **every** repo, and also create one extra "hub" repo. | The tool checks the repo it is run in, so each repo needs its own files from the table above. The hub holds what belongs to no single repo: the issue tracker shared by all of them, the order they release in, and decisions that bind them all. |

Setup is one command per repo, so several repos cost minutes, not days.

### 2. Where do issues live?

The `tracker` setting in `andon.yaml` says. `andon init` proposes
`github:OWNER/REPO` when origin is on GitHub; `--tracker` changes it. Agents
use the same `andon issue` commands with any tracker. The details, with every
command, are in [docs/trackers.md](trackers.md).

| `tracker:` | Issues live | Choose it when | Consequence |
|---|---|---|---|
| left out | one JSON file per issue in `.git/andon/issues`, shared by every worktree of this clone | you work alone on one machine, or are trying andon out | nobody else sees the issues; nothing to set up |
| a folder, e.g. `/Users/me/work/my-app-issues` | one JSON file per issue, in that folder | several repos should share one tracker | keep the folder outside every repo |
| `github:OWNER/REPO` | GitHub issues in that repo | other people should see the work, or you want it in GitHub's UI | needs `gh` logged in; each change posts a record comment; anyone with write access *could* edit an issue by hand, and the audit reports it if they do |

Evidence files (test output, specs) go in `.git/andon/evidence`, or beside a
tracker folder you named. GitHub holds the evidence's hashes, not the files.
`ANDON_EVIDENCE` names another folder, such as a synced one another machine
can audit from. `ANDON_TRACKER` overrides the tracker for one shell.

- Put a tracker folder **outside** your repos, so issues are not mixed into
  code history. With several repos, use **one** tracker for all of them.
- Set the variables in your shell profile (or a `.envrc`), so every shell and
  every agent you start has them. Each agent's brief repeats them, too.

### 3. What must pass before work moves on?

This is the gate: a list of commands, all of which must succeed. Every build
step runs it, so it decides both how strict and how slow andon is.

- Include formatting, linting and the tests.
- For Go: `gofmt -l . | (! grep .)`, `go vet ./...`, `go fix -diff ./...`
  (the modernisation check) and `go test ./...`.
- Keep it under a few minutes. It runs on every build step.

### 4. New repo, or one that already exists?

- **New:** `andon check` and `andon audit` pass at once. The gate passes
  once there is code for it to test: for Go, `go vet` fails on a module that
  has no packages yet. The first feature fixes that.
- **Existing:** setup never overwrites your files and asks before changing
  any. History before setup is not judged. Expect some cleanup before
  `andon check` passes, more the more docs the repo has; step 3 of the
  existing-repo setup below lists what it usually finds.

## Install the tool (once per machine)

It is a single binary with no other dependencies. With Homebrew (macOS,
Linux):

```text
brew install dvhthomas/tap/andon
```

Or download the archive for your OS from
<https://github.com/dvhthomas/andon/releases> and put `andon` on your PATH, or
install it with Go:

```text
go install github.com/dvhthomas/andon/cmd/andon@latest
```

Up to v0.1.4 the command was called `adn`. A repo set up then has hooks that
call `adn`, and `ANDON_TRACKER` was required. To move it to v0.2.0, change
`adn` to `andon` in `.githooks/commit-msg` and `.githooks/pre-push`, add
`tracker: "github:OWNER/REPO"` (or a folder) to `andon.yaml` if you used one,
and commit those as the person.

Or build it from source:

```text
git clone https://github.com/dvhthomas/andon
cd andon
go build -o "$HOME/bin/andon" ./cmd/andon     # or any folder on your PATH
andon version                            # prints: andon dev
andon guide                              # prints the whole process
```

## Your part, as the person

You approve specs, and decide anything the rules send to you (an issue in
`needs-person`). Agents cannot make these moves. By default the reviewer
merges finished work on green; `approvals: [spec-review, merge-ready]` in
andon.yaml makes each merge yours too.

- `andon issue ready` lists open issues by whose turn it is; yours are
  under `person:`.
- You make a move with `andon issue move <N> <state> --as person`. It asks
  you to type the issue number, which an agent without your terminal cannot.
- Read `andon guide` once. Its table shows every move, who makes it, and
  what evidence it needs.

## First setup: a new repo

**1. Create the repo and set it up.**

```text
git init -b main my-app
cd my-app
go mod init example.com/my-app
andon init                          # shows the settings it works out, asks, writes them
git add -A
git commit -m "Adopt andon" -m "Role: person"
andon check                         # prints: check: ok
```

andon works only in a git repo, run from its top folder: its evidence is
commits and the trees a gate passed on. Outside a repo, every command but
`andon guide` and `andon version` says to run `git init` first.

`andon init` reads the repo and proposes each setting with where it came
from: the name is the folder's, the gate is `go vet ./...` and `go test ./...`
because of go.mod, and so on. Type yes to write them. To change one, give its
flag, such as `andon init --gate "make ci"`; `andon help init` lists them. A repo
it cannot read the settings from makes it stop and name the flag to give.

The second `-m` makes `Role: person` the last paragraph of the message. Every
commit needs a `Role:` line there, naming who made it; the commit hook
refuses one without it.

**2. File the first piece of work, on a branch of its own.**

```text
git worktree add ../my-app-1 -b issue-1               # a separate checkout for this issue
andon issue new --as person --type feature --branch issue-1 "The first thing it must do"
```

Each issue gets its own branch and its own checkout, so agents working on
different issues at the same time never touch each other's files. Nothing is
ever committed straight to `main`; it arrives there when you merge.

**3. Hand it to an agent.**

```text
andon issue brief 1
```

This prints everything the agent needs: its role (here, the PM), the checkout
and branch to work in, the issue, and the rules. Give that text to any agent.
When it finishes, run `andon issue ready` to see whose turn it is, and
`andon issue brief 1` again for the next agent.

## First setup: an existing repo

1. **Run `andon init`** in the repo. It proposes the settings, as above: on a
   repo with a Taskfile or Makefile, the gate is its check or test task, and
   docs folders of dated plans or reports are left out of the doc checks.
   Read what it shows before typing yes. Where you already have a file, init keeps yours and asks before changing it:
   - an `AGENTS.md`: may it add one line telling agents to run
     `andon issue brief <N>`? And a short section saying you decide and the
     agent runs every command, bringing you only decisions?
   - a CLAUDE.md or GEMINI.md: may it add `@AGENTS.md` as the first line?
     Those tools read their own file instead of `AGENTS.md`, so without this
     they never see andon's rules.

   Answer `y` to each, or pass `--yes` to accept them all. If your agent
   tool loads skills from a folder, add `--skill <that folder>` and init also
   writes a small `andon/SKILL.md` there that points the agent to andon.
2. **Connect your existing hooks**, if the repo already had git hooks in
   `.githooks/`. Init kept them, so add two lines: the commit-msg hook runs
   `andon hook commit-msg "$1"`, and the pre-push hook runs
   `andon verify`.
3. **Run `andon check` and fix what it reports.** Typical first-day
   findings:
   - a doc names a file that has moved or been deleted: fix the doc;
   - lessons kept somewhere else, or in another format: move them to
     `docs/knowledge/`, in the format shown in that folder's README;
   - decisions not named by date or with no `status`: rename them, and add
     the status, as `docs/adr/README.md` shows.
4. **Commit as the person.** Put `Role: person` on the last line of the
   commit message, as in the new-repo example. If anything comes after it,
   such as a blank line, git does not see it and the commit is refused.
5. **Leave `SPEC.md` mostly empty for now.** Add an item when work touches a
   behaviour; it arrives with the test that proves it.

## First setup: several repos

1. Install the tool once.
2. Set up each repo, new or existing, as above.
3. Create the hub repo and set it up the same way. In its `AGENTS.md`, list
   the repos that make up the product and the order they release in.
4. Give every repo the same `tracker:` (one GitHub repo, or one folder). Each issue records which
   repo it belongs to.

## Check that it worked

```text
git config core.hooksPath    # prints: .githooks
andon check                    # prints: check: ok
andon audit                    # prints: audit: ok
andon guide                    # what every agent will be told
```

