# Roles and the workflow graph

Run `andon guide`. It prints the roles, their lanes, every legal move with
its evidence, and the caps, from the same data andon enforces: the
repo's `andon.yaml`, or the built-in workflow
(`internal/tracker/workflow.go`) and roles (`internal/branch/branch.go`). A hand-written
copy here drifted within a day, so there is none.

The built-in instructions for each role are in
internal/scaffold/templates/andon/roles/; `andon init` copies them into
a new repo, and `andon issue brief <N>` prints the repo's copy with the
issue.
