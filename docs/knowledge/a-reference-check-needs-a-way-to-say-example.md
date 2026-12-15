---
title: A doc-reference check needs explicit ways to say "this is an example, not a claim"
status: current
updated: 2026-12-15
applies_to:
  - internal/check/rules.go
  - docs/**/*.md
symptoms:
  - andon check reports a path that was only ever an example
  - a test fixture's text is reported as a spec citation
  - a template AGENTS.md is reported as an unlisted nested file
verified_by: 'internal/check/check_test.go TestOnlyTextThatNamesThisRepoIsAPathClaim, TestPlaceholdersInAngleBracketsAreNotReferences, TestSpecLikeTextInsideTestDataIsNotACitation, TestIgnoredPathsAreNotPartOfTheRepoDescription'
---

# A doc-reference check needs explicit ways to say "this is an example"

**The lesson.** A few conventions keep the check honest without weakening it:
a repo path in `code` is a claim it exists; a pattern is written with an
`<placeholder>`; a citation is a comment line, not any text; templates and
fixtures are listed in `ignore`.

**Why it bites.** The first run of `andon check` on andon's own repo
reported 13 problems, none of them real drift: example paths in the spec and
process docs, spec-like strings inside a test fixture, and the scaffold's
template `AGENTS.md`. A check with that much noise gets switched off, which is
the likely fate of any reference lint that cannot tell an example from a claim.

**What to do.** Write example paths with `<placeholder>` or without code
formatting. Add template and fixture folders to `ignore` in `andon.yaml`.
Never loosen the reference rule itself to quiet an example.

**The one deliberate exception (2026-12-15).** On a real repo the rule was
wrong far more often than right: adopting CalcMark Web gave 1,791 reference
findings, nearly all Go import paths, MIME types, platform names, prose such
as `if/else`, and file names given without their folder. So text in `code`
now counts as a repo path only when its first folder is a top-level file or
folder of the repo, it starts with ./ or ../, or it is a bare file name,
which is found anywhere. That is a change to what a claim is, not a way to
quiet an example: a moved file under a real folder is still caught.
