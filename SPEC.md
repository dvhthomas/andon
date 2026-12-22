# andon: standing spec

What andon must do today. Tests cite items with `spec: <ID>`;
`andon spec` lists which are proven.

## Behaviours

### B-CHECK-01 Doc references resolve
A path a doc names in `code` must exist. Example: after renaming
web/handler.go to web/handlers.go, every doc that still names the old file in
code formatting fails. Text in code formatting is a claim about the repo only
when it starts with ./ or ../, its first folder is a top-level file or folder
of the repo, or it is a bare file name, which is found anywhere in the repo.
So import paths, MIME types, platform names and patterns relative to some
other folder are not checked; nor are routes such as `/api/convert`, URLs,
fenced code blocks, and paths with an `<placeholder>`.

### B-CHECK-02 Nested AGENTS.md files are listed; sizes are the repo's choice
Each nested `AGENTS.md` is listed in the root file, so an agent can find it.
Sizes are limited only where `andon.yaml` sets a limit: the root `AGENTS.md`
at most `agents_cap_bytes`, each nested one at most `nested_agents_cap_bytes`,
and at most `nested_agents_max` of them.

### B-CHECK-03 Notes carry their retrieval keys and a receipt
A note in the knowledge folder has `title`, `status`, `updated`,
`applies_to`, `symptoms`, `verified_by`. A current note whose `applies_to`
matches no file fails, and so does one whose `verified_by` names a test
function no test file declares.

### B-CHECK-06 A lesson's values are checked, not just present
`status` is `current` or `retired`; `updated` is a real date, `YYYY-MM-DD`;
the body has a paragraph starting `**The lesson.**`. Example: `status: maybe`
fails with "status is maybe; use current or retired".

### B-CHECK-07 Decisions are dated and say what replaced them
A file in the decisions folder (other than its README) is named
`YYYY-MM-DD-<slug>.md` and has frontmatter `status: accepted` or
`status: superseded`. A superseded decision names its replacement in
`superseded_by`, and that file must exist in the decisions folder.

### B-CHECK-04 The standing spec is traced to tests
A citation of an ID the spec does not have fails. Which items are unproven
is computed from the citations, never written in the spec, so proving an item
needs no spec edit. A citation is a comment line starting `spec:`; the same
text inside a string is not one. A citation of an
unknown ID fails. An UNPROVEN marker on a cited item fails.

### B-CHECK-05 Ignored paths are data
Paths listed in `ignore` (default: testdata folders) are not part of the
repo's description: templates and fixtures may contain an AGENTS.md or
spec-like text without being checked. A repo that sets `ignore` replaces the
default list. An ignored file still exists: a doc may name it.

### B-LANE-01 Roles write only their lane
Each commit names its role. pm writes the spec; architect writes plans and
decisions; developer writes code but not the spec; tester writes anything but
the spec (its tests, fixtures and bug folders: no file name says which code is
a test); reviewer writes only lessons. No agent role writes `andon.yaml` or
the git hooks. A person writes anything.


### B-LANE-02 The hook reads the role where git does
The commit hook takes `Role:` from the message's trailer block, the last
paragraph, as git and the branch rules do. A `Role:` line above a blank line
and another trailer is not a trailer, and the commit is refused.
### B-BRANCH-01 Code changes come with a spec decision
A branch that changes code (B-CODE-01) changes the standing spec or a feature
spec, or carries `Spec: none — <reason of three or more words>`. Checked for
the branch as a whole.

### B-BRANCH-02 Code changes declare what they taught
A branch that changes code (B-CODE-01) carries `Learned: <path>` naming a record
the branch added or changed, `Learned: <ID>` naming a spec item (B-BRANCH-07),
or `Learned: none — <reason>`. Docs-only branches are exempt. A `Compound:`
line, the older name, counts the same.

### B-GRAPH-01 Work moves only along legal edges, by the edge's role
A move that is not an edge is refused and the legal moves are listed. A move by
any role other than the edge's actor is refused.

### B-GRAPH-02 Edges need evidence
An edge needing a file refuses a move with none. building → verifying and
reviewing → merge-ready need a gate pass for the repo's current tree; a plain
file does not count.

### B-GRAPH-04 A small change is planned in one sentence
planning → accepting accepts a plan file, or a reason stating what changes and
what it touches.

### B-GRAPH-05 Building ends on a recorded clean pass
Each build pass is one gate run on one committed tree, recorded with
`andon gate --issue N`. building → verifying needs at least one pass, a last
pass with no failures, and gate evidence for that same tree. One tree is
recorded once.

### B-GRAPH-06 Branches that change the same files are flagged
A branch that changes a file another open issue's branch also changes is
reported. Overlap with a branch waiting at merge-ready blocks the move to
merge-ready: that one merges first.

### B-GRAPH-07 Concurrent specs may not take the same IDs
A branch that adds a spec ID another open issue's branch also adds is
refused at spec-review, at a bug's cited → approved, and at merge-ready;
`andon branch` reports it.

### B-GRAPH-08 The person can pull any open issue
The person may move any issue that is not done to `needs-person`, with a
reason, and from there to any state. No agent role can.

### B-GRAPH-09 A new issue like an open one is flagged
Filing an issue or a spin-off whose title shares most of its words with an
open issue in the same repo names that issue. It warns; the filer decides.

### B-CODE-01 Code is everything but docs and andon's settings
What counts as code does not depend on language or file names: every file
except Markdown, andon's own settings (`andon.yaml`, `andon/`, `.githooks/`)
and paths in `ignore`. Spec citations are read from code. An `andon.yaml`
that still lists `implementation` or `tests` patterns loads; they are unused.

