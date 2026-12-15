# knowledge

Findings: what someone learned the hard way, so the next person or agent does
not. One finding per file, named for the finding (`<slug>.md`). `andon check`
enforces this format.

Before writing a spec, a plan or a fix, search these by `symptoms` (what you
are seeing) and `applies_to` (what you are touching). `andon context <paths>`
lists the ones whose `applies_to` matches.

## Format

- `title`: the finding as a sentence.
- `status`: `current`, or `retired` once it no longer holds.
- `updated`: the date it was last confirmed, `YYYY-MM-DD`.
- `applies_to`: the paths it is about, as globs. Each must match a file.
- `symptoms`: what someone sees when they are about to repeat the mistake.
- `verified_by`: the test or check that fails if the finding stops holding.
- The body has a paragraph starting `**The lesson.**`: what to do differently.

## Example

```markdown
---
title: The root AGENTS.md is loaded by every session, so every line costs
status: current
updated: 2026-01-15
applies_to:
  - AGENTS.md
symptoms:
  - agents skim or ignore AGENTS.md
  - a rule was added to AGENTS.md for one directory
verified_by: andon check (caps the root AGENTS.md)
---

# Every line in the root AGENTS.md costs every session

**The lesson.** Put a rule for one directory in that directory's AGENTS.md,
and a finding here. The root file is an index plus rules for every change.

**Why it bites.** A long root file is read less carefully, so the rules that
matter most are the ones missed.
```
