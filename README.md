# andon

Named for the andon cord on a factory line: when something is wrong, the
line stops and a person decides. The command is `andon`.

A command-line tool that runs software work through role agents (PM,
architect, developer, tester, reviewer) and a person, and enforces the
process instead of describing it. Any agent or tool can take part: the rules
live in the repo and in this binary, not in one agent's settings.

- Work moves through a graph of states, one legal move at a time, each with
  evidence andon checks.
- Tests must fail without the code change before building ends.
- Commits stay in each role's lane and carry no credentials.
- An audit re-checks every commit and every issue's history, so a rule
  skipped once is still found.
- Lessons and decisions have a checked format, so they are found next time.

Install: `brew install dvhthomas/tap/andon` (macOS, Linux), download
`andon` from the [releases](https://github.com/dvhthomas/andon/releases), or
`go install github.com/dvhthomas/andon/cmd/andon@latest`.

Start here:

- `andon guide`: the whole process, printed from the rules it enforces.
- `docs/setup.md`: install, a new project, an existing project, several repos.
- `SPEC.md`: what the tool must do; every item is proven by a test.

License: MIT.
