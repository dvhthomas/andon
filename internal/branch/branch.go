// Package branch checks the commits a change is made of: each role stayed
// in its lane, the change made a spec decision, and it declared what it
// taught. The rules are pure functions over commits; git.go reads them.
package branch

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/glob"
)

// Commit is what the rules need from one commit.
type Commit struct {
	Hash     string
	Subject  string
	Trailers map[string][]string
	Files    []string
}

// Roles that may act on a repo: its agent roles, then "person", the human,
// who has no lane.
func Roles(cfg config.Config) []string {
	return append(cfg.RoleNames(), "person")
}

// Guarded reports whether path is one of the person's own files:
// andon's settings, role instructions and hooks.
func Guarded(path string) bool {
	return glob.Any(config.SettingsPaths, path)
}

// ConfirmedTrailer is the trailer the commit hook adds when the person
// confirms, at a terminal, a commit that changes guarded files.
const ConfirmedTrailer = "Person-Confirmed"

// lessonHomes are written by any agent role: recording a lesson is
// everyone's job.
var lessonHomes = []string{"docs/knowledge/**", "docs/ops/**"}

// Lanes returns what each agent role may write in a repo: the roles in its
// settings, or the built-in roles with the repo's overrides applied.
func Lanes(cfg config.Config) map[string]config.Lane {
	if len(cfg.Roles) > 0 {
		lanes := map[string]config.Lane{}
		for name, r := range cfg.Roles {
			lanes[name] = config.Lane{Write: r.Write, NeverWrite: r.NeverWrite}
		}
		maps.Copy(lanes, cfg.Lanes)
		return lanes
	}
	return BuiltinLanes(cfg)
}

// BuiltinLanes is what each built-in role may write, with the repo's
// overrides applied.
func BuiltinLanes(cfg config.Config) map[string]config.Lane {
	specLane := []string{cfg.Spec, "specs/*/spec.md", "specs/*/checklists/**", ".specify/memory/**", "**/AGENTS.md", "AGENTS.md"}
	planLane := []string{"specs/*/plan.md", "specs/*/tasks.md", "specs/*/research.md", "specs/*/data-model.md", "specs/*/quickstart.md", "specs/*/contracts/**", cfg.Decisions + "/**"}
	// Each challenger writes its own challenge to a spec, and no one else's.
	challenge := func(role string) string { return "specs/*/challenges/" + role + ".md" }
	allChallenges := "specs/*/challenges/**"
	lanes := map[string]config.Lane{
		"pm":        {Write: append(specLane, lessonHomes...)},
		"architect": {Write: append(append(planLane, challenge("architect")), lessonHomes...)},
		"developer": {Write: []string{"**"}, NeverWrite: append(append([]string{}, specLane...), ".specify/**", allChallenges)},
		// The tester writes tests and the fixtures they need, in any language,
		// so its lane is not limited by file names. A tester who also writes
		// the code is caught by the red check: its tests then pass without
		// the developer's commits.
		"tester":   {Write: []string{"**"}, NeverWrite: append(append([]string{}, specLane...), challenge("architect"), challenge("reviewer"), challenge("pm"), challenge("developer"))},
		"reviewer": {Write: append([]string{challenge("reviewer")}, lessonHomes...)},
	}
	maps.Copy(lanes, cfg.Lanes)
	return lanes
}

