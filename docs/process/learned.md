# Reconcile and record what was learned

Every change ends here. `andon branch` fails a branch that changes code and
skips it.

## 1. Reconcile

Run `andon check`. It fails if a doc names a file that is gone, a note
applies to nothing, a spec item has no test, or a nested `AGENTS.md` is not
listed in the root one. Fix the doc, not the check.

## 2. Mine three sources

- This session: decisions made, alternatives rejected, things diagnosed, rules
  the person stated, and time lost to something that was knowable.
- `git log` since the newest record.
- Any agent's private memory: promote what matters into the repo.

## 3. Keep only what earns it

Not derivable from the code, likely to recur, and changes what the next
person or agent does. If it can be a check, write the check; the record says
why the check exists. If it is a rule the product must follow, it
goes into the spec as an item with a test, so it stays proven.

## 4. Route by retrieval cost

| You have | Home | Read when |
|---|---|---|
| a rule the product must follow | an item in the standing spec, cited by a test | always: the spec is what the product must do |
| a choice, now binding | `docs/adr/<date>-<slug>.md` | the question comes back |
| a finding | `docs/knowledge/<slug>.md`, with `applies_to` and `symptoms` | you touch those paths or see that symptom |
| a rule every session needs | one line in `AGENTS.md` | always (costly; earn it) |
| a constraint for one directory | that directory's `AGENTS.md` | you work there |
| how to run or operate | `docs/ops/` | you run or operate it |

## 5. Declare

Add a trailer to the branch: `Learned: <path>`, `Learned: <spec ID>` for a
rule written into the spec and proven by a test, or `Learned: none — <reason>`.
