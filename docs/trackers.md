# Trackers: where issues live, and how to work with each

An issue tracker holds andon's issues. There are two, and the
`tracker` setting in `andon.yaml` picks one; the environment variable
`ANDON_TRACKER` overrides it for one shell. **Agents use the same
`andon issue` commands with both.** Andon is the only thing that
writes to the tracker. It checks every move against the workflow (printed by
`andon guide`), and `andon audit` reports anything changed around it.

The rule for agents, whichever tracker you use:

> Create, move and read issues only with `andon issue ...`. Never edit an
> issue's file, label, state or comments with another tool (`gh`, the GitHub
> website, an editor). A move andon refuses is an answer, not an
> obstacle: supply what it asks for, or stop and report.

## The commands (both trackers)

```text
andon issue new --as pm --type feature "Divide by zero is a line error"
andon issue new --as tester --type bug --blocked-by 4 "Totals drift after undo"
andon issue new --as architect --type task --parent 7 "Split the parser package"

andon issue list                     # every issue, one line each
andon issue ready                    # open issues, by the role that acts next
andon issue show 12                  # one issue and its whole history
andon issue brief 12                 # the instructions for whoever acts next

andon issue move 12 specifying --as pm
andon issue move 12 spec-review --as pm --evidence specs/012/spec.md
andon issue move 12 cited --as tester --evidence repro.txt
andon issue move 12 approved --as pm --spec B-EVAL-03
andon issue move 12 building --as architect --reason "plan is in the spec"
andon gate --issue 12 --as developer --out gate.txt       # records a build pass
andon issue move 12 verifying --as developer --evidence gate.txt

andon audit                          # check every issue and commit
```

Which moves exist, who makes them and what evidence each needs is in
`andon guide`; it is generated from the rules, so it is always current.

## Local folder

```yaml
# andon.yaml: leave tracker out for .git/andon/issues (every worktree shares it),
# or name a folder outside the repo, e.g. to share one tracker across repos:
tracker: "/Users/me/work/my-app-issues"
```

- Each issue is one JSON file, named by its number (0001.json, ...). Every write
  takes a lock, re-reads the issue, and replaces the file whole, so agents
  working at once cannot overwrite each other.
- Evidence files are stored by their hash in `.git/andon/evidence` (or
  `evidence/` in a tracker folder you named, or `ANDON_EVIDENCE`). The issue
  records the hash, so a changed or missing file is found by the audit.
- Visible only on this machine.

## GitHub Issues

```yaml
# andon.yaml; `andon init` proposes this when origin is on github.com
tracker: "github:OWNER/REPO"
```

`gh auth status` must show gh logged in.

andon talks to GitHub only through `gh api`, GitHub's REST API. Agent
sandboxes that refuse gh's other commands (`gh issue`, `gh pr`) still allow
it, so cloud agents can file and move issues too.

What andon writes, so you can read it on GitHub:

| On GitHub | Means |
|---|---|
| label `andon` | andon manages this issue |
| label `andon:<state>`, e.g. `andon:building` | the issue's state; exactly one at a time |
| a comment starting **andon record N** | andon's full record after change N: state, history, evidence hashes. The latest record *is* the issue; earlier ones are its history |
| "blocked by" and sub-issue links | `--blocked-by` and `--parent`, as GitHub's own dependencies |
| closed | the issue is `done` |
| the issue's description | who it waits on (you, an agent role, or nobody), what its state means, its last move and, when it waits on you, the command for each choice. andon rewrites it on every change; the audit does not check it |

Andon creates the labels the first time it needs them.

What the audit reports on GitHub, besides the checks it makes on every
tracker:

- a record comment that was edited, or one that is missing from the sequence;
- a `andon:<state>` label added that the records never moved the issue to;
- a state label other than the record's, or an issue open or closed against
  its state.

Two agents moving the same issue at once: the second is refused with
"changed while this move was being made; run it again". Run it again; it
re-reads the issue first.

Evidence stays in `.git/andon/evidence` on the machine that recorded it. To
audit from another machine, set `ANDON_EVIDENCE` to a shared folder (a synced
folder works) on both, otherwise the audit reports the evidence as missing.

### What not to do on GitHub

Each of these is a change around andon; the audit reports it, and 
andon refuses agent moves on an issue whose record does not hold up:

- `gh issue edit N --add-label andon:merge-ready` (or any `andon:` label)
- `gh issue close N` / `gh issue reopen N`
- editing or deleting a **andon record** comment
- `gh issue create` for work andon tracks: use `andon issue new`, which also
  warns when a similar open issue exists

### Approving with a comment

With `person_github: <your login>` in andon.yaml (and a GitHub tracker),
whatever `person_confirm` says, you can make your move on the issue itself: comment `/approve`
to move it on, or `/revise <reason>` to send it back. The comment changes
nothing by itself: the next agent that runs `andon issue brief N` finds
it, andon checks it on GitHub, records the move and briefs the next role.
An agent can also make the move directly with `andon issue move N STATE
--as person --comment <its URL>`. Nothing needs to watch the issue.

To have an agent start as soon as you comment, rather than the next time
one runs, run `andon watch` once. It writes andon-watch.yml in the repo's
GitHub workflows folder, a GitHub Actions workflow that runs only on your own `/approve` or
`/revise` comments and has an agent run `andon issue brief N` and carry on,
and stores the agent's token as a repository secret with `gh secret set`.
The workflow signs in with either a token from `claude setup-token` or an
Anthropic API key; with no terminal to hand, make a key in a browser and add
it as `ANTHROPIC_API_KEY` on the repo's Actions secrets page.
The workflow installs the andon version that wrote it; run `andon watch` again
after deleting the file to move it to a newer one. Commit the workflow to the
main branch. It is optional; delete the file to
stop it. You can comment
from github.com, the mobile app, Slack's GitHub app, or `gh`. If you ask an
agent in chat to approve, it posts the comment for you; GitHub marks it as
posted through the agent's app, and the record says it was relayed. With
`person_confirm: agent` as well, an agent can instead relay what you said
in chat with `--said`, so you approve whichever way is to hand.

When a pull request that says `Closes #N` merges, GitHub closes the issue;
the next `andon issue brief N` records that as the move to done, with the pull
request as its evidence, so nobody moves it by hand.

Ordinary comments are fine: people and agents may discuss an issue in
comments; andon reads only its own records.

To correct a mistake, a person pulls the issue aside with
`andon issue move N needs-person --as person --reason "..."`.