// TestFiles lists the branch's tests, whatever their language or name: the
// code files of its first commit that changes code, which holds the failing
// tests on their own, and of every tester commit. Docs, andon's settings and
// ignored paths are left out.
func TestFiles(cfg config.Config, commits []Commit) []string {
	var out []string
	add := func(c Commit) {
		for _, f := range c.Files {
			if cfg.KindOf(f) == config.Code && !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	seenCode := false
	for _, c := range commits {
		changesCode := slices.ContainsFunc(c.Files, func(f string) bool { return cfg.KindOf(f) == config.Code })
		if changesCode && !seenCode || first(c.Trailers["Role"]) == "tester" {
			add(c)
		}
		seenCode = seenCode || changesCode
	}
	slices.Sort(out)
	return out
}

// TesterFiles lists the code files tester commits wrote on the branch.
func TesterFiles(cfg config.Config, commits []Commit) map[string]bool {
	out := map[string]bool{}
	for _, c := range commits {
		if first(c.Trailers["Role"]) != "tester" {
			continue
		}
		for _, f := range c.Files {
			if cfg.KindOf(f) == config.Code {
				out[f] = true
			}
		}
	}
	return out
}

// TestsKept finds commits of any role but the tester that change or delete a
// file a tester commit wrote earlier on the branch: the acceptance tests are
// the tester's, and a wrong one goes back to the tester.
func TestsKept(cfg config.Config, commits []Commit) []check.Problem {
	var out []check.Problem
	tester := map[string]bool{}
	for _, c := range commits {
		role := first(c.Trailers["Role"])
		for _, f := range c.Files {
			switch {
			case role == "tester":
				if cfg.KindOf(f) == config.Code {
					tester[f] = true
				}
			case tester[f]:
				out = append(out, check.Problem{Rule: "tests-kept", Path: c.Hash[:7], Msg: fmt.Sprintf("%s commit %q changes %s, which the tester wrote; a wrong acceptance test goes back to the tester (move to accepting with a reason)", role, c.Subject, f)})
			}
		}
	}
	return out
}

// MayWrite reports whether role may change path.
func MayWrite(cfg config.Config, role, path string) bool {
	if role == "person" {
		return true
	}
	if Guarded(path) {
		return false
	}
	lane, ok := Lanes(cfg)[role]
	if !ok {
		return false
	}
	return glob.Any(lane.Write, path) && !glob.Any(lane.NeverWrite, path)
}

// SpecAtHead is the standing spec at the branch's tip: its item IDs, and
// those no test cites.
type SpecAtHead struct {
	IDs, Uncited []string
}

// Check applies the branch rules. headFiles lists the files at the tip.
func Check(cfg config.Config, commits []Commit, headFiles []string, spec SpecAtHead) []check.Problem {
	var out []check.Problem
	out = append(out, roleScope(cfg, commits)...)
	out = append(out, specDecision(cfg, commits)...)
	out = append(out, learnedDeclared(cfg, commits, headFiles, spec)...)
	return out
}

// specItem matches a spec item ID, which a Learned line may name instead
// of a path.
var specItem = regexp.MustCompile(`^[BIJ]-[A-Z0-9]+-\d{2}$`)

// SpecRatchet reports spec items unproven at the tip that were proven at
// the base, and, once the branch changes code, items it added with no test.
// A proof may not be lost; a new item arrives with its test, though a
// branch that only writes the spec may add items whose tests come with the
// build. Items unproven since adoption stay allowed until someone proves
// them.
func SpecRatchet(cfg config.Config, commits []Commit, base, head SpecAtHead) []check.Problem {
	known, unproven := map[string]bool{}, map[string]bool{}
	for _, id := range base.IDs {
		known[id] = true
	}
	for _, id := range base.Uncited {
		known[id], unproven[id] = true, true
	}
	building := touches(cfg, commits, config.Code)
	var out []check.Problem
	for _, id := range head.Uncited {
		switch {
		case unproven[id]:
		case known[id]:
			out = append(out, check.Problem{Rule: "spec", Path: cfg.Spec, Msg: id + " lost the test citing it; cite it from a test with `spec: " + id + "`"})
		case building:
			out = append(out, check.Problem{Rule: "spec", Path: cfg.Spec, Msg: id + " has no test citing it; this branch added the item and changes code, so cite it from a test with `spec: " + id + "`"})
		}
	}
	return out
}

// lessons are a commit's `Learned:` lines, and its `Compound:` lines, the
// name older commits use.
func lessons(c Commit) []string {
	return append(append([]string{}, c.Trailers["Learned"]...), c.Trailers["Compound"]...)
}

// LearnedNoneOnly reports whether the branch declared `Learned: none` and
// named no record.
func LearnedNoneOnly(commits []Commit) bool {
	none, named := false, false
	for _, c := range commits {
		for _, v := range lessons(c) {
			if strings.HasPrefix(v, "none") {
				none = true
			} else {
				named = true
			}
		}
	}
	return none && !named
}

// Audit re-applies the per-commit rules to commits already made: each names
// a known role and stays in its lane. Unlike Check it judges every commit
// since adoption, so a commit made with --no-verify is caught later.
func Audit(cfg config.Config, commits []Commit) []check.Problem {
	return append(roleScope(cfg, commits), unconfirmed(commits)...)
}

// unconfirmed finds person commits that changed guarded files without the
// confirmation the commit hook adds. Such a commit skipped the hook (git
// commit --no-verify), so an agent may have made it, or it was amended with
// nothing new staged, which the hook cannot tell from an empty commit and so
// never asks about. Every commit since adoption is held to this.
func unconfirmed(commits []Commit) []check.Problem {
	var out []check.Problem
	for _, c := range commits {
		if len(c.Trailers[ConfirmedTrailer]) > 0 || first(c.Trailers["Role"]) != "person" {
			continue
		}
		var files []string
		for _, f := range c.Files {
			if Guarded(f) {
				files = append(files, f)
			}
		}
		if len(files) > 0 {
			out = append(out, check.Problem{Rule: "person", Path: c.Hash[:7], Msg: fmt.Sprintf("commit %q changes %s as person with no confirmation at a terminal: it skipped the commit hook, so an agent may have made it, or it was amended (an amend with nothing new staged is not asked). If the change is not the person's, revert it. If it is, the person makes the commit again so the hook asks: git reset --soft %s^ (for a repo's first commit, git update-ref -d HEAD), then git commit", c.Subject, strings.Join(files, ", "), c.Hash[:7])})
		}
	}
	return out
}

func roleScope(cfg config.Config, commits []Commit) []check.Problem {
	var out []check.Problem
	for _, c := range commits {
		role := first(c.Trailers["Role"])
		if !slices.Contains(Roles(cfg), role) {
			out = append(out, check.Problem{Rule: "role", Path: c.Hash[:7], Msg: fmt.Sprintf("commit %q has no Role: trailer naming one of %v", c.Subject, Roles(cfg))})
			continue
		}
		for _, f := range c.Files {
			if !MayWrite(cfg, role, f) {
				out = append(out, check.Problem{Rule: "role", Path: c.Hash[:7], Msg: fmt.Sprintf("%s may not write %s", role, f)})
			}
		}
	}
	return out
}

// specDecision: a branch that changes code either changes the spec
// (standing spec or a feature spec) or says why not. Checked for the branch
// as a whole, because the spec is written first, in its own commit, by a
// different role.
func specDecision(cfg config.Config, commits []Commit) []check.Problem {
	if !touches(cfg, commits, config.Code) {
		return nil
	}
	for _, c := range commits {
		for _, f := range c.Files {
			if f == cfg.Spec || glob.Match("specs/*/spec.md", f) {
				return nil
			}
		}
		if reasoned(c.Trailers["Spec"]) {
			return nil
		}
	}
	return []check.Problem{{Rule: "spec", Path: "branch", Msg: "changes code but no spec; edit " + cfg.Spec + " or add a `Spec: none — <reason>` trailer"}}
}

// learnedDeclared: a branch that changes code says what it taught:
// `Learned: <path>` naming a record it added or changed, `Learned: <ID>`
// naming a spec item it wrote and a test proves (a lesson that is a rule of
// the product), or `Learned: none — <reason>`.
func learnedDeclared(cfg config.Config, commits []Commit, headFiles []string, spec SpecAtHead) []check.Problem {
	if !touches(cfg, commits, config.Code) {
		return nil
	}
	changed := map[string]bool{}
	for _, c := range commits {
		for _, f := range c.Files {
			changed[f] = true
		}
	}
	head := map[string]bool{}
	for _, f := range headFiles {
		head[f] = true
	}
	var out []check.Problem
	declared := false
	for _, c := range commits {
		for _, v := range lessons(c) {
			declared = true
			if reasoned([]string{v}) {
				continue
			}
			switch {
			case specItem.MatchString(v):
				if msg := specLearned(cfg, v, changed, spec); msg != "" {
					out = append(out, check.Problem{Rule: "learned", Path: c.Hash[:7], Msg: msg})
				}
			case strings.HasPrefix(v, "none"):
				out = append(out, check.Problem{Rule: "learned", Path: c.Hash[:7], Msg: "`Learned: none` needs a reason of at least three words"})
			case !head[v]:
				out = append(out, check.Problem{Rule: "learned", Path: c.Hash[:7], Msg: v + " does not exist"})
			case !changed[v]:
				out = append(out, check.Problem{Rule: "learned", Path: c.Hash[:7], Msg: v + " was not added or changed by this branch"})
			}
		}
	}
	if !declared {
		out = append(out, check.Problem{Rule: "learned", Path: "branch", Msg: "no `Learned:` line; name the note, decision or runbook this change added, the spec item it wrote when the lesson is a rule (`Learned: B-...`, proven by a test), or `Learned: none — <reason>`, in a commit message's last paragraph together with its `Role:` line (a Learned line in any other paragraph is not read)"})
	}
	return out
}

// specLearned checks a Learned line naming a spec item: the lesson was
// written into the spec by this branch, and a test proves it.
func specLearned(cfg config.Config, id string, changed map[string]bool, spec SpecAtHead) string {
	switch {
	case !slices.Contains(spec.IDs, id):
		return id + " is not an item of " + cfg.Spec
	case !changed[cfg.Spec]:
		return "names " + id + ", but the branch did not change " + cfg.Spec + "; write the rule this change taught into the spec, as its own item"
	case slices.Contains(spec.Uncited, id):
		return id + " is not proven: no test cites it (`spec: " + id + "`)"
	}
	return ""
}

func touches(cfg config.Config, commits []Commit, kind config.Kind) bool {
	for _, c := range commits {
		for _, f := range c.Files {
			if cfg.KindOf(f) == kind {
				return true
			}
		}
	}
	return false
}

// reasoned reports whether a value is `none — <reason>` with a reason of at
// least three words.
func reasoned(values []string) bool {
	for _, v := range values {
		rest, ok := strings.CutPrefix(v, "none")
		if !ok {
			continue
		}
		rest = strings.TrimLeft(rest, " —-:")
		if len(strings.Fields(rest)) >= 3 {
			return true
		}
	}
	return false
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// SpecIDCollisions reports spec IDs this branch adds that another open
// branch also adds. Two features specified at once can both take the next free number;
// whichever reaches review second renumbers.
func SpecIDCollisions(mine []string, others map[int][]string) []check.Problem {
	var out []check.Problem
	ids := make([]int, 0, len(others))
	for id := range others {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range mine {
		for _, issue := range ids {
			for _, theirs := range others[issue] {
				if id == theirs {
					out = append(out, check.Problem{Rule: "spec", Path: "SPEC.md", Msg: fmt.Sprintf("%s is also added by #%d's branch; renumber before review", id, issue)})
				}
			}
		}
	}
	return out
}
