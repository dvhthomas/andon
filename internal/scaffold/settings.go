package scaffold

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dvhthomas/andon"
	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/tracker"
)

// RolesDir is where init writes each role's instructions in a repo. Andon's
// own repo keeps the originals in its top-level roles/.
const RolesDir = "andon/roles"

// BuiltinRole returns the instructions built into andon for a role,
// or for "common", the ones every role shares.
func BuiltinRole(name string) ([]byte, error) {
	return andon.Roles.ReadFile("roles/" + name + ".md")
}

// q quotes a string for YAML. JSON strings are valid YAML, and quoting every
// value keeps patterns like `**` and commands with `|` from being misread.
func q(s string) string {
	raw, _ := json.Marshal(s) // a string always marshals
	return string(raw)
}

// list renders patterns as a YAML list, each once, in their first order.
func list(v []string) string {
	var quoted []string
	seen := map[string]bool{}
	for _, s := range v {
		if !seen[s] {
			seen[s] = true
			quoted = append(quoted, q(s))
		}
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// settings renders andon.yaml: the repo's own choices, then the built-in
// roles and workflow spelled out, each key explained, ready to edit.
func settings(cfg config.Config) []byte {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	line("# andon.yaml: this repo's settings for andon.")
	line("#")
	line("# It belongs to the person: no agent may change it (the commit hook refuses).")
	line("# `andon guide` explains every part; `andon check` reads it and says what")
	line("# is wrong. An unknown key is an error, so a typo cannot be silently ignored.")
	line("")
	line("# The repo's name. Issues record it, so they can be told apart.")
	line("name: %s", q(cfg.Name))
	line("")
	line("# The gate: commands that must all pass, run in order by `andon gate`.")
	line("gate:")
	for _, c := range cfg.Gate {
		line("  - %s", q(c))
	}
	if cfg.Main != "" && cfg.Main != "main" {
		line("")
		line("# The branch finished work is merged into.")
		line("main: %s", q(cfg.Main))
	}
	line("")
	line("# Where issues are kept. github:OWNER/REPO keeps them as GitHub Issues,")
	line("# through the gh command, which must be logged in. A folder path keeps each")
	line("# issue as a JSON file there. Left out, issues are kept in .git/andon/issues,")
	line("# which every worktree of this clone shares and git never commits.")
	line("# ANDON_TRACKER overrides it for one shell. Evidence files go in")
	line("# .git/andon/evidence unless ANDON_EVIDENCE names another folder.")
	if cfg.Tracker != "" {
		line("tracker: %s", q(cfg.Tracker))
	} else {
		line("# tracker: \"github:OWNER/REPO\"")
	}
	if cfg.AdoptedAt != "" {
		line("")
		line("# The commit this repo adopted andon at. Commits before it are not")
		line("# judged by andon's rules.")
		line("adopted_at: %s", q(cfg.AdoptedAt))
	}
	line("")
	line("# The commands the red check runs. On a branch, the tests are whatever the")
	line("# tester committed, in any language; the red check lays them over the code")
	line("# from before the change and runs these, which must exit with a failure.")
	line("# Leave it out to use the gate; set it when the gate does more than run")
	line("# tests (lint, format), so a lint failure is not taken for a failing test.")
	if len(cfg.Red) > 0 {
		line("red:")
		for _, c := range cfg.Red {
			line("  - %s", q(c))
		}
	} else {
		line("# red: [\"go test ./...\"]")
	}
	line("")
	line("# Optional: a regular expression (Go syntax) matching the line one failing")
	line("# test prints, such as \"(?m)^--- FAIL\" for Go or \"(?m)^not ok \" for TAP.")
	line("# With it, a failing gate pass counts its failing tests and the build stops")
	line("# early when the count stops falling. Without it, a failing pass counts as")
	line("# one failure and only the pass cap stops the build.")
	if cfg.FailureLine != "" {
		line("failure_line: %s", q(cfg.FailureLine))
	} else {
		line("# failure_line: \"\"")
	}
	line("")
	line("# How the person confirms their own moves (approving a spec, merging):")
	line("#   dialog    a dialog from the system's own tool (osascript, zenity or")
	line("#             kdialog, PowerShell) asks them to approve; with none, the")
	line("#             terminal asks. The default.")
	line("#   terminal  the terminal asks; they type yes.")
	line("#   agent     as dialog, and an agent may also make the move with the")
	line("#             person's own words from its chat with them (--said).")
	line("#             With agent, andon can no longer tell the person from an")
	line("#             agent: a lying agent can forge the words, and the record")
	line("#             only shows that it did. A dialog is a speed bump too: an")
	line("#             agent that can click the screen can click it.")
	line("#   github    as dialog, and a comment on the GitHub issue by the login")
	line("#             in person_github also makes the move: /approve to move it")
	line("#             on, /revise and a reason to send it back (--comment).")
	line("#             GitHub says who wrote it, and marks a comment an app such")
	line("#             as an agent's posted, so a relayed one shows as relayed.")
	line("#             Needs tracker: github:OWNER/REPO.")
	line("# person_github, the person's GitHub login, makes their /approve and")
	line("# /revise comments count in any mode, e.g. with agent: chat or comment.")
	line("# Committing a change to this file always needs the dialog or terminal.")
	if cfg.PersonConfirm != "" {
		line("person_confirm: %s", q(cfg.PersonConfirm))
	} else {
		line("# person_confirm: dialog")
	}
	if cfg.PersonGitHub != "" {
		line("person_github: %s", q(cfg.PersonGitHub))
	}
	line("")
	line("# The standing spec: what the product must do today, one item per heading.")
	line("spec: %s", q(cfg.Spec))
	line("")
	line("# Paths that are data, not part of the repo's description: test fixtures,")
	line("# templates, generated output. `andon check` and the red check skip them.")
	line("ignore: %s", list(cfg.Ignore))
	line("")
	line("# Optional size limits, if you want andon check to keep what every agent")
	line("# reads first short: the root AGENTS.md and each nested one in bytes, and")
	line("# how many nested ones. Left out, there is no limit.")
	line("# agents_cap_bytes: 8000")
	line("# nested_agents_cap_bytes: 1500")
	line("# nested_agents_max: 5")
	line("")
	line("# Instructions every role's brief starts with.")
	line("shared_instructions: %s", q(RolesDir+"/common.md"))
	line("")
	line("# The agent roles. For each: its instructions file, which `andon issue")
	line("# brief` prints to the agent playing it; `write`, the patterns of files it")
	line("# may change; and `never_write`, exceptions to those. Edit a role's file to")
	line("# change what it is told. Add a role by adding an entry here and its file,")
	line("# then giving it a state in the workflow below. The person is built in and")
	line("# not listed: the person may change anything.")
	line("roles:")
	lanes := branch.BuiltinLanes(cfg)
	for _, name := range cfg.RoleNames() {
		l := lanes[name]
		line("  %s:", name)
		line("    instructions: %s", q(RolesDir+"/"+name+".md"))
		line("    write: %s", list(l.Write))
		if len(l.NeverWrite) > 0 {
			line("    never_write: %s", list(l.NeverWrite))
		}
	}
	line("")
	w := tracker.Default()
	line("# The workflow: the states an issue moves through, and the allowed moves.")
	line("# A change here applies only to issues created after it: each issue keeps a")
	line("# copy of the workflow it started with.")
	line("workflow:")
	line("  # Where a new issue of each type begins. These are the repo's issue types.")
	line("  start:")
	for _, typ := range sortedKeys(w.Start) {
		line("    %s: %s", typ, w.Start[typ])
	}
	line("")
	line("  # The state where gate passes are recorded (`andon gate --issue N`).")
	line("  build_state: %s", w.BuildState)
	line("  # How often one backward move may be used on one issue, and how many gate")
	line("  # passes the build state allows. Past either, the issue goes to needs-person.")
	line("  max_returns: %d", w.MaxReturns)
	line("  max_passes: %d", w.MaxPasses)
	line("")
	line("  # Each state, with the role whose turn it is and what it means. Two states")
	line("  # are built in and not listed: needs-person (the person decides) and done.")
	line("  states:")
	for _, st := range w.StateOrder() {
		if s, ok := w.States[st]; ok {
			line("    %s:", st)
			line("      role: %s", s.Role)
			line("      means: %s", q(s.Means))
			if s.Agent != "" {
				line("      agent: %s", s.Agent)
			}
		}
	}
	line("")
	line("  # The person states where the person approves. A person state with an")
	line("  # agent role that is not listed here is that agent's turn instead: by")
	line("  # default the person approves each spec, and the reviewer merges. Add")
	line("  # merge-ready to approve each merge yourself; a person state with no agent")
	line("  # role is always yours.")
	line("  approvals: %s", list(w.Approvals))
	line("")
	line("  # Each allowed move. The role whose turn it is in `from` makes it.")
	line("  #   evidence: what it must hand over, any one of: file (a non-empty file),")
	line("  #     gate (a gate pass for the current code), reason (a sentence of three")
	line("  #     words or more), spec (an ID in the standing spec). None: nothing.")
	line("  #   checks: what andon checks before allowing it:")
	for _, c := range sortedKeys(tracker.CheckNames) {
		line("  #     %s: %s", c, tracker.CheckNames[c])
	}
	line("  #   rework: true for a move backwards; each is capped by max_returns.")
	line("  moves:")
	for _, e := range w.Moves {
		line("    - from: %s", e.From)
		line("      to: %s", e.To)
		if len(e.Accepts) > 0 {
			line("      evidence: %s", list(e.Accepts))
		}
		if len(e.Checks) > 0 {
			line("      checks: %s", list(e.Checks))
		}
		if e.Rework {
			line("      rework: true")
		}
	}
	return []byte(b.String())
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