### B-RED-01 Tests fail without the code before building ends
building → verifying and reviewing → merge-ready are refused unless the
branch's tests, laid over the point where the branch left main (B-BRANCH-08), make the repo's `red`
commands (default: the gate) exit with a failure there. The tests are the code
files of the branch's first commit that changes code, which holds the failing
tests on their own, and of every tester commit; a first code commit that also
holds the fix passes without it and is refused. A branch that changes no code
is refused. The red run's output goes to the evidence store and into the
issue's history. Only a person, from needs-person, can move past it.

### B-RED-03 The failing tests can be committed through a test-running hook
A repo whose pre-commit hook runs its tests cannot otherwise commit the
failing tests on their own (B-RED-01). `andon hook red-commit` exits 0 when
the staged change would be the branch's red commit: on a branch other than
main, the first commit since it left main that changes code, staging some
code. Otherwise it exits 1, saying why. A hook may skip its test run for that
one commit (`andon hook red-commit || run the tests`); the red check proves
later that those tests fail without the code, and every later commit runs
them.

### B-RED-02 A red run with no failing-test line is labelled unconfirmed
The exit status alone decides a red run. When the repo sets the optional
`failure_line` and no output line matches it, the run still counts, but its
record says it is unconfirmed: it may be code that does not build without the
change.

### B-SEC-01 Credentials are never committed
The gate scans every tracked file outside `ignore` for credentials (private
keys and common API token formats) and fails on any; the commit-msg hook
refuses a commit that stages one. A finding names the file, line and kind,
never the value. No repo setting turns it off.

### B-GRAPH-03 Ready work is unblocked work
`issue ready` lists open issues whose blockers are all done, grouped by who
acts next.

### B-BUG-01 A bug is reproduced, then tied to a spec item
A bug moves to `cited` only with a reproduction file. It moves to `approved`
only with a spec ID that exists in that repo's standing spec, not a sentence
claiming one. When the spec cannot settle it, the PM sends it to a person.

### B-BRANCH-03 Returned work names what it taught
An issue that was sent back may not reach merge-ready on a branch whose only
learned declaration is `none`.

### B-BRANCH-04 History before adoption is not judged
`andon init` on an existing repo records the adoption commit; the branch
rules compare against the point where the branch left main (B-BRANCH-08), or
the adoption commit.

### B-BRANCH-08 A branch is measured from its newest starting point
Without `--base`, the branch rules start from the newest of: the merge-base
with the local main branch, the merge-base with origin's copy of it, and the
adoption commit when the branch contains it. A local main that was never
pulled, or a branch that itself adopted andon, does not put older commits
under the branch's rules.

### B-BRANCH-07 A lesson that is a rule is named as a proven spec item
`Learned:` may name a spec item ID instead of a path, when what the change
taught is a rule the product must follow. It is accepted only when the item is
in the standing spec at the branch's tip, the branch changed the spec, and a
test cites the item.

### B-BRANCH-05 Merge-ready branches contain main
The move to merge-ready is refused for a branch that does not contain the tip
of the main branch.

### B-BRANCH-06 A clean rebase is not a return
`andon rebase` replays the branch onto main when git needs no decisions. A
conflict aborts the rebase and leaves the branch exactly as it was; that needs
a developer.

### B-EV-01 Evidence is stored by content
Every evidence file is copied to the evidence store under its sha256 and the
tracker records the hash; a changed file no longer verifies.

### B-GATE-01 The gate runs once per tree
A tree that passed is not tested again. A failed run records nothing.

### B-GATE-02 A failing gate runs every command
The gate runs all its commands even after one fails and reports the first
failure, so a build pass counts every failing case, not just the first
command's.

### B-GATE-03 The gate includes the repo check
`andon gate` runs `andon check` before the declared commands; a check
problem fails the gate and counts as a failure in a build pass.

### B-INIT-01 A scaffolded repo passes its own check
`andon init` writes the self-description and the result passes
`andon check` immediately. It never overwrites a file.

### B-INIT-02 A scaffolded repo carries the lesson and decision formats
The knowledge and decisions folders' READMEs each hold the format, with
an example that passes `andon check` when copied into a file of its own.

### B-INIT-03 Adopting a repo asks before changing its instruction files
When `AGENTS.md` already exists and does not mention `andon issue brief`,
init asks to append the line telling an agent with an issue number to run it.
When CLAUDE.md or GEMINI.md exists and does not mention `AGENTS.md`, init
asks to add `@AGENTS.md` to it, since those tools skip `AGENTS.md` when their
own file exists; a CLAUDE.md or GEMINI.md that is a link to `AGENTS.md`
already reads it and is left alone. `--yes` accepts every default. With no terminal and no
`--yes`, nothing is changed and the line to add is printed. A second run adds
nothing.

### B-INIT-05 Init proposes the settings from the repo
With a setting left out, init works it out from what the repo has and shows
each with the evidence: the name from the repo's folder; the gate from a
Taskfile check or test task, a Makefile check or test target, or the
language (go.mod, package.json, Cargo.toml); the red command from a test task
or target beside a check gate; and a docs folder whose every file is dated is
ignored.
It writes them only after a yes or `--yes`; with no terminal and no
`--yes`, it writes nothing. A flag replaces that one setting. Where the repo
shows no gate, init stops and asks for `--gate`.

### B-INIT-07 Init proposes the repo's own name and tracker, even from a worktree
Init proposes the name of the repository origin points at, else the main
checkout's folder, never a worktree's folder; and, when origin is on
github.com, `tracker: github:OWNER/REPO`. After setting the hooks folder it
reads back the one git uses, and says how to fix it when a worktree's own
config overrides it.

