# adr

Decisions that bind future work, one per file, named
`YYYY-MM-DD-<slug>.md` for the day it was decided. `andon check` enforces
this format.

Before choosing how to build something, read the accepted decisions it
touches. Do not edit an accepted decision to change it: write a new one, then
mark the old one `superseded` and name the new file in `superseded_by`.

## Format

- `status`: `accepted`, or `superseded`.
- `superseded_by`: when superseded, the file name of the decision that
  replaced it. It must exist here.
- The body: the context, the decision, the alternatives rejected and why, and
  what it costs.

## Example

```markdown
---
status: accepted
---

# Store documents in SQLite in personal mode

**Context.** The app must start with zero configuration.

**Decision.** One SQLite file in the data directory.

**Rejected.** Postgres everywhere: needs a server before the first run.

**Cost.** Two storage paths to test.
```
