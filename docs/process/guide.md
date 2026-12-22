# Andon: how work gets done here

`andon guide` prints this page. It is written for two readers: the person
who runs the project, and the AI coding agents (tools such as Claude Code,
Codex or Antigravity) that do the work. The tables of rules are filled in
from the `andon` program itself, so they always match the version you are
running. This copy was printed by andon {{version}}.

## What andon is

Andon is a set of rules for building software with AI agents, plus a
command-line program, `andon`, that enforces them. Work is split into small
pieces, and each piece goes through fixed steps: written up, specified,
planned, built, tested, reviewed, merged. An agent does each step while
playing one job, such as tester or reviewer. An agent cannot skip a step, do
another job's step, or finish a step without handing over evidence (proof,
such as test output). The program checks the evidence. A person makes the
decisions that matter: approving what gets built, and merging it.

The name comes from the andon cord on a factory line: anyone who sees a
problem pulls it, the line stops, and a person comes to decide. Here an
agent that cannot go on stops the work the same way and hands it to the
person.

Below, `andon <command>` means running one of the program's commands; the
full list is at the end of this page.

## The words this guide uses

The list is in reading order: each entry uses only words explained above it.

**Repo.** A git repository: the code of one product, with its history.

**Branch** and **main.** `main` is the repo's official version of the code.
A branch is a separate copy of the history where one piece of work happens,
so it does not disturb `main` until it is finished. Each branch usually gets
its own folder on disk (git calls this a worktree), so two pieces of work can
go on at once without touching each other's files. The point where a branch
left `main` is its starting point.

**Commit.** One saved change on a branch, with a message describing it.

**Merge.** Bringing a finished branch's commits into `main`.

**Spec.** A description of what the product must do, written so it can be
tested. The repo's standing spec is the file `SPEC.md`: a list of behaviours,
each with an ID such as `B-EVAL-03` and an example. A feature can also have
its own spec file under `specs/`. A test **proves** a spec item when it says
so on a comment line of its own, such as `// spec: B-EVAL-03` or
`# spec: B-EVAL-03` (the comment may start with `//`, `#`, `--` or `*`);
`andon spec` lists which items are proven. In the spec, each item is a
heading line, such as `### B-EVAL-03 Totals include tax`.

**Person.** The human in charge. Only the person approves specs (and, when
the repo asks for it, merges) and settles anything the rules cannot. Andon checks that a person's move
is really made by a person: it raises a dialog, using the system's own tool,
that names the move and asks them to approve it, or, with no dialog, asks at
the terminal for one word, yes. The repo chooses which in andon.yaml
(`person_confirm`). A dialog is a speed bump, not a proof: an agent that can
click the screen can click it too. `andon issue move ... --then STATE`
makes a chain of the person's moves with one confirmation. Apart from
commits to andon's own settings, which always need the dialog or terminal,
it cannot check commits the same way: a commit marked `Role: person`
is trusted, so the person's settings stay theirs only as long as agents
never claim that role. (Only when andon itself is being tested with no person present,
the variable `ANDON_ACT_FOR_PERSON` can hold the reason an agent is acting
for the person; the step is then recorded as made on the person's behalf.
Agents never set it in real work.) The person decides and agents do the
rest: an agent runs every command itself and brings the person only
decisions, one at a time, each with the answer it proposes. It finds the
issue the person means from their words (`andon issue find`). For a move that
is the person's, it asks; in a repo with `person_confirm: agent` it relays
their answer with `--said`, and the move records their words and shows it
was relayed. That is a record, not a proof:
an agent that lied could forge it, and the record would show it did.
In a repo that names the person's GitHub login (`person_github`), the person
can also answer on the issue itself, whatever `person_confirm` says: a
comment by that login starting
`/approve`, or `/revise` and a reason, makes the move when an agent or a
workflow runs it with `--comment`. GitHub vouches for who wrote it, and
marks a comment an app posted for them, so a relayed approval shows as one.

**Agent.** An AI coding tool working in a repo. Andon works the same
with any of them.

**Role.** The job an agent is doing right now. Andon comes with five:
**pm** (product manager: decides what to build and writes the spec),
**architect** (decides how to build it), **developer** (writes the code),
**tester** (proves it works, or proves a bug exists), and **reviewer**
(checks the finished change). A repo can change what any role is told and
add roles of its own (see "Changing andon for your repo", below). The
person counts as one more role. One agent may play different roles at
different times, but plays exactly one role at a time, and every commit says
which, with a last line such as `Role: developer`. {{here}} roles:
{{roles}}.

