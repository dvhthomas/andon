---
status: accepted
---

# Tests are known by their commit, and red by the exit status

**Context.** Andon asked each repo for file patterns: which paths are code
(`implementation`) and which are tests (`tests`), plus a `failure_line`
matching the line a failing test prints, with a Go default. Adopting a
repo that is mostly TypeScript and Svelte (CalcMark Web) needed eight
hand-written patterns, and its vitest failures would have been labelled
"unconfirmed". Andon was learning each language to check evidence that
does not depend on language.

**Decision.** No setting says which files are code or tests.
- Code is every file except Markdown, andon's own settings and ignored
  paths. A change to code needs the `Spec:` and `Compound:` decisions.
- The branch's tests are the code files of its first commit that changes
  code, which holds the failing tests on their own, and of every tester
  commit. The red check lays them over the merge-base and the `red`
  commands must exit with a failure there.
- The exit status decides. `failure_line` is optional: with it, failing
  passes are counted case by case and the build stops early when the count
  does not fall; without it, the pass cap is the safety exit.
- An `andon.yaml` that still lists `implementation` or `tests` loads; they
  are unused.

**Rejected.**
- Keeping the patterns and proposing them at init: andon would still carry
  per-language knowledge, and a wrong pattern silently weakens the checks.
- Trusting a test-run output file the agent supplies: the agent could
  write it. Andon runs the tests itself.
- Running the tests at the first commit as committed instead of laying the
  current tests over the base: a test weakened after that commit would
  still count.

**Consequences.** Tests must be committed on their own before the code
(the developer's instructions already said to record the failing tests as
the first pass). A tester's lane is no longer limited by file names; a
tester who commits the fix is caught by the red check, since the tests then
pass without the developer's code. A compile failure of the new tests on
the old code counts as red.
