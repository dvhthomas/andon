# Reconcile and compound

Every change ends here. `adn branch` fails a branch that changes code and
skips it.

## 1. Reconcile

Run `adn check`. It fails if a doc names a file that is gone, a note
applies to nothing, a spec item has no test, or always-loaded context is over
its cap. Fix the doc, not the check.

## 2. Mine three sources

- This session: decisions made, alternatives rejected, things diagnosed, rules
  the person stated, and time lost to something that was knowable.
- `git log` since the newest record.
- Any agent's private memory: promote what matters into the repo.

## 3. Keep only what earns it

Not derivable from the code, likely to recur, and changes what the next
person or agent does. If it can be a check, write the check; the record says
why the check exists.

## 4. Route by retrieval cost

| You have | Home | Read when |
|---|---|---|
| a choice, now binding | `docs/adr/<date>-<slug>.md` | the question comes back |
| a finding | `docs/knowledge/<slug>.md`, with `applies_to` and `symptoms` | you touch those paths or see that symptom |
| a rule every session needs | one line in `AGENTS.md` | always (costly; earn it) |
| a constraint for one directory | that directory's `AGENTS.md` (capped) | you work there |
| how to run or operate | `docs/ops/` | you run or operate it |

## 5. Declare

Add a trailer to the branch: `Compound: <path>` or `Compound: none — <reason>`.
