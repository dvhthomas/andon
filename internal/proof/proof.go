package proof

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/dvhthomas/andon/internal/glob"
)

// How an issue item compares with the spec the person approved.
const (
	AsApproved           = "as approved"
	ChangedSinceApproval = "changed since approval"
	AddedAfterApproval   = "added after approval"
	NoApproval           = "no person approval (bug)"
)

// Approve compares the branch's items with the approved ones. Without an
// approval (a bug, tied to an existing item) every item is NoApproval.
func Approve(branch, approved []Item, haveApproval bool) (map[string]string, []Item) {
	status := map[string]string{}
	if !haveApproval {
		for _, it := range branch {
			status[it.ID] = NoApproval
		}
		return status, nil
	}
	ok := map[string]Item{}
	for _, it := range approved {
		ok[it.ID] = it
	}
	have := map[string]bool{}
	for _, it := range branch {
		have[it.ID] = true
		a, found := ok[it.ID]
		switch {
		case !found:
			status[it.ID] = AddedAfterApproval
		case Same(a, it):
			status[it.ID] = AsApproved
		default:
			status[it.ID] = ChangedSinceApproval
		}
	}
	var missing []Item
	for _, it := range approved {
		if !have[it.ID] {
			missing = append(missing, it)
		}
	}
	return status, missing
}

// Rule says how to run some test files on their own: Run with `{files}` (each
// file as "$ANDON_ROOT/<path>") or `{dirs}` (their folders, as ./<dir>).
type Rule struct {
	Tests []string `yaml:"tests" json:"tests"`
	Run   string   `yaml:"run" json:"run"`
}

// Commands groups files by the first rule that matches each and expands that
// rule's command. Files no rule matches are returned as unrunnable.
func Commands(rules []Rule, files []string) (cmds, runnable, unrunnable []string) {
	groups := make([][]string, len(rules))
	for _, f := range slices.Sorted(slices.Values(files)) {
		i := slices.IndexFunc(rules, func(r Rule) bool { return glob.Any(r.Tests, f) })
		if i < 0 {
			unrunnable = append(unrunnable, f)
			continue
		}
		groups[i] = append(groups[i], f)
		runnable = append(runnable, f)
	}
	for i, fs := range groups {
		if len(fs) == 0 {
			continue
		}
		var quoted, dirs []string
		for _, f := range fs {
			quoted = append(quoted, `"$ANDON_ROOT/`+f+`"`)
			d := "./" + path.Dir(f)
			if !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
		slices.Sort(dirs)
		c := strings.ReplaceAll(rules[i].Run, "{files}", strings.Join(quoted, " "))
		cmds = append(cmds, strings.ReplaceAll(c, "{dirs}", strings.Join(dirs, " ")))
	}
	return cmds, runnable, unrunnable
}

// Outcome is one run of an item's tests.
type Outcome struct {
	Ran, Failed, Named bool
	Output             string
}

// ItemProof is one item's evidence.
type ItemProof struct {
	Item       Item
	Approval   string
	Tests      []string // citing files a rule runs
	Unrunnable []string // citing files no rule runs
	FromTester bool     // a tester commit wrote one of its tests
	Commands   []string
	Before     Outcome
	After      Outcome
}

// RunAt runs cmds on revision rev with the overlay files laid over it, and
// says whether any command failed.
type RunAt func(rev string, overlay, cmds []string) (failed bool, output string, err error)

// Input is everything one proof needs.
type Input struct {
	Base, Head   string
	Items        []Item // the issue's items on the branch
	Approved     []Item
	HaveApproval bool
	CitedBy      map[string][]string // item ID -> citing files at head
	FromTester   map[string]bool     // files a tester commit wrote
	Overlay      []string            // the branch's tests, laid over the base
	Rules        []Rule
	RunAt        RunAt
}

// Report is a proof of an issue's items.
type Report struct {
	Base, Head string
	Items      []ItemProof
	Missing    []Item // approved, not on the branch
	After      bool   // whether the after runs were made
}

// Run proves each item: its own tests on the base with the branch's tests
// laid over it, and, when after is set, on the head.
func Run(in Input, after bool) (Report, error) {
	status, missing := Approve(in.Items, in.Approved, in.HaveApproval)
	r := Report{Base: in.Base, Head: in.Head, Missing: missing, After: after}
	for _, it := range in.Items {
		p := ItemProof{Item: it, Approval: status[it.ID]}
		p.Commands, p.Tests, p.Unrunnable = Commands(in.Rules, in.CitedBy[it.ID])
		p.FromTester = slices.ContainsFunc(in.CitedBy[it.ID], func(f string) bool { return in.FromTester[f] })
		if len(p.Commands) > 0 {
			failed, out, err := in.RunAt(in.Base, in.Overlay, p.Commands)
			if err != nil {
				return r, err
			}
			p.Before = Outcome{Ran: true, Failed: failed, Output: out, Named: names(out, p.Tests)}
			if after {
				failed, out, err := in.RunAt(in.Head, nil, p.Commands)
				if err != nil {
					return r, err
				}
				p.After = Outcome{Ran: true, Failed: failed, Output: out}
			}
		}
		r.Items = append(r.Items, p)
	}
	return r, nil
}

// names reports whether output mentions one of the files, by base name, so a
// failure is one of the item's tests and not something else that broke.
func names(output string, files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool { return strings.Contains(output, path.Base(f)) })
}

