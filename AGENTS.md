# andon

The process, not any product. Products describe themselves in their own repos
(`andon.yaml`, `AGENTS.md`, `SPEC.md`); this repo holds the tool that checks
them and the procedures every role follows.

If you were given an issue number, run `andon issue brief <N>` and follow it
before anything else. `andon guide` explains the whole process.

## Where things are

- Installing and adopting andon: `docs/setup.md`. Trackers (local
  folder, GitHub) and their exact commands: `docs/trackers.md`. Releasing it:
  `docs/ops/release.md`.
- What the tool must do: `SPEC.md`.
- Roles, the workflow graph, and when to stop: `andon guide` (source:
  `docs/process/guide.md`, tables filled from the code).
- Reconcile and record what was learned, the step no change skips: `docs/process/learned.md`.
- Findings about andon itself: `docs/knowledge/`. Decisions: `docs/adr/`.
- Built-in instructions for each role, embedded in the binary: `roles/`.
- The workflow graph as data: `internal/tracker/graph.go`.
- Role lanes as data: `internal/branch/branch.go`.

## Rules

1. Gate: `andon gate` (declared in `andon.yaml`).
2. Nothing here depends on one agent or tool. Agent-specific adapters, if any,
   live outside the core and only call the binary.
3. Lab only: no remotes, no pushes, no hosted issues. The tracker is a local
   folder: by default `.git/andon/issues`, or the one `ANDON_TRACKER` names.