### B-INIT-08 The person decides; agents run andon
The AGENTS.md init writes says the person decides and the agent operates:
the agent runs every andon and git command itself and brings the person only
decisions, one at a time, in plain words, each with the answer it proposes.
The person speaks in plain words, never issue numbers: the agent finds the
issue they mean (B-TRACK-07), or proposes filing one. A move that is the
person's is still theirs: the agent says what is being decided and what it
recommends, and makes the move only once they say so, with their words
(I-PERSON-01). Adopting a repo whose AGENTS.md lacks the rule offers to append
it, as for the brief line (B-INIT-03); one with an earlier version of it is
offered the current one; a second run changes nothing.

### B-INIT-10 Init reports an adoption only when it records one
Init prints the commit the repo adopts andon at only when it writes
andon.yaml, which records it. When it keeps an andon.yaml, it says the
adoption recorded there stands.

### B-INIT-09 Init installs an agent skill only when asked
`andon init --skill DIR` writes `DIR/andon/SKILL.md`, for agent tools that
load skills from a folder. The skill says when to use andon and sends the
agent to `andon issue brief`, `andon guide` and AGENTS.md rather than
repeating their rules, so the rules stay in one place. Without the flag no
skill is written; an existing one is never overwritten.

### B-TRACK-04 Issues need no setup, and every worktree shares them
Issues are kept where `ANDON_TRACKER` says, else where andon.yaml's `tracker`
says, else in `.git/andon/issues`. Git's own directory is shared by every
worktree of a clone and never committed, so an issue filed in one worktree is
seen in another.

### B-TRACK-05 Evidence needs no setup, whichever the tracker
Evidence files go in `ANDON_EVIDENCE`, else beside a tracker folder someone
named, else in `.git/andon/evidence`, for GitHub trackers too, so a gate pass
recorded in one worktree is found by a review in another. With a GitHub
tracker and no `ANDON_EVIDENCE`, each file is also posted, compressed, as
comments on one closed issue labelled `andon-evidence` that andon opens the
first time, so another clone, machine or CI runner reads an issue's saved
workflow and its evidence: a file missing from the folder is fetched from
there, kept only if its bytes match their hash, and saved in the folder.
A file already in the folder is shared when stored again, and
`andon evidence share` sends every file in the folder, for files stored
before sharing existed.

### B-TRACK-07 An issue can be found from plain words
`andon issue find [--next ROLE] [WORDS...]` lists the open issues whose
titles share words with WORDS, best match first, each with its state and
whose turn it is; with `--next`, only those waiting on that role (`person`
included). With no words it lists every open issue waiting on the role.
When none matches it says so, and how to file one.

### B-TRACK-06 A GitHub issue says whose turn it is
On every andon write to a GitHub issue, its description becomes a short
status in plain words: who it waits on (the person, or the agent role, or
nobody once done), what its state means, and its last move. When it waits on
the person, the status names the choices and the command for each. The
record comments stay the issue's record; the description is regenerated from
them and is not audited.

### B-WATCH-01 The person's approval on GitHub can start an agent
`andon watch`, offered at the end of `andon init` in a repo with a GitHub
tracker, sets up, once, what starts an agent when the person comments
`/approve` or `/revise` on an issue: it writes the GitHub Actions
workflow andon-watch.yml in the repo's workflows folder, one that runs
only on a new issue comment by the login in `person_github` whose first
line starts with one of those, and has an agent run `andon issue brief N`
(which records the comment, I-PERSON-05) and carry on role after role. It
then stores the agent's token as the repository secret the workflow reads,
with `gh secret set`, from what the person pastes at the terminal; with no
terminal it prints that command instead. The workflow signs in with either
a Claude subscription token (`claude setup-token`) or an Anthropic API key,
whichever secret is set, so a person with no terminal can make a key in a
browser and add it on the repo's secrets page; a pasted API key is stored
under the API key's secret. An existing workflow file is
never overwritten, and a repo with no `person_github` or no GitHub tracker
is refused with the setting it lacks. The workflow installs the andon
version that wrote it (main, for a build with no version), since a newer
andon than the last release may be what reads the comment. Nothing else in
andon needs the workflow: without it, the next agent that runs andon picks the comment up.

### B-REWORK-01 A red pull request goes back to an agent, three times at most
`andon rework --pr <n>` decides what happens after a check fails on a
pull request. When none of the head's checks failed (a newer push, or a
re-run that passed) it does nothing. Otherwise it counts the times it has
already sent this pull request back, from its own marked comments on it.
Under three, it comments which checks failed and that this is try k of
three, and prints the instructions for the agent that fixes it: read the
failing logs, show the failure with a test, fix the cause, push, and
treat a flaky test as a bug, never re-running until green. At three, it
comments once to the person, by their login, that the checks failed three
times and the work has stopped for them to decide, and exits with status
3 so nothing starts an agent. `andon watch` writes a second job in
andon-watch.yml that runs it when a workflow run started by a pull
request fails, for each workflow that runs on pull requests, and starts
the agent with what it printed.

Example: a pull request whose `test` check failed, sent back twice
before, gets the comment "andon: checks failed: test. Sending it back to
an agent (try 3 of 3)."; the fourth red gets "@dvhthomas: the checks on
this pull request failed 3 times. andon has stopped; it is yours to
decide." and exit status 3.
Proven by: command tests with a fake GitHub: green does nothing, the
first red comments and prints the instructions, the fourth stops and
names the person, and the stop comment is posted once; a watch test that
the workflow has the rework job for the repo's pull request workflows.

