# {{name}}

Read this first. It is the only file every session loads, so it stays short:
an index of where things are and the few rules that apply everywhere.

If you were given an issue number, run `andon issue brief <N>` and follow it
before anything else. `andon guide` explains the whole process.

{{person_rule}}

## Where things are

- What the product must do today: `SPEC.md`. Behaviours (B-), invariants (I-),
  and things a person judges (J-, which no test proves and `andon spec`
  does not list). Change it first; code follows.
- One change in progress: `specs/` (one folder per feature: spec, plan, tasks).
- Standing principles: `.specify/memory/constitution.md`.
- Findings, matched by the files you touch or the symptom you see: `docs/knowledge/`.
- Decisions, dated: `docs/adr/`.
- How to run and operate it: `docs/ops/`.
- How this repo describes itself to andon: `andon.yaml` (its checks,
  roles and workflow), and each role's instructions in `andon/roles/`.

## Nested AGENTS.md files

None yet. Each one is listed here, one line each.

## Rules for every change

1. The gate is the declared command in `andon.yaml`. `andon gate` runs it
   once per committed tree. `andon spec` shows which spec items are proven.
2. A test cites the spec item it proves with `spec: <ID>`.
3. Every commit carries `Role: <role>`. A branch that changes code carries
   `Learned: <path of the note, decision or runbook it added>`, or the ID of
   the spec item it wrote when what it learned is a rule the product must
   follow (`Learned: B-...`, proven by a test), or `Learned: none — <reason>`.
4. Before editing, run `andon context <paths>` for the files you are about
   to touch, and read what it lists.