**Lane.** The files a role may change: a pm changes the spec, a reviewer
only lessons, and so on (the full list is further down). A commit hook, a small
program git runs on every commit, refuses a commit that touches files outside
the committing role's lane, or that adds anything that looks like a password
or key.

**Issue.** One piece of work, with a number (#12) and a title. If you have
used GitHub Issues, Jira tickets or Linear issues, it is the same idea. Every
issue has a type. Andon comes with three:

- **feature**: something new the product should do;
- **bug**: something the product does wrong;
- **task**: other work, such as a cleanup. A task is handled exactly like a
  feature.

The type decides which state a new issue starts in. {{here}} types:
{{types}}.

There are no epics or other levels. To group work, give an issue a
**parent**: another issue it belongs to (`--parent 7`). To say one piece must
wait for another, mark it **blocked by** that issue (`--blocked-by 4`); it
stays off the list of ready work until the issue blocking it is done. A
parent only groups issues; it blocks nothing.

**State.** Where an issue is in its life. An issue is in exactly one state at
a time. Two states are always there: `needs-person` and `done`. {{here}}
states:

{{states}}

**Move.** Changing an issue from one state to another, with
`andon issue move`. Only certain moves exist (the diagram below shows all
of them), and each one may be made only by a named role.

**Evidence.** What a move must hand over: usually a file, such as test
output or a spec; sometimes a short written reason. Andon saves each
evidence file along with a fingerprint of its contents (a hash), so if the
file is later changed or lost, andon notices.

**Rework.** A move backwards: to building with the failing output, when the
code is wrong; or to specifying with a reason, when the spec is wrong.

**Settings.** Three things in each repo belong to the person alone:
`andon.yaml`, andon's settings file for that repo (its checks, its
roles and its workflow); the `andon/` folder, which holds each role's
instructions; and `.githooks`, the folder holding the commit hook. No agent
changes any of them.

**Gate.** The repo's checks that must all pass, such as formatting, lint and
tests. They are listed in `andon.yaml`, and `andon gate` runs them. A **gate pass** is a recorded run of the gate on one exact committed
version of the code.

**Build state.** The state where the code is written and gate passes are
recorded: {{build}}, whose turn belongs to the {{builder}}. A gate pass is
also called a build pass.

**Code.** Every file except Markdown, andon's own settings and the paths
`andon.yaml` says to ignore. Andon never needs to know the language: a
change to code needs the `Spec:` and `Learned:` decisions below, whatever
the files are called.

**Failure line.** Optional: `failure_line` in `andon.yaml`, a pattern
matching the line one failing test prints. With it, a failing gate pass
counts its failing tests, and a pass that fails no less than the one before
stops the build early. Without it, a failing pass counts as one failure, and
the cap is what stops the build.

**Cap.** A limit that stops endless loops: how often an issue may be sent
back, and how many gate passes the build state may take. An issue that hits
a cap goes to needs-person; that is called a **safety exit**.

**Red check.** Evidence that the new tests test the change. The branch's
tests are its first commit that changes code, which must be the failing tests
on their own, and anything the tester committed. Andon puts them, as they are
now, on the code as it was at the branch's starting point, and runs the `red`
commands (the gate, unless `andon.yaml` names others). They must exit with a
failure there: a test that passes without the change proves nothing about it.
Any language's test runner works, because only the exit status counts.
If your pre-commit hook runs the tests, it would refuse that first commit;
have it run `andon hook red-commit || <your test command>`, which skips the
tests for the branch's first code commit only.

**Tracker.** Where issues are kept: the `tracker` setting in `andon.yaml`.
`github:OWNER/REPO` keeps them as that GitHub repo's Issues; a folder path
keeps them as files on this machine; left out, they are files in
`.git/andon/issues`, shared by every worktree of the clone. The variable
`ANDON_TRACKER` overrides the setting for one shell. Agents only ever change issues with
`andon issue ...` commands, never by editing the tracker directly.

**Audit.** `andon audit` rechecks everything already recorded: that every
commit kept to its role's lane and added no passwords or keys, and that every
issue's history is made of allowed moves with its evidence intact.

**Brief.** The instructions for whoever acts next on an issue:
`andon issue brief <N>`. It names the role, the folder and branch to work
in, the issue's history, and what that role must do.