### B-INIT-06 andon runs at the top of a git repo
Every command but `guide`, `version` and `guard` runs only in the top folder of
a git repo: andon's evidence is git's (commits, their messages, the tree a
gate passed on), and its settings are for the whole repo. Outside a repo it
says to run `git init` first; in a subfolder it names the top folder. It
writes nothing in either case.

### B-CTX-01 Context is the root plus what matches
`andon context <paths>` lists the root `AGENTS.md`, nested `AGENTS.md` files
above the paths, and notes whose `applies_to` matches them. Nothing else.

### B-GUIDE-01 Andon explains itself
`andon guide` answers what an agent needs to know before it acts: what to
do with an issue number, what it may write, how work moves, why a move is
refused, when to stop, how to commit, and where lessons and decisions go. The
workflow graph, the role lanes and the caps in it are printed from the data
andon enforces, so the guide cannot drift from the rules. `andon`
with no command points to it.

### B-INIT-04 Init records the repo's own main branch
`andon init` proposes as `main` origin's default branch, else a `main` or
`master` branch that exists, else the only branch a fresh repo has; never the
branch a worktree has checked out. Rebase, the red check and merge readiness
compare against it.

### B-BRIEF-01 A brief never promises a branch it does not name
When an issue has a branch, the brief names it, sends the agent to the
checkout that has it, and says to switch to it when that checkout is on
another branch. When it has none, the brief
says so and tells the agent not to commit to the main branch but to stop and
ask the person for one.

### B-BRIEF-02 A brief asked from a worktree sends the agent there
When no checkout has the issue's branch, the brief sends the agent to the
worktree it was asked from, not the repo's main checkout, which other work
shares. When git there does not use the repo's `.githooks`, the brief says
which folder it uses, where that is set, and the one command that fixes it.

### B-BRIEF-03 A pm brief interviews the person for a spec
The built-in pm instructions, which the brief hands over, have the pm write a
feature's spec by interviewing the person: one question at a time, each with
the answer the pm proposes for the person to accept or correct, starting from
what the issue and the repo already say. When the spec is written, the pm
tells the person in plain words what it says and asks whether to approve it.

### B-TRACK-01 Issues can live on GitHub, written only by andon
With `tracker: github:OWNER/REPO` in andon.yaml (or the same in
`ANDON_TRACKER`), each issue is a GitHub issue
labelled `andon` and `andon:<state>`. Andon's full record of the
issue is a comment it posts on every change; the latest one is the issue. A
done issue is closed. Blockers and the parent use GitHub's own dependencies
and sub-issues. Evidence files stay in the evidence folder (B-TRACK-05),
and the record keeps their hashes. Agents change issues only through
`andon`. A record comment shows one line of what changed, with its JSON
folded away in a collapsed block, and it holds nothing about the machine
that wrote it: no checkout path (each reader uses its own clone).

### B-TRACK-08 The GitHub tracker needs only `gh api`
Every call the GitHub tracker makes is `gh api` against GitHub's REST API:
listing, creating, commenting, labelling, closing, dependencies and
sub-issues. Agent sandboxes that refuse gh's other commands still allow
`gh api`, so an agent there can file and move issues. Values andon sends
(titles, bodies, records) go as JSON on standard input, never as arguments.

### B-TRACK-02 A change made around andon on GitHub is found
`andon audit` reports, for each GitHub issue: a record comment that was
edited or deleted, a state label added or removed that the record does not
explain, and an issue open or closed against its state. Every andon write
makes GitHub show the record again (one state label; closed exactly when
done). A person's move to `needs-person` records that they looked: changes
from before it are not reported again, changes after it are.

### B-TRACK-03 Two writers cannot both win
An update re-reads the record just before posting. If another change landed
since it was read, the update is refused, so it can be retried on the new
state instead of overwriting it.

### B-GUIDE-02 The guide draws the workflow
`andon guide` opens with a diagram of the workflow, as Markdown with the
drawing in a text block, then the steps in order with what each role does
and the checks that guard each step. Every state andon knows is in the
drawing, so a new state cannot be added without drawing it.

### B-CONFIG-01 A repo describes itself in andon.yaml
Andon reads `andon.yaml`. A key it does not know is an error, so a
typo fails loudly instead of being ignored. A repo that still has only the
older andon.json keeps working.

### B-ROLES-01 Role instructions live in the repo, and the repo may add roles
`andon init` writes each built-in role's instructions into the repo under
andon/roles/, and lists every role in `andon.yaml` with the files it
may change and its instructions file. `andon issue brief` prints the
instructions from the repo's files, so editing a file changes what that
role is told. A role added to `andon.yaml` with its own instructions file
is a role like any other. No agent may change `andon.yaml` or
`andon/`.

### B-ROLES-02 A repo can see how its role files differ from the built-in ones
`andon roles diff` shows, for each built-in role file, how the repo's copy
differs from the version built into this binary.

### B-ROLES-03 The built-in role instructions are easy to find in andon's source
Andon's own repo keeps the built-in instructions in one top-level folder,
`roles/`: one Markdown file per built-in role, and `common.md` for what
every role shares. The binary embeds those files and `andon init` writes
them, so there is no second copy. The README links to the folder.

### B-WORKFLOW-01 The workflow is the repo's, in andon.yaml
`andon.yaml` holds the workflow: where each type of issue starts, each
state with the role whose turn it is, and each move with the evidence it
needs and the checks andon runs before allowing it. `andon init`
writes the built-in workflow there. A workflow that cannot work (a move from
or to an unknown state, a state with no way out, an unknown role, evidence
kind or check) is refused when the file is read.

