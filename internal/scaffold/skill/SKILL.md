---
name: andon
description: Use in a repo that has an andon.yaml whenever you are given an issue number, asked to build, fix, specify, test or review something, or asked where work stands. andon runs the work through roles and the person, and enforces the process.
---

# andon

This repo runs its work through `andon`. The rules live in the repo, not in
this skill: read them there.

1. Read `AGENTS.md` at the repo's root. It says what the person decides and
   what you run for them.
2. Given an issue number, run `andon issue brief <N>` and follow it before
   anything else. It says which role you are, where to work, and what to do.
3. With no issue, run `andon issue list` to see where work stands, and
   `andon guide` to learn the whole process.
4. When `andon` refuses something, read its message: it says what is
   missing. Never work around a refusal.
