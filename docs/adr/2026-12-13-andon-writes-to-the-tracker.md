---
status: accepted
---

# Andon writes to the tracker; agents never do

**Context.** Issues live in a local folder today. A hosted tracker (GitHub
Issues first) is needed so the person can approve and merge from anywhere and
an agent's login cannot. If agents changed issue states with the tracker's
own CLI (`gh issue edit`), every rule andon checks at a move would be
skipped, and only an after-the-fact audit could notice.

**Decision.** Andon is the only writer of issue state. Each tracker is a
backend behind one interface in andon (local folder, GitHub, others
later); `andon issue move` checks the move and then writes it to the
backend. Agents use `andon`, not the tracker's CLI. The audit reads the
backend's own history (for GitHub, the issue timeline) and reports any state
change andon did not make.

**Rejected.**
- Labels as the record, changed by agents with `gh`, checked afterwards by
  the audit: the rules would hold only after the fact.
- Backends as separately loaded plugins: Go plugins are fragile across
  builds; a backend is a package compiled into the binary.

**Cost.** Each backend must map the graph's states, evidence and blockers onto
its tracker (for GitHub: labels or a field for state, comments for evidence,
`gh issue edit --add-blocked-by` for blockers, which needs gh 2.94 or later),
and the audit needs each backend's history.
