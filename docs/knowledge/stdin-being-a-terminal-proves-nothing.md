---
title: "Is stdin a terminal?" does not tell a person from an agent
status: current
updated: 2026-12-13
applies_to:
  - cmd/andon/main.go
symptoms:
  - an agent's person move is accepted
  - a confirmation prompt is answered by a pipe
verified_by: 'main_test.go TestAPersonMoveWithoutATerminalIsRefused'
---

# Checking stdin does not tell a person from an agent

**The lesson.** `/dev/null` is a character device, so a "stdin is a terminal"
check passes for an agent whose stdin is `/dev/null`, and a pipe can answer
any prompt read from stdin. Read the confirmation from `/dev/tty`: a process
without a controlling terminal cannot open it.

**Why it bites.** The first person-move guard checked `os.Stdin` and was
weaker than it looked; writing its test exposed it.

**What it still does not stop.** An agent that allocates a pseudo-terminal
(`script`, `expect`) can open `/dev/tty`. On one machine, an agent with your
shell can do what you can. Real separation is the hosted tracker's
permissions: the agent's token cannot approve or merge, and your account can.