**Lesson**, **decision** and **runbook.** What the project has learned, kept
in the repo as files. A lesson (in `docs/knowledge/`) records a mistake and
how to avoid repeating it. A decision (in `docs/adr/`) records a choice and
why it was made. A runbook (in `docs/ops/`) is the steps for an operational
job, such as a release. They are how what one piece of work learned reaches
the next.

**Learned line.** A line in a commit message, `Learned: <file>`, naming
the lesson, decision or runbook a branch added, or the ID of a spec item it
wrote (`Learned: B-...`) when the lesson is a rule the product must follow,
or `Learned: none — <reason>` when it added none. Like `Role:`, it must be in the message's last
paragraph, the block git reads as **trailers**: put `Learned:`, `Role:`
and any other such lines together at the end, with no blank line between
them. Every branch that changes code needs one before review
can finish.

## The flow at a glance

{{flow}}

## Every move and its guards

A guard is a check andon makes before it allows a move. If a guard
fails, the move is refused and the issue stays where it is. Each move is made
by the role whose turn it is in the state it leaves.

{{moves}}

These run at every step, whoever is acting:

- **The commit hook**: every commit says which role made it, stays in that
  role's lane, and adds nothing that looks like a password or key.
- **The audit**: before any agent moves an issue, andon rechecks that
  issue's history. If it does not hold up, only the person can move it.
- **The caps**: each way of sending work back may be used {{returns}} times
  per issue, and the build state ({{build}}) may take {{passes}} gate passes. Past a cap the
  issue goes to `needs-person`, so no loop runs forever.

## If you are an agent

### You were given an issue number

Run `andon issue brief <N>` before anything else, and follow it. It tells
you your role, which folder and branch to work in, what has happened to the
issue so far, and what your role must do. Work only there.

### You were not given an issue

`andon issue ready` lists the open issues that are not blocked, grouped by
the role that acts next. Do not pick up work you were not given. To record
new work, create an issue:
`andon issue new --as <role> --type feature|bug|task <title>`. If an open
issue already looks the same, andon says so; add to that one instead.

### What you may change

Each role has a lane. If the commit hook refuses your commit, the file
belongs to another role: hand the work over, and never change the hook. No
agent changes the repo's own rules (`andon.yaml`, the `andon/` folder
and the hooks folder); those belong to the person.