### B-WORKFLOW-03 The person approves the spec; every other stop is opt-in
A person state may name, as `agent:`, the role that takes its turn when the
person's approval there is off. andon.yaml's `approvals` lists the states
where the person approves; left out, it is the workflow's own `approvals`,
which in the built-in workflow is `spec-review` alone. So by default the
person approves each spec and nothing else: at `merge-ready` the reviewer
merges the branch, once its gate is green, and moves the issue to done.
`approvals: [spec-review, merge-ready]` brings the merge stop back, and
`approvals: []` removes every person stop that names an agent role. A
person state that names no agent role is always the person's, so a
workflow written before this keeps every stop it had. A listed state that
is not a person state is refused when the file is read. The workflow an
issue saves (B-WORKFLOW-02) carries its approvals. The commit hook lets
whoever merges make the merge commit: in a merge it does not hold the
merged files to the committing role's lane, since each was checked when it
was committed, and still scans them for credentials.

### B-WORKFLOW-04 A merged pull request that closes the issue finishes it
When a GitHub issue waits in a state with a move to done that asks for no
evidence (merge-ready, in the built-in workflow) and GitHub shows it closed
by the merge of a pull request in the same repo that referenced it, the
next `andon issue brief`, or any role's `andon issue move N done`, records
that move itself, as `merged`, with the
pull request as its evidence, whoever's turn the state was, under any
workflow the issue saved. The merge is the fact the move records, so it
asks no one. An issue closed any other way stays as its record says, and
andon reopens it as before.

### B-WORKFLOW-05 A clean pull request run is evidence
The check `pr-green` refuses a move until the issue's branch has an open
pull request whose head is the commit checked out, and every check run on
that commit has finished as success, neutral or skipped. It names what is
missing: no pull request, a head that is not pushed, checks still running,
or the checks that failed. The built-in workflow runs it on reviewing →
merge-ready, so no one is told a change is ready while its CI is red or
unfinished. Only a GitHub tracker can see pull requests; with any other
tracker the check says it was skipped.

Example: reviewing → merge-ready on a branch whose pull request has `test`
failed is refused with `pr-green: failed: test`.
Proven by: unit tests of the verdict, and a command test with a tracker
that reports check runs.