// Problems lists why the report does not prove its items. withAfter also
// asks that each item's tests pass on the head and match the approval;
// without it (acceptance, before any code) the tests must come from the
// tester.
func (r Report) Problems(withAfter bool) []string {
	var out []string
	for _, p := range r.Items {
		for _, s := range p.problems(withAfter) {
			out = append(out, p.Item.ID+": "+s)
		}
	}
	if withAfter {
		for _, m := range r.Missing {
			out = append(out, m.ID+": approved, but the branch does not have it in the standing spec")
		}
	}
	return out
}

func (p ItemProof) problems(withAfter bool) []string {
	var out []string
	if withAfter && (p.Approval == ChangedSinceApproval || p.Approval == AddedAfterApproval) {
		out = append(out, p.Approval+"; the person approves the spec again")
	}
	switch {
	case len(p.Tests) == 0 && len(p.Unrunnable) == 0:
		return append(out, "no test cites it")
	case len(p.Tests) == 0:
		return append(out, fmt.Sprintf("no prove rule runs its tests (%s); add one to andon.yaml's prove", strings.Join(p.Unrunnable, ", ")))
	}
	if !withAfter && !p.FromTester {
		out = append(out, "no test from a tester commit cites it")
	}
	switch {
	case !p.Before.Failed:
		out = append(out, "its tests pass without the change, so they do not prove it")
	case !p.Before.Named:
		out = append(out, "its tests fail without the change, but the output does not name "+strings.Join(p.Tests, ", ")+", so something else may be failing")
	}
	if withAfter && p.After.Failed {
		out = append(out, "its tests fail on the branch")
	}
	return out
}

// Proven counts the items with no problem.
func (r Report) Proven() int {
	n := 0
	for _, p := range r.Items {
		if len(p.problems(r.After)) == 0 {
			n++
		}
	}
	return n
}

// Summary is the one-line note recorded on the issue.
func (r Report) Summary() string {
	return fmt.Sprintf("proof: %d of %d items proven at %.10s", r.Proven(), len(r.Items)+len(r.Missing), r.Head)
}

// Markdown is the table the person reads, then each item's text and output.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%d of %d items proven.** Before: `%.10s` with the branch's tests laid over it. After: `%.10s`.\n\n",
		r.Proven(), len(r.Items)+len(r.Missing), r.Base, r.Head)
	b.WriteString("| Item | Tests | As approved | Before | After |\n|---|---|---|---|---|\n")
	for _, p := range r.Items {
		tests := "none"
		if len(p.Tests) > 0 {
			tests = "`" + strings.Join(p.Tests, "`<br>`") + "`"
		}
		approval := p.Approval
		if approval == "" {
			approval = "–"
		}
		fmt.Fprintf(&b, "| %s %s | %s | %s | %s | %s |\n", p.Item.ID, cell(p.Item.Title), tests, approval, before(p.Before), after(p.After, r.After))
	}
	for _, m := range r.Missing {
		fmt.Fprintf(&b, "| %s %s | none | approved, missing | – | – |\n", m.ID, cell(m.Title))
	}
	if probs := r.Problems(r.After); len(probs) > 0 {
		b.WriteString("\n**Not proven:**\n\n")
		for _, s := range probs {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	for _, p := range r.Items {
		fmt.Fprintf(&b, "\n<details><summary>%s</summary>\n\n%s\n\n", p.Item.ID, strings.TrimSpace(p.Item.Body))
		for _, c := range p.Commands {
			fmt.Fprintf(&b, "    $ %s\n", c)
		}
		if p.Before.Ran {
			fmt.Fprintf(&b, "\nBefore:\n\n```\n%s\n```\n", tail(p.Before.Output))
		}
		if p.After.Ran {
			fmt.Fprintf(&b, "\nAfter:\n\n```\n%s\n```\n", tail(p.After.Output))
		}
		b.WriteString("\n</details>\n")
	}
	return b.String()
}

func cell(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

func before(o Outcome) string {
	switch {
	case !o.Ran:
		return "not run"
	case o.Failed && o.Named:
		return "fails ✓"
	case o.Failed:
		return "fails, unnamed ✗"
	}
	return "passes ✗"
}

func after(o Outcome, wanted bool) string {
	switch {
	case !wanted:
		return "–"
	case !o.Ran:
		return "not run"
	case o.Failed:
		return "fails ✗"
	}
	return "passes ✓"
}

// tail keeps the last lines of a run's output, enough to see the result.
func tail(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	const keep = 25
	if len(lines) > keep {
		lines = append([]string{fmt.Sprintf("… %d lines above", len(lines)-keep)}, lines[len(lines)-keep:]...)
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), "```", "ʼʼʼ")
}
