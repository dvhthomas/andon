# Trackers: where issues live, and how to work with each

An issue tracker holds andon's issues. There are two, and you pick one
with the environment variable `ANDON_TRACKER`. **Agents use the same
`adn issue` commands with both.** Andon is the only thing that
writes to the tracker. It checks every move against the workflow (printed by
`adn guide`), and `adn audit` reports anything changed around it.

The rule for agents, whichever tracker you use:

> Create, move and read issues only with `adn issue ...`. Never edit an
> issue's file, label, state or comments with another tool (`gh`, the GitHub
> website, an editor). A move andon refuses is an answer, not an
> obstacle: supply what it asks for, or stop and report.

## The commands (both trackers)

```text
adn issue new --as pm --type feature "Divide by zero is a line error"
adn issue new --as tester --type bug --blocked-by 4 "Totals drift after undo"
adn issue new --as architect --type task --parent 7 "Split the parser package"

adn issue list                     # every issue, one line each
adn issue ready                    # open issues, by the role that acts next
adn issue show 12                  # one issue and its whole history
adn issue brief 12                 # the instructions for whoever acts next

adn issue move 12 specifying --as pm
adn issue move 12 spec-review --as pm --evidence specs/012/spec.md
adn issue move 12 cited --as tester --evidence repro.txt
adn issue move 12 approved --as pm --spec B-EVAL-03
adn issue move 12 building --as architect --reason "plan is in the spec"
adn gate --issue 12 --as developer --out gate.txt       # records a build pass
adn issue move 12 verifying --as developer --evidence gate.txt

adn audit                          # check every issue and commit
```

Which moves exist, who makes them and what evidence each needs is in
`adn guide`; it is generated from the rules, so it is always current.

## Local folder

```text
export ANDON_TRACKER="$HOME/work/my-app-issues"
export ANDON_EVIDENCE="$HOME/work/my-app-issues/evidence"   # optional; this is the default
```

- Each issue is one JSON file, named by its number (0001.json, ...). Every write
  takes a lock, re-reads the issue, and replaces the file whole, so agents
  working at once cannot overwrite each other.
- Evidence files are stored by their hash in `ANDON_EVIDENCE`. The issue
  records the hash, so a changed or missing file is found by the audit.
- Visible only on this machine.

## GitHub Issues

```text
export ANDON_TRACKER="github:OWNER/REPO"
export ANDON_EVIDENCE="$HOME/work/my-app-evidence"   # required
gh auth status                                          # gh must be logged in
```

`gh` 2.94 or newer is needed, for issue dependencies and sub-issues.

What andon writes, so you can read it on GitHub:

| On GitHub | Means |
|---|---|
| label `adn` | andon manages this issue |
| label `adn:<state>`, e.g. `adn:building` | the issue's state; exactly one at a time |
| a comment starting **andon record N** | andon's full record after change N: state, history, evidence hashes. The latest record *is* the issue; earlier ones are its history |
| "blocked by" and sub-issue links | `--blocked-by` and `--parent`, as GitHub's own dependencies |
| closed | the issue is `done` |

Andon creates the labels the first time it needs them.

What the audit reports on GitHub, besides the checks it makes on every
tracker:

- a record comment that was edited, or one that is missing from the sequence;
- a `adn:<state>` label added that the records never moved the issue to;
- a state label other than the record's, or an issue open or closed against
  its state.

Two agents moving the same issue at once: the second is refused with
"changed while this move was being made; run it again". Run it again; it
re-reads the issue first.

Evidence stays in `ANDON_EVIDENCE` on the machine that recorded it. To audit
from another machine, that folder must be shared (a synced folder works),
otherwise the audit reports the evidence as missing.

### What not to do on GitHub

Each of these is a change around andon; the audit reports it, and 
andon refuses agent moves on an issue whose record does not hold up:

- `gh issue edit N --add-label andon:merge-ready` (or any `adn:` label)
- `gh issue close N` / `gh issue reopen N`
- editing or deleting a **andon record** comment
- `gh issue create` for work andon tracks: use `adn issue new`, which also
  warns when a similar open issue exists

Ordinary comments are fine: people and agents may discuss an issue in
comments; andon reads only its own records.

To correct a mistake, a person pulls the issue aside with
`adn issue move N needs-person --as person --reason "..."`.