In the list below, `**` means any file in any folder, `*` means any name
within one folder (so specs/*/plan.md means a plan.md in any folder directly
under `specs/`), and "never" lists exceptions to what comes before it.

{{lanes}}

### Every allowed move

The table under "Every move and its guards", above, lists them all. The
person can also pull any open issue aside to `needs-person`, giving a
reason: `andon issue move N needs-person --as person --reason "..."`. Only
the person moves an issue out of `needs-person`.

### When to stop

- Each way of sending work back may be used {{returns}} times per issue. The
  next attempt sends the issue to `needs-person`.
- The build state ({{build}}) allows {{passes}} gate passes, recorded with
  `andon gate --issue <N> --as {{builder}} --out <file>`. A pass with
  failures must have fewer than the pass before it; a pass with none is
  always accepted. A pass with no fewer failures, or one past the cap, is a
  **safety exit**: andon sends the issue to `needs-person` instead of
  letting the work go round again. The count starts again each time the
  issue enters {{build}}, including when the person sends it back.
- Stop and report to the person when a move is refused and you cannot supply
  what it asks for, when the spec does not say what should happen, or when
  you would need to change files outside your lane.
- Never make the person's moves: approving a spec, merging, or anything in
  `needs-person`.

### A move was refused

The message says what is missing. Supply it, or stop and report. Never work
around a refusal. These are the checks that refuse moves most often:

- **Leaving building, and again at merge-ready: the red check.** The branch's
  tests must fail on the code at the branch's starting point.
- **Every agent move: the audit of that issue.** A history that breaks the
  rules, or evidence that has gone missing, stops all agent moves until the
  person pulls the issue aside.
- **Entering spec review:** a spec ID must not already be in use on another
  open branch, and the spec must have been questioned: the decision recorded
  with each of the person's answers (`andon issue answer --decision`) stated
  in its `## Questions` or `## Clarifications`, the person never named, an
  `Example:` and a `Proven by:` line per item, each
  challenger's points answered, and a `## Must not break` list. Any tool may
  do the asking and the challenging; andon checks what they left.
- **Leaving accepting:** every item is cited by a test the tester wrote, and
  its own tests fail before any code exists.
- **Leaving verifying, and at merge-ready:** no role but the tester changed
  a test the tester wrote.
- **Entering merge-ready:** every commit kept to its lane, spec items proven
  before are still proven, the learned line is there, the branch includes the
  latest `main`, and no other open issue's branch changes the same files. If
  the branch is only out of date with `main`, run `andon rebase`; if git
  needs a decision to combine them, the work goes back to building. Then
  the proof (`andon proof --issue N` runs it on its own): each item's own
  tests fail without the change and pass with it, and the items are the
  ones the person approved. Its table is recorded and posted on the issue.
  Last, the pull request (pr-green): with a GitHub tracker, the branch's open
  pull request must be at the commit checked out, and every check on it must
  have passed. Push and wait for CI; a red or unfinished run is refused, with
  the failing checks named.

### How to commit

End every commit message with a `Role: <role>` line. The hook refuses files
outside your lane, and anything that looks like a password or key: keep
secrets in a password manager or secrets store, and commit only a
reference to them.

A branch that changes code must also carry a learned line, naming the
lesson, decision or runbook it added: `Learned: <path>`. When what it
learned is a rule the product must follow, the lesson goes into the spec
instead: a new spec item, cited by a test, named as `Learned: <ID>`; andon
accepts it only if the branch changed the spec and a test proves the item.
Otherwise `Learned: none — <reason>`. An issue that was sent back at least
once may not say none: a miss usually means the spec lacked a rule.

### What counts as proof

- **The gate**: the checks in `andon.yaml`, run by `andon gate` once per
  committed version of the code. It runs `andon check` (the repo still
  matches its own description) and the password-and-key scan first.
- **Proven spec items**: a test names the spec item it proves with a comment
  line `spec: <ID>`. `andon spec` shows which items are proven.
- **Evidence files**: saved by andon with their fingerprint, which the
  issue's history keeps.

## Keeping agents out of the person's files

The person's own files are andon.yaml, everything under andon/ (role
instructions) and everything under .githooks/. No agent role may write them, and two things stop one
from trying:

- **At commit time, for every harness.** A commit that changes them must say
  `Role: person`, and the commit hook then asks for `yes` at a terminal.
  An agent's shell has no terminal, so the commit is refused; the person
  makes it in their own terminal. The confirmed commit gets a
  `Person-Confirmed:` line, and `andon audit` (also run before every push)
  reports any person commit to these files without one: it skipped the
  hook, or was amended. Git does not tell the hook about an amend with
  nothing new staged, so it cannot ask; to change a settings commit, undo
  it with `git reset --soft HEAD^` and commit again.
- **Before the edit, where the harness allows it.** Most agent harnesses can
  run a command before each tool call and block the call when the command
  exits with status 2. Point that hook at `andon guard --json`: it reads
  the tool call as JSON on stdin and refuses edits to the person's files,
  commits that skip the git hooks (`--no-verify`), and, when the session's
  role is set in `ANDON_ROLE`, writes outside that role's lane. Its
  message, on stderr, tells the agent what to do instead.

For Claude Code, the hook goes in the repo's .claude/settings.json file:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Edit|Write|MultiEdit|NotebookEdit|Bash",
        "hooks": [{"type": "command", "command": "andon guard --json"}]
      }
    ]
  }
}
```

With that hook, the person can also make their own moves from inside the
session. When the agent runs `andon issue move N STATE --as person`, guard
answers Claude Code with `ask`, so Claude Code shows the person that exact
command and waits. If they allow it, andon makes the move with no dialog
and no terminal, and records it as confirmed in the harness's permission
prompt. This works only in a permission mode that asks before commands run
(`default`, `acceptEdits` or `plan`). In `auto`, `dontAsk` or
`bypassPermissions` the move could run without the person seeing it, so
guard refuses it there; the person confirms another way. guard also refuses
a person move hidden behind variables or substitutions, and two in one
command. Like the dialog, this is a speed bump: guard leaves a one-time pass
in `.git/andon/` for the command it asked about, and an agent that wrote
that pass some way guard cannot see could forge a confirmation.

Other harnesses name the same idea differently (a "before tool" hook); give
it the same command. Neither layer is a lock: an agent that deliberately
skips the hook and forges the confirmation line can get past both. They make
an honest mistake impossible and a deliberate one visible to the audit.

## Which stops are the person's

By default the person approves each spec, and that is the only stop: once
the spec is approved, the roles build, verify and review it, and the
reviewer merges it on green. andon.yaml's `approvals` lists the person
states where the person approves; a person state that names an agent role
(`agent:` in the workflow) and is not listed is that role's turn instead.

```yaml
approvals: [spec-review, merge-ready]   # also approve each merge
```

`approvals: []` leaves no stop that has an agent role. Changing it changes
only issues created afterwards, like any workflow change.

## How work merges

When an issue reaches `merge-ready`, whoever's turn it is merges its branch
into the main branch, in whatever style the repo uses: the reviewer, or the
person when `approvals` lists merge-ready. A merge commit is a commit like
any other, so its message needs a `Role:` line, for example:

```text
git merge --no-ff issue-12 -m "Merge issue 12" -m "Role: reviewer"
```

The commit hook does not hold the merged files to the merging role's lane:
each was checked when it was committed. Then the merger records it:
`andon issue move 12 done --as reviewer` (or `--as person`). Andon does not
check that the branch was merged before this move.

### Pull requests without an issue

Not every change starts as an andon issue, but every change to code should
come with a test that fails without it. `andon fails-first` checks that on
any pull request, so CI can require it:

```text
PR_BODY="$BODY" andon fails-first --base origin/main --code 'internal/**' --code 'cmd/**'
```

It finds the changed code (the `--code` globs) and the changed tests
(andon.yaml's `prove:` rules, or `--prove 'glob=command'` in a repo with no
andon.yaml). Code with no test is refused. The tests are laid over the
commit the branch left from and must fail there, then must pass at the
head. A refactor or version bump says so in the pull request body, on a
line `No failing test needed: <why>`, where a reviewer can see it.

That line is the author's own word. To make the person the only one who can
let a change through without a test, give `--pr <n>`: the body line is then
ignored, and the only way past is a comment the person types on the pull
request after the latest push, `/skip fails-first <why>`.

### Making the checks impossible to walk around

A check an agent can skip is advice. Git hooks run only where someone set
them up, and an agent with the person's token can merge a pull request
whose checks are red. What makes andon binding is GitHub itself:

1. A ruleset on `main`: changes only by pull request, the required checks
   must pass, and nobody on the bypass list. Agents often act with the
   person's token, so a bypass for admins is a bypass for agents.
2. `andon pr-check --pr <n> --status` in a workflow triggered by
   `workflow_run` (when the repo's pull request CI starts) and
   `issue_comment`. Both run `main`'s copy of the workflow, so a pull
   request cannot edit the check that judges it. Do not use
   `pull_request_target`: since 2026-12-02 GitHub blocks it in public
   repos unless an Actions event policy allows it, and the run ends in
   `startup_failure`. The check
   reads only what GitHub records, never the pull request's code. It
   refuses a change to andon's settings, `andon/**`, `.githooks/**`,
   `.github/workflows/**` or `.claude/settings.json` until the person
   comments `/approve`, typed on GitHub after the latest push. It sets the
   commit status `andon`, which the ruleset requires.
3. `andon fails-first --pr <n>` and the gate in the ordinary pull request
   workflow, also required.

When a check fails, the work goes back without anyone asking. The
workflow `andon watch` writes has a second job: when a workflow that runs
on pull requests fails, `andon rework --pr <n>` comments which checks
failed and starts an agent to fix them, with a failing test first. After
three tries it stops, comments once to the person, and starts nothing
more. A repo whose andon-watch.yml predates this keeps its old file;
delete it and run `andon watch` again to get the job.

A comment an agent posts with the person's token through an app (GitHub
shows it as posted via the app) never counts as the person's. A token on
the person's own machine posts as the person, so an agent there should
use its own GitHub identity.

## Changing andon for your repo

Everything a repo can change is in its `andon.yaml` and its `andon/`
folder. Both belong to the person: agents read them and never change them.
`andon init` writes them with the built-in roles and workflow, so a new
repo starts with the defaults spelled out, ready to edit. A `andon.yaml`
that leaves out `roles` or `workflow` gets the built-in ones, and the role
instructions built into andon.

A repo set up before `andon.yaml` existed has an andon.json instead,
which still works. To move it over, run `andon init` again, giving the same
settings as flags (`--name`, `--gate`): it writes `andon.yaml` and the
role files and leaves every existing file alone. Until andon.json is gone andon
refuses to run, so no setting in it is silently ignored: copy any you still
need into `andon.yaml`, then delete andon.json.

### Change what a role is told

Each role's instructions are a Markdown file, named in `andon.yaml` under
`roles`, for example:

```yaml
roles:
  tester:
    instructions: andon/roles/tester.md
    write: ["**/*_test.go", ".specify/bugs/**", "docs/knowledge/**", "docs/ops/**"]
```

Edit that file. `andon issue brief` prints it, after the instructions
every role shares (`shared_instructions`, andon/roles/common.md after `init`), to
whichever agent plays the role next. To see how your copies differ from the
ones built into this version of andon, run `andon roles diff`.

`write` lists the files the role may change, as patterns, and `never_write`
lists exceptions. The commit hook enforces them.

### Add a role

1. Write its instructions, for example andon/roles/designer.md.
2. Add it under `roles` in `andon.yaml`, with its instructions file and the
   files it may change.
3. Give it a turn: make it the role of a state in the workflow (next).

A role is known as soon as it is in `andon.yaml`: commits may name it
(`Role: designer`) and the brief prints its instructions.

### Change the workflow

The `workflow` section of `andon.yaml` has five parts:

- `start`: where a new issue of each type begins, e.g. `bug: reported`. Its
  names are the issue types the repo uses.
- `states`: each state, with the role whose turn it is (`role`) and one line
  saying what it means (`means`). `needs-person` and `done` are built in and
  not listed.
- `moves`: each allowed move, `from` one state `to` another, with the
  `evidence` it needs (any one of: `file`, `gate`, `reason`, `spec`), the
  `checks` andon runs first, and `rework: true` for a move backwards.
  The role whose turn it is in `from` makes the move.
- `build_state`: the state where gate passes are recorded and counted.
- `max_returns` and `max_passes`: the caps.

The checks a move can list:

{{checks}}

For example, to add a designer's step between verifying and reviewing,
change the move `verifying → reviewing` to go to `design-review`, then add:

```yaml
workflow:
  states:
    design-review:
      role: designer
      means: the designer checks what users see
  moves:
    - from: design-review
      to: reviewing
      evidence: [file]
    - from: design-review
      to: building
      evidence: [file]
      rework: true
```

The second move is the designer's way to send work back when what users
see is wrong; without one, the designer can only pass work on or ask the
person. Then update the instructions of the roles on either side: the
tester's file still says to move to `reviewing`, and must now say
`design-review`. Andon enforces the workflow, but each role's file is
what tells an agent which move to make.

Andon refuses to start if the workflow cannot work: a move from or to
a state that does not exist, a state with no move out of it, a role that is
not under `roles`, or an unknown evidence kind or check. It names every
problem it finds.

**A change applies only to new issues.** When an issue is created, 
andon saves a copy of the workflow as it was and records that copy's
fingerprint on the issue. Every later move, and every audit, uses that copy.
An issue already under way finishes the way it started.

## Lessons and decisions

Before you write a spec, a plan or a fix, search the lessons and decisions,
and say which ones apply.

- **Lessons** live in `docs/knowledge/`, one finding per file. Each file
  starts with these fields: `title`; `status` (current or retired); `updated`
  (a date, YYYY-MM-DD); `applies_to` (patterns matching the files it is
  about); `symptoms` (what you would see just before repeating the mistake);
  and `verified_by` (the test that fails if the lesson stops being true). The
  body has a paragraph starting **The lesson.** that says what to do
  differently.
- **Decisions** live in `docs/adr/`, in files named by date and a short name (2026-12-13-some-choice.md),
  with `status` accepted or superseded. Never edit an accepted decision to
  change it. Write a new one, and set `superseded_by` on the old one to point
  at it.
- `andon context <paths>` lists the lessons about the files you are about
  to change. Each folder's README has the full format and an example.

## What runs whether or not anyone asks

- **The commit hook**, on every commit: role lanes, and the password-and-key
  scan.
- **The gate**, whenever `andon gate` runs (and it must run before building
  and review can finish): the repo check, the password-and-key scan, then the
  repo's own checks.
- **The red check**, when an issue leaves building and when it enters
  merge-ready.
- **The proof**, per spec item, when an issue leaves accepting (before only)
  and when it enters merge-ready (before and after).
- **`andon audit`**, before every agent move (for that issue), and as part
  of `andon verify`, which git runs before every push.

## Every command

Each command below is printed from the same table andon runs its
commands from, so this list cannot fall behind the program. The same text,
one command at a time, is what `andon <command> --help` prints. Words in
capitals, such as `N` or `FILE`, stand for a value you supply; square
brackets mark what may be left out; `|` separates choices of which you give
one.

```text
{{usage}}
```