### B-PR-01 A change to code comes with a test that fails without it
`andon fails-first --base <ref> --code <glob>...` judges a pull request,
with or without an andon issue, so CI can require it. Code files are the
changed files matching a `--code` glob that are not tests; tests are the
changed files matching a `prove:` rule (andon.yaml's, or `--prove
'<glob>=<command>'`, which needs no andon.yaml). It passes when no code
file changed, or when the body in `PR_BODY` has a line
`No failing test needed: <why>`. Otherwise the pull request must add or
change a test; those tests, laid over the merge base, must fail, and at
the head they must pass. Each refusal says which of the three is missing
and how to fix it.

Example: a pull request that changes `impl/tax.go` and no test is refused
with `fails-first: impl/tax.go changed, but no test did`.
Proven by: command tests on a lab repository: a test that fails first, no
test, a test that already passes, a test that still fails, and the opt-out.
When `--pr <n>` is given, the opt-out is no longer a line the author
writes: it is a comment on the pull request from the person (andon.yaml's
`person_github`, or `--person`), typed on GitHub rather than posted
through an app, posted after the head was pushed, whose first line is
`/skip fails-first <why>` with a reason of three words or more. A
`No failing test needed:` line in the body is then ignored.

Example: with `--pr 40`, a body line `No failing test needed: refactor`
and no comment from the person, a pull request that changes a code file and
no test is still refused.
Proven by: command tests with a fake GitHub: the person's typed `/skip`
passes, a `/skip` posted through an app is refused, one posted before the
latest push is refused, and the body line alone is refused.

### B-PR-02 The rules of the factory change only with the person's approval
`andon pr-check --pr <n>` judges a pull request on GitHub without running
any of its code, so CI can run it from the base branch's copy of the
workflow (`workflow_run` or `issue_comment`, never `pull_request_target`,
which GitHub blocks in public repos) and require it on `main`. It refuses the pull
request when it changes a guarded file (andon's settings, `andon/**`,
`.githooks/**`, `.github/workflows/**` or `.claude/settings.json`) and
the person has not approved it: a comment from the person, typed on
GitHub rather than posted through an app, after the head was pushed,
whose first line is `/approve`. The time of the push is when GitHub
created the head commit's first check suite, which the author cannot set.
With `--status` it also sets the commit status `andon` on the head, so a
run started by a comment counts for the pull request. The repo and person
come from andon.yaml, or `--repo` and `--person` where there is none.

Example: a pull request that edits the workflow ci.yml under
.github/workflows, with no comment from the person, is refused with
"pr-check: .github/workflows/ci.yml is one of the person's files;
@dvhthomas approves this pull request with a /approve comment typed on
GitHub".
Proven by: unit tests of the decision (typed approval passes; through an
app, before the push, from someone else, or none is refused; no guarded
file passes) and a command test with a fake GitHub that sets the status.


### B-WORKFLOW-02 An issue finishes under the workflow it started with
When an issue is created, andon saves a copy of the repo's workflow in
the evidence store and records its fingerprint on the issue. Every move and
every audit of that issue uses that copy. Changing the workflow changes only
issues created afterwards. An issue from before this existed uses the
built-in workflow.

### B-CLI-01 Every command, argument, flag and variable explains itself
`andon help`, `andon <command> --help` and the guide print every
command's purpose, arguments, flags, environment variables and examples
from one table, and the CLI dispatches from that same table, so no command
exists without its documentation. A flag described in fewer than 15 words,
a command without an example, an example or synopsis naming a flag the
command does not have, or an environment variable read but not documented
fails a test. A wrong flag, a stray argument, a malformed issue number, or a
flag that takes one value given twice is an error that says what was
expected, not a silent default.


### B-CLI-02 A wrong call says how to fix it and changes nothing
Before a command runs, andon checks the call against the command table: an
unknown command or flag anywhere on the line, a flag that belongs to another
command, a missing or stray argument. It names the nearest command or flag,
or the commands a flag belongs to, ends with a `hint:` line saying what to
do, and exits 64 having run nothing. Findings from a check exit 1 with a
count per rule. No raw process output reaches the message; --verbose shows it.

### B-CLI-03 --verbose shows what ran, and nothing else changes
`-v`, `--verbose` (anywhere on the line) or ANDON_VERBOSE=1 print to stderr
where the settings came from, each process started with its folder, time and
outcome, and how long the command took. What the command prints on stdout,
and its exit status, are the same with or without it.
### B-AUDIT-01 Each issue's history replays through the graph
`andon audit` replays every issue from its start state: each event leaves
the state the last one entered, is a legal edge for its actor with the
evidence that edge needs (or a person's pull, or a recorded safety exit),
time never runs backwards, and the replay ends in the issue's state. Every
evidence hash is in the store and its bytes still match. Example: an issue
file edited by hand from `building` to `merge-ready` is reported as "ends in
merge-ready but its history ends in building".

### B-AUDIT-02 Every commit since adoption keeps the commit rules
`andon audit` re-checks each commit since `adopted_at`: it names a known
role, every file it changes is in that role's lane, and the lines it adds
hold no secret. A commit made with `--no-verify` is reported like any other.

### B-AUDIT-03 The audit runs without being asked
`andon verify` (what pre-push runs) includes the audit. Every agent move
audits that issue first and is refused on a finding; a person's move is not,
so the person can always pull the issue and fix it. In `andon verify`, a
finding about a commit already on the main branch (origin's copy, else the
local one) is shown but does not fail it: a push cannot change that history,
and it would otherwise block every branch. Likewise a finding about an issue
built on another branch, or not yet built on any, is shown but does not fail
it: only the issues whose recorded branch is the one being pushed block it
(an issue's own moves still audit it first).
`andon audit` still fails on all of them.

### B-GUARD-01 Agent harnesses can stop an edit before it happens
`andon guard` refuses, with exit status 2, a tool call that would change
the person's own files, write outside the agent's lane when its role is
known, or commit or push without the repo's git hooks. It reads paths as
arguments or a harness's tool call as JSON on stdin, and allows everything
outside an andon repo.
It also refuses an edit to git's own files under `.git/`.

### B-VERSION-01 The binary says which version it is
`andon version` and `--version` print the version as its tag is written
(v1.2.3), the same whether the binary came from a release or from
`go install ...@v1.2.3`; a release also names its commit. A build from a
checkout prints the commit it was built from. The guide names the version that printed it.

### B-SPECQ-01 A spec reaches the person only after it was questioned
specifying → spec-review is refused unless:

- the person answered at least `min_questions` (andon.yaml; default 3)
  questions, each recorded on the issue by `andon issue answer`
  (B-SPECQ-02), and the spec file's `## Questions` section (or
  `## Clarifications`, where a spec tool such as spec-kit's
  `/speckit.clarify` writes them) states the decision recorded with every
  answer, so a decision the person did not give does not count. andon checks
  the result, not the tool that asked;
- the spec does not name the person: andon.yaml's `person_github` login
  appears nowhere in it (I-PERSON-06);
- every item in the spec file has a line starting `Example:` (or a fenced
  block) with the exact input and the exact result or error, and a line
  starting `Proven by:` naming the evidence that will show it is met (a
  unit test, an end-to-end test at a named width, a golden output);
- each challenger role (by default architect, tester and reviewer;
  andon.yaml's `challengers` changes the list) has committed
  `specs/<NNN>-<slug>/challenges/<role>.md` in a commit of its own role,
  holding one or more points written `- <role>-<n>: <point>`; every point's
  name appears in the spec file; and every point written
  `- <role>-<n> (ask): <point>` has an answer the person gave to it;
- `## Must not break` lists the standing spec items the change could
  regress, each an ID the standing spec has and a test cites, or says
  `none: <reason of three or more words>`.

Each failing rule is named, so the pm knows what to add.

Example: a spec with no `## Questions` section is refused with
`spec: no ## Questions (or ## Clarifications) section: interview the person and state each decision`.
Proven by: unit tests of the readiness rules and a command test of the move.

### B-SPECQ-02 The person's answers are recorded, not retold
`andon issue answer N --question "<question>" --decision "<decision>"
[--point <role>-<n>]` records the person's answer on the issue, from their
words relayed with `--said -` (only with `person_confirm: agent`) or from
their comment on a GitHub issue with `--comment <URL>` (only by
`person_github`). `--decision` is required: one line that says what was
decided, as behaviour or future state, without naming or quoting the person.
The record holds the question, the decision, how the answer came, the point
it answers and a fingerprint (sha256) of the person's words; the words
themselves are never written to the tracker or the evidence (I-PERSON-06).

Example: `andon issue answer 12 --question "Round per line?" --decision "Tax
is rounded on each line, as on a printed receipt." --said -` with `per line,
like the receipt` on standard input records the question and the decision,
and the record does not contain `per line, like the receipt`.
Proven by: a command test on a local tracker.

### B-SPECQ-03 The person reads the spec where they approve it
When a move into an approval state (andon.yaml's `approvals`) hands over a
file, and the tracker keeps issues on GitHub, andon posts that file's text
on the issue in the same step, with the branch it is on and how to answer
(`/approve`, or `/revise` and a reason). The person can then approve from
the issue alone, without a copy that exists only in an agent's checkout.
A file over 60,000 characters is cut there, and the comment says so.

Example: specifying → spec-review with `--evidence specs/012-tax/spec.md`
posts a comment that starts `### Spec for review` and holds the spec's text.
Proven by: a command test with a tracker that records comments.

### B-ACCEPT-01 Acceptance tests come from the tester, before the code
After planning the issue goes to `accepting`, the tester's turn. The tester
writes, from the spec alone, tests that cite each of the issue's items and
commits them (`Role: tester`). accepting → building is refused unless every
item is cited by a test a tester commit wrote, and each item's own tests fail
on the branch as it is (B-PROOF-01, before only). building → accepting
(the developer, with a reason) sends back a test that is wrong.

Example: an item cited only by a test the developer committed is refused
with `B-X-01: no test from a tester commit cites it`.

### B-ACCEPT-02 The developer keeps the tester's tests
verifying → reviewing and reviewing → merge-ready are refused when a commit
of any role but the tester changes or deletes a file a tester commit wrote
earlier on the branch. The refusal names the commit and the file.

### B-PROOF-01 Each spec item is proven by its own tests, before and after
The issue's items are the standing spec items the branch adds or changes,
the item a bug was cited to, and the items of the spec the person approved.
For each, andon runs only the tests that cite it, with the commands
andon.yaml's `prove` gives for those files (`{files}` is the files, each as
`"$ANDON_ROOT/<path>"`; `{dirs}` is their folders as `./<dir>`), twice: on
the branch's starting point with the branch's tests laid over it, where they
must fail and the output must name one of the item's test files, and on the
branch's last commit, where they must pass. A citing file no `prove` rule
matches does not count. reviewing → merge-ready (check `proven`) is refused
unless every item holds.

Example: an item cited by an end-to-end test that the gate never runs is
proven only if a `prove` rule runs that file, and fails before, passes after.

### B-PROOF-02 The proof is of what the person approved
The approved items are those in the file the person was looking at when they
approved: the evidence of the last move into the approval state before their
last approval. An issue item whose text (whitespace aside) differs from the
approved one, an item added after approval, and an approved item the branch
does not have each fail the proof, until the person approves the spec again.

### B-PROOF-03 The proof is shown where the person looks
Every proof run is stored as evidence and recorded on the issue, with a note
`proof: <n> of <m> items proven at <tree>`. Its table (item, tests, as
approved, before, after) is printed, and on a GitHub tracker posted as a
comment on the issue. `andon proof` runs it for the branch without moving
anything, and `andon proof --issue N` adds the approval column.

### B-ESCAPE-01 Rework of fresh code is counted
`andon escapes` lists each change to the main branch, in `--since` (default
14 days), that rewrites lines another change put on main less than
`--window` (default 48h) before it, with both changes and the files, and
the share of changes that did so.

## Invariants

### I-SPEC-01 Unproven behaviour only shrinks
A branch may not leave an item unproven that was proven at its base, and an
item it adds must be cited by a test at its tip once the branch changes code.
A branch that only writes the spec (the plan the person reviews) may add
items with no test yet: their tests arrive with the build, on the branch
that changes code.

### I-CONC-01 Concurrent writers do not lose work
Many agents may create and move issues at once: every create gets its own ID,
no update is lost, and two identical moves serialize (the second is refused).

### I-LOOP-01 No endless loops
Every repetition ends on evidence or at a safety exit to a person: a rework
edge used more than twice, a build pass beyond five, or, when the repo sets
`failure_line` so failing tests are counted, a pass with failures that has no
fewer than the pass before it. Without it a failing pass counts as one
failure plus each check problem. The pass count starts again each
time the issue enters building, including when the person sends it back.
Only a person moves an issue out of `needs-person`, and gives a reason.

### I-PERSON-01 Person moves need a person
A person move needs the person to confirm it, the way andon.yaml's
`person_confirm` says:

- `dialog` (the default): a dialog raised by the system's own tool
  (osascript on macOS; zenity or kdialog on Linux with a display; PowerShell
  on Windows) names the move and asks the person to approve or cancel. With
  no such tool, or no display, andon asks at the terminal instead.
- `terminal`: andon asks at the terminal.
- `agent`: as `dialog`, and an agent may also make the move with the
  person's own words, relayed from its conversation with them (`--said`).

At the terminal the answer is one word, yes (or y), for every prompt andon
makes. `--said` in a repo whose setting is not `agent` is refused. Only when
testing andon itself, an ANDON_ACT_FOR_PERSON reason stands in for the
person. Relayed words are recorded on the event as a fingerprint (sha256), and
the move is shown as relayed by an agent without the words (I-PERSON-06);
testing reasons are recorded and shown. None of these proves who answered: relayed words
are a record an agent that lies can forge, and an agent that can click the
screen can click a dialog. A dialog is a speed bump; the terminal and the
record are what a person can check.

### B-GRAPH-10 One confirmation covers a chain of person moves
`andon issue move N STATE --as person --then STATE2 [--then STATE3]` makes
the moves in order with one confirmation, each with the same evidence. andon
checks that every move in the chain is allowed before it asks; a chain with a
move that is not allowed is refused whole, and nothing changes.

### I-INPUT-01 Free text andon records is bounded and inert
The person's relayed words (`--said`), reasons (`--reason`,
ANDON_ACT_FOR_PERSON) and issue titles are refused, with the rule they break
and nothing changed, when they are empty, not valid UTF-8, or hold a control
character other than a line break or tab, or a character that reorders how
text is shown (bidirectional controls). Relayed words and reasons are at most
2000 characters and may span lines; titles are one line of at most 200.
`--said -` and `--reason -` read the text from standard input, so no shell
quoting is needed. Wherever andon shows the text, it cannot change how
anything else is shown: the GitHub record keeps it inside JSON, the GitHub
status puts it in a code block that nothing in it can close, and the
terminal shows it on one line.

### I-PERSON-02 Person commits to andon's settings need a person
A commit marked `Role: person` that changes andon.yaml, andon.json,
andon/** or .githooks/** needs the person to confirm it, in a dialog or at
the terminal, as for a person move; `person_confirm: agent` never applies
here, and no variable gets an agent past it, so an agent cannot switch the
setting on for itself. The hook marks the commit
`Person-Confirmed:`, and the audit reports every person commit to those files
since adoption without the mark: one that skipped the hook, or was amended
with nothing new staged (git does not tell the hook it is an amend).

### I-PERSON-03 The person can confirm a move with a comment on the issue
With `person_github: <login>` and a GitHub tracker, whatever
`person_confirm` says, `andon issue move N STATE --as person --comment <ID
or URL>` makes
the person's move when andon reads that comment from GitHub and finds it:
written by that login (any letter case), on issue N, after the issue's
latest andon record, with a first line that starts `/approve` for a move on
or `/revise <reason of three words or more>` for a move back (the reason is
then the move's). Anything else is refused and nothing changes, e.g.
`comment ... is by @mallory; only @dvhthomas, the person named in
andon.yaml, confirms a person move`. The comment's link is recorded on the
move as `/approve by @login: <url>` and shown in `issue show` and the
issue's description; one posted through an app (an agent's) adds
`(posted through the <app> app, relayed for the person)`. A comment
written before the last move confirms nothing, so no comment confirms two
moves. So a repo with `person_confirm: agent` takes the person's words
relayed from a chat (`--said`) and their comments on the issue alike.
Without person_github, `--comment` is refused. The issue's description
tells the person they can comment `/approve` or `/revise <reason>`.
person_github must be a GitHub login, and needs a GitHub tracker;
`person_confirm: github` (comments only, besides the dialog) without it is
refused when andon.yaml is read.

### I-PERSON-05 andon picks up the person's comment by itself
When an issue waits on the person and andon.yaml names `person_github`,
`andon issue brief N` looks on the GitHub issue for that login's newest
comment since the issue's latest andon record whose first line starts
`/approve` or `/revise`. If there is one, andon makes the move it asks for,
with every check of `--comment` (I-PERSON-03), says so, and briefs the role
whose turn it is next. `/approve` takes the state's one forward move and
`/revise` its one move back; where a state has more than one, andon does
not guess and says which move to make by hand. So the person can approve
from anywhere and the next agent that runs andon carries on, with nothing
else watching the issue.

### I-PERSON-06 What andon writes in public describes decisions, not the person
Issues, records, statuses and the specs andon posts are often public. Nothing
andon writes there names the person or quotes their words: an answer is
recorded as its question and decision (B-SPECQ-02), relayed words as a
fingerprint (I-PERSON-01), and a spec that names `person_github` is refused
(B-SPECQ-01). The pm's instructions say to write decisions as behaviour,
decisions still to make and future state, never "<name> said". A comment the
person writes on the issue themselves is theirs and stays as they wrote it.

Example: after `andon issue move 7 approved --as person --said "yes, ship
it"`, neither the issue's status nor its record contains `yes, ship it`; the
status says the move was relayed by an agent.
Proven by: a status test, a command test of `issue answer`, and a readiness
test of a spec that names the person.

### I-PERSON-04 The person can confirm a move in the harness's own prompt
When `andon guard --json` reads a shell tool call that runs `andon issue
move ... --as person`, and the harness's `permission_mode` is one that asks
the person (`default`, `acceptEdits` or `plan`), it answers with the
harness's `ask` decision, naming the move, so the harness shows the person
the exact command to allow or refuse. It also leaves a one-time pass for
that command's exact arguments in the repo's git directory
(`andon/harness-pass`). andon then makes the person move with no dialog and
no terminal when the pass matches its own arguments and is less than ten
minutes old, removes it, and records the move as `in the harness's
permission prompt (<mode> mode)`, shown in `issue show` and the issue's
description. Every other tool call guard reads removes the pass first, so
a refused prompt leaves nothing behind. Guard refuses, rather than asks, a
person move in any other mode (`auto`, `dontAsk`, `bypassPermissions`, or
none given), one written with variables, substitutions or redirections it
cannot read, and any shell command that names the pass file. This needs no
setting. Like the dialog it is a speed bump: an agent that writes the pass
some way guard cannot see can forge it.

### I-INPUT-02 A confirmation dialog shows its question as data
The question in a confirmation dialog, which names the issue's title, is
handed to the system's tool as an argument or variable, never as part of the
script it runs, so no title can make the tool do anything but ask. It is one
line of at most 300 characters.

### I-FAST-01 A command's cost does not grow with the repo
Each command starts the same number of git processes however many files and
commits the repo has: git lists and searches the tree in one call, and reads
a branch's commits in one call, rather than andon opening files or commits one by one.

### I-FAST-02 Listing GitHub issues does not grow with the repo's history
Listing a GitHub tracker's issues takes the same few gh calls however many
issues and pull requests the repo has, plus the reads of andon's own issues:
it never looks up the repo's other issues one by one.

### I-GATE-01 Gate evidence proves exactly one tree
The gate refuses an uncommitted working tree. Evidence for an older tree, or a
hand-written claim with no recorded pass, does not verify.

## Judged by a person

### J-MSG-01 Error messages tell the reader what to do next
