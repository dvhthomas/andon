package scaffold

import (
	"embed"
	"os"
	"path/filepath"
)

// PersonRuleHeading starts the person rule in AGENTS.md; finding it means
// the rule is there.
const PersonRuleHeading = "## The person decides; you operate"

// PersonRule tells every agent that the person decides and the agent runs
// everything else. It is in the AGENTS.md init writes, and init offers to
// append it to one the repo already has.
const PersonRule = PersonRuleHeading + `

The person who owns this repo decides; you do everything else. Run every
` + "`andon`" + ` and ` + "`git`" + ` command yourself, and never ask the person to run one
you can run. Bring them only decisions: one at a time, in plain words, each
with the answer you propose, which they accept or correct.

A move that belongs to the person (approving a spec, merging, anything in
` + "`needs-person`" + `) stays theirs. Say what is being decided and what you
recommend, then give the one command that makes the move, ready to paste.
Never make it yourself.
`

//go:embed skill/SKILL.md
var skill embed.FS

// SkillFile is where WriteSkill puts the skill, under the folder given.
var SkillFile = filepath.Join("andon", "SKILL.md")

// WriteSkill writes andon's agent skill to dir/andon/SKILL.md, for agent
// tools that load skills from a folder. It reports false, and writes
// nothing, when that file exists.
func WriteSkill(dir string) (bool, error) {
	target := filepath.Join(dir, SkillFile)
	if _, err := os.Stat(target); err == nil {
		return false, nil
	}
	body, err := skill.ReadFile("skill/SKILL.md")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(target, body, 0o644)
}
