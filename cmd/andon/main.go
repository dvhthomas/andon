// Command andon runs andon's checks and workflow. It knows
// nothing about any one product: each repo describes itself in andon.yaml.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dvhthomas/andon"
	"github.com/dvhthomas/andon/internal/trace"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/check"
	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/confirm"
	fctx "github.com/dvhthomas/andon/internal/context"
	"github.com/dvhthomas/andon/internal/evidence"
	"github.com/dvhthomas/andon/internal/gate"
	"github.com/dvhthomas/andon/internal/glob"
	"github.com/dvhthomas/andon/internal/propose"
	"github.com/dvhthomas/andon/internal/red"
	"github.com/dvhthomas/andon/internal/scaffold"
	"github.com/dvhthomas/andon/internal/secrets"
	"github.com/dvhthomas/andon/internal/text"
	"github.com/dvhthomas/andon/internal/tracker"
)

func main() {
	os.Exit(describe(os.Stderr, run(os.Args[1:])))
}

// run checks the call against the command table, then dispatches from it,
// so every command has its help and no command starts on a wrong call.
func run(args []string) error {
	verbose, args := verboseFlag(args)
	if verbose {
		trace.To(errOut())
		defer trace.To(nil)
	}
	if len(args) == 0 {
		_, _ = fmt.Fprint(errOut(), usageText())
		return usageErr("run `andon help` for this list, or `andon guide` for how the commands fit together", "no command given")
	}
	switch args[0] {
	case "help", "-h", "--help", "-help":
		return cmdHelp(os.Stdout, args[1:])
	case "--version", "-version":
		return cmdVersion()
	}
	c, rest, ok := find(args)
	if !ok {
		return noCommand(args)
	}
	if wantsHelp(rest) {
		return printHelp(os.Stdout, c)
	}
	if err := checkCall(c, rest); err != nil {
		return err
	}
	if !runsAnywhere[c.Name] {
		if err := atRepoTop("."); err != nil {
			return err
		}
	}
	start := time.Now()
	err := c.Run(rest)
	trace.Printf("%s took %d ms", c.Name, time.Since(start).Milliseconds())
	return err
}

func cmdRoles([]string) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	return rolesDiff(os.Stdout, ".", cfg)
}

// rolesDiff compares each built-in role file with the repo's copy and lists
// the roles the repo added. It changes nothing.
func rolesDiff(w io.Writer, dir string, cfg config.Config) error {
	var b strings.Builder
	paths := map[string]string{"common": cfg.SharedInstructions}
	for name, r := range cfg.Roles {
		paths[name] = r.Instructions
	}
	for _, name := range []string{"common", "pm", "architect", "developer", "tester", "reviewer"} {
		builtin, _ := scaffold.BuiltinRole(name)
		path := paths[name]
		if path == "" {
			fmt.Fprintf(&b, "%s: not used; this repo's andon.yaml does not name a file for it\n", name)
			continue
		}
		mine, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			fmt.Fprintf(&b, "%s: %s is missing\n", name, path)
			continue
		}
		if string(mine) == string(builtin) {
			fmt.Fprintf(&b, "%s: %s is the same as the built-in one\n", name, path)
			continue
		}
		diff, err := textDiff(builtin, mine)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s: %s differs from the built-in one (- built-in, + this repo):\n%s\n", name, path, diff)
	}
	for _, name := range cfg.RoleNames() {
		if _, err := scaffold.BuiltinRole(name); err != nil {
			fmt.Fprintf(&b, "%s: added by this repo, instructions in %s\n", name, paths[name])
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// textDiff is a unified diff of two texts, from git, without its file
// headers.
func textDiff(a, b []byte) (string, error) {
	dir, err := os.MkdirTemp("", "roles-diff-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }() // scratch copies only
	pa, pb := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(pa, a, 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(pb, b, 0o600); err != nil {
		return "", err
	}
	out, err := trace.Output(exec.Command("git", "diff", "--no-index", "--no-color", pa, pb))
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) { // 1 means "they differ"
		return "", fmt.Errorf("git diff: %w", err)
	}
	text := string(out)
	if i := strings.Index(text, "@@"); i >= 0 {
		text = text[i:]
	}
	return strings.TrimRight(text, "\n"), nil
}

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func cmdInit(args []string) error {
	var opts initOpts
	fs, err := parseFlags("init", opts.define, args)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return callErr("init", "unexpected %q: every value goes with a flag; quote a gate command that has spaces, e.g. --gate 'go test ./...'", fs.Args())
	}
	o, err := proposedSettings(opts)
	if err != nil {
		return err
	}
	yes := &opts.yes
	// An existing repo adopts andon at its current commit; history
	// before it is not judged.
	if head, err := gitOut(".", "rev-parse", "HEAD"); err == nil {
		o.AdoptedAt = head
	}
	written, skipped, err := scaffold.Init(".", o)
	if err != nil {
		return err
	}
	sort.Strings(written)
	for _, w := range written {
		fmt.Println("wrote  ", w)
	}
	for _, s := range skipped {
		fmt.Println("kept   ", s, "(exists)")
	}
	if opts.skill != "" {
		ok, err := scaffold.WriteSkill(opts.skill)
		if err != nil {
			return err
		}
		if p := filepath.Join(opts.skill, scaffold.SkillFile); ok {
			fmt.Println("wrote  ", p)
		} else {
			fmt.Println("kept   ", p, "(exists)")
		}
	}
	switch {
	case !slices.Contains(written, config.FileName):
		fmt.Println("kept andon.yaml's adoption: the history it does not judge is unchanged")
	case o.AdoptedAt != "":
		fmt.Printf("adopted at %.10s; earlier history is not judged\n", o.AdoptedAt)
	}
	if _, err := gitOut(".", "config", "core.hooksPath", ".githooks"); err != nil {
		return err
	}
	if warning := hooksWarning("."); warning != "" {
		fmt.Print(warning)
	} else {
		fmt.Println("git hooks: core.hooksPath=.githooks")
	}
	for _, o := range adoptionOffers(".") {
		if !*yes && !askYes(o.question) {
			fmt.Printf("not changed: %s. To do it yourself, %s:\n    %s\n", o.path, o.how, o.line)
			continue
		}
		if err := o.apply(); err != nil {
			return err
		}
		fmt.Printf("changed: %s (%s)\n", o.path, o.how)
	}
	cfg, _ := load()
	fmt.Println(initNext(cfg))
	return nil
}

// initNext is what init tells the person to do after it writes the repo's
// settings.
func initNext(cfg config.Config) string {
	next := `
Next:
  1. Read andon.yaml: every setting is explained there.
  2. Commit everything init wrote, yourself, in your own terminal: the commit
     message's last paragraph needs the line  Role: person  and the hook asks
     you to confirm, because these are andon's settings. An agent
     cannot make this commit. Commit only what init wrote: a commit that
     also changes code needs a Learned: line too (andon guide explains it).
  3. Run andon check, then andon gate. andon guide explains the rest.`
	if strings.HasPrefix(cfg.Tracker, "github:") {
		next += `
  4. Optional: to have an agent start as soon as you comment /approve on an
     issue, set person_github in andon.yaml and run andon watch, once.`
	}
	return next
}

// briefLine is what tells an agent that opened the repo with an issue number
// where its instructions are.
const briefLine = "If you were given an issue number, run `andon issue brief <N>` and follow it before anything else. `andon guide` explains the whole process."

// hooksWarning says, when git in dir does not use the repo's .githooks
// folder, which folder it uses, where that setting comes from, and the one
// command that fixes it; "" when the hooks are active. A worktree's own
// config can override the one init writes, and a worktree is where agents
// usually work, so this is said wherever an agent is sent.
func hooksWarning(dir string) string {
	got, err := gitOut(dir, "config", "--show-scope", "--get", "core.hooksPath")
	scope, path, _ := strings.Cut(got, "\t")
	if err == nil && filepath.ToSlash(filepath.Clean(path)) == ".githooks" {
		return ""
	}
	if top, err := gitOut(dir, "rev-parse", "--show-toplevel"); err == nil && filepath.IsAbs(path) {
		if rel, err := filepath.Rel(top, path); err == nil && rel == ".githooks" {
			return ""
		}
	}
	used, fix := "git uses no hooks folder (core.hooksPath is not set)", "git config core.hooksPath .githooks"
	if err == nil {
		used = fmt.Sprintf("git uses core.hooksPath=%s, set in its %s config", path, scope)
		if scope == "worktree" {
			used += ", which wins over the repo's"
			fix = "git config --worktree core.hooksPath .githooks"
		}
	}
	where := "in " + dir
	if dir == "." {
		where = "here"
	}
	return fmt.Sprintf("git hooks: NOT active %s: %s; andon's commit check will not run until you run, there:\n    %s\n", where, used, fix)
}

// gitFacts are what init reads from git to propose the name, main branch
// and tracker.
type gitFacts struct {
	remote, originHead, current, top, mainCheckout string
	branches                                       []string
}

func readGitFacts() gitFacts {
	var g gitFacts
	g.remote, _ = gitOut(".", "remote", "get-url", "origin")
	g.originHead, _ = gitOut(".", "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	g.current, _ = gitOut(".", "symbolic-ref", "--short", "HEAD")
	g.top, _ = gitOut(".", "rev-parse", "--show-toplevel")
	if common, err := gitOut(".", "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && filepath.Base(common) == ".git" {
		g.mainCheckout = filepath.Dir(common)
	}
	refs, _ := gitOut(".", "for-each-ref", "--format=%(refname:short)", "refs/heads")
	g.branches = strings.Fields(refs)
	return g
}

// proposedSettings fills each setting the person did not give with what the
// repo shows, prints them with the evidence, and asks before going on. A
// setting the repo gives no evidence for must be given as a flag.
func proposedSettings(opts initOpts) (scaffold.Options, error) {
	o := scaffold.Options{Name: opts.name, Main: opts.main, Gate: opts.gate, Red: opts.red}
	listed, _ := gitOut(".", "ls-files", "--cached", "--others", "--exclude-standard")
	var files []string
	for f := range strings.Lines(listed) {
		if f = strings.TrimSuffix(f, "\n"); f != "" {
			files = append(files, f)
		}
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	p := propose.For(files, read, config.Defaults().Decisions)

	type row struct{ key, value, why string }
	var rows []row
	proposed := false
	fill := func(key string, given *[]string, s propose.Setting) {
		if len(*given) > 0 {
			rows = append(rows, row{key, strings.Join(*given, "  "), "given"})
			return
		}
		*given = s.Values
		if len(s.Values) > 0 {
			proposed = true
			rows = append(rows, row{key, strings.Join(s.Values, "  "), s.Why})
		}
	}
	g := readGitFacts()
	one := func(key string, given *string, s propose.Setting) {
		if *given != "" {
			rows = append(rows, row{key, *given, "given"})
			return
		}
		proposed = true
		if len(s.Values) == 0 {
			rows = append(rows, row{key, "(not set)", s.Why})
			return
		}
		*given = s.Values[0]
		rows = append(rows, row{key, *given, s.Why})
	}
	one("name", &o.Name, propose.Name(g.remote, g.top, g.mainCheckout))
	one("main", &o.Main, propose.Main(g.originHead, g.branches, g.current))
	if opts.tracker == "local" {
		rows = append(rows, row{"tracker", "(not set)", "given: .git/andon/issues"})
	} else {
		o.Tracker = opts.tracker
		one("tracker", &o.Tracker, propose.Tracker(g.remote))
	}
	fill("gate", &o.Gate, p.Gate)
	fill("red", &o.Red, p.Red)
	o.Ignore = p.Ignore.Values
	rows = append(rows, row{"ignore", strings.Join(p.Ignore.Values, "  "), p.Ignore.Why})

	if len(o.Gate) == 0 {
		return o, errors.New("could not work out the gate from this repo (no Taskfile or Makefile check or test, no go.mod, package.json test script or Cargo.toml); give the commands that must pass with --gate, e.g. --gate 'npm run lint' --gate 'npm test'")
	}
	if !proposed {
		return o, nil
	}
	fmt.Println("Settings for andon.yaml, from what is in this repo (give a flag to change one):")
	for _, r := range rows {
		fmt.Printf("  %-15s %s\n  %-15s (%s)\n", r.key+":", r.value, "", r.why)
	}
	if !opts.yes && !askYes("Write these settings?") {
		return o, errors.New("settings not accepted, nothing written: change them with flags, or pass --yes to accept them")
	}
	return o, nil
}

// offer is one change to a file the repo already had, which init proposes
// and makes only with a yes.
type offer struct {
	path, question, how, line string
	apply                     func() error
}

// adoptionOffers lists the changes an existing repo needs so every agent
// finds andon: AGENTS.md points to the brief and says the person decides,
// and tool files that are read instead of AGENTS.md import it. Each is offered once; a file that
// already has it gets nothing.
func adoptionOffers(dir string) []offer {
	var out []offer
	agents := filepath.Join(dir, "AGENTS.md")
	if b, err := os.ReadFile(agents); err == nil && !strings.Contains(string(b), "andon issue brief") {
		out = append(out, offer{
			path: "AGENTS.md", line: briefLine, how: "append this line",
			question: "AGENTS.md exists. Append a line telling agents to run `andon issue brief <N>` when given an issue?",
			apply: func() error {
				now, err := os.ReadFile(agents) // as it is now, not when offered
				if err != nil {
					return err
				}
				return os.WriteFile(agents, []byte(strings.TrimRight(string(now), "\n")+"\n\n"+briefLine+"\n"), 0o644)
			},
		})
	}
	for _, earlier := range scaffold.EarlierPersonRules {
		b, err := os.ReadFile(agents)
		if err != nil || !strings.Contains(string(b), earlier) {
			continue
		}
		out = append(out, offer{
			path: "AGENTS.md", line: scaffold.PersonRule, how: "replace the earlier section that starts \"" + scaffold.PersonRuleHeading + "\" with this",
			question: "AGENTS.md has an earlier version of the section saying the person decides. Replace it with the current one?",
			apply: func() error {
				now, err := os.ReadFile(agents) // as it is now, not when offered
				if err != nil {
					return err
				}
				return os.WriteFile(agents, []byte(strings.Replace(string(now), earlier, scaffold.PersonRule, 1)), 0o644)
			},
		})
		break
	}
	if b, err := os.ReadFile(agents); err == nil && !strings.Contains(string(b), scaffold.PersonRuleHeading) {
		out = append(out, offer{
			path: "AGENTS.md", line: scaffold.PersonRule, how: "append this section",
			question: "AGENTS.md exists. Append a section telling agents that the person decides and they run every command, bringing the person only decisions?",
			apply: func() error {
				now, err := os.ReadFile(agents) // as it is now, not when offered
				if err != nil {
					return err
				}
				return os.WriteFile(agents, []byte(strings.TrimRight(string(now), "\n")+"\n\n"+scaffold.PersonRule), 0o644)
			},
		})
	}
	for _, name := range []string{"CLAUDE.md", "GEMINI.md"} {
		p := filepath.Join(dir, name)
		if sameFile(p, agents) {
			continue // a link to AGENTS.md: its tool already reads it
		}
		if b, err := os.ReadFile(p); err == nil && !strings.Contains(string(b), "AGENTS.md") {
			out = append(out, offer{
				path: name, line: "@AGENTS.md", how: "put this line first",
				question: name + " exists, so its tool skips AGENTS.md. Add `@AGENTS.md` as its first line, so it reads AGENTS.md too?",
				apply: func() error {
					now, err := os.ReadFile(p) // as it is now, not when offered
					if err != nil {
						return err
					}
					return os.WriteFile(p, append([]byte("@AGENTS.md\n"), now...), 0o644)
				},
			})
		}
	}
	return out
}

// sameFile reports whether a and b are one file, as when one is a link to
// the other.
func sameFile(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// askYes asks a person at the terminal. With no terminal there is no one to
// say yes, so the answer is no.
func askYes(question string) bool {
	tty, err := os.OpenFile(ttyPath, os.O_RDWR, 0)
	if err != nil {
		fmt.Println("no terminal to ask (pass --yes to accept the defaults):", question)
		return false
	}
	defer func() { _ = tty.Close() }()
	if _, err := fmt.Fprintf(tty, "%s [y/N] ", question); err != nil {
		return false
	}
	var answer string
	if _, err := fmt.Fscanln(tty, &answer); err != nil {
		return false // no answer is not a yes
	}
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func load() (config.Config, error) {
	cfg, err := config.Load(".")
	if err != nil {
		return cfg, withHint(err, "andon.yaml explains every setting in its comments; `andon init` writes a new one")
	}
	trace.Printf("settings andon.yaml: gate %q, red %q, main %q, ignore %q", cfg.Gate, cfg.Red, cfg.Main, cfg.Ignore)
	return cfg, nil
}

func report(name string, problems []check.Problem) error {
	return reportScoped(name, "", problems)
}

// reportScoped is report with scope added after the command's name in the
// summary line, never in the command the hint names.
func reportScoped(name, scope string, problems []check.Problem) error {
	if len(problems) == 0 {
		fmt.Printf("%s%s: ok\n", name, scope)
		return nil
	}
	rules := map[string]int{}
	for _, p := range problems {
		fmt.Println(p)
		rules[p.Rule]++
	}
	var counts []string
	for _, r := range slices.Sorted(maps.Keys(rules)) {
		counts = append(counts, fmt.Sprintf("%s %d", r, rules[r]))
	}
	noun := "problems"
	if len(problems) == 1 {
		noun = "problem"
	}
	return withHint(fmt.Errorf("%s%s: %d %s (%s)", name, scope, len(problems), noun, strings.Join(counts, ", ")),
		fmt.Sprintf("each line above is RULE: WHERE: WHAT TO CHANGE; `andon %s --help` explains every rule", name))
}

func cmdCheck() error {
	cfg, err := load()
	if err != nil {
		return err
	}
	return report("check", repoCheck(cfg))
}

func cmdSpec() error {
	cfg, err := load()
	if err != nil {
		return err
	}
	fsys := workTree()
	files, _ := branch.GitFiles(".")
	tr, ok := check.TraceSpec(fsys, cfg, files)
	if !ok {
		return fmt.Errorf("no %s", cfg.Spec)
	}
	for _, id := range tr.IDs {
		if by := tr.CitedBy[id]; len(by) > 0 {
			fmt.Printf("proven    %-12s %s\n", id, strings.Join(dedupe(by), ", "))
		} else {
			fmt.Printf("UNPROVEN  %s\n", id)
		}
	}
	fmt.Printf("%d of %d proven\n", len(tr.IDs)-len(tr.Uncited), len(tr.IDs))
	return nil
}

// gitTree is the working folder as check reads it: the files git tracks or
// would track, listed and searched by git in one call each, so a check costs
// the same few processes however large the repo is.
type gitTree struct {
	fs.FS
	files func() ([]string, error) // listed once, on first use
}

func workTree() *gitTree {
	return &gitTree{FS: os.DirFS("."), files: sync.OnceValues(func() ([]string, error) { return branch.GitFiles(".") })}
}

func (t *gitTree) Files() ([]string, error) {
	files, err := t.files()
	return slices.Clone(files), err
}

func (*gitTree) Grep(ere string) (map[string][]string, error) { return branch.GitGrep(".", "", ere) }

func dedupe(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// branchState is everything the branch rules need, read from git.
type branchState struct {
	cfg     config.Config
	base    string
	commits []branch.Commit
	files   []string // changed by the branch
}

func readBranch(baseFlag string) (branchState, []check.Problem, error) {
	cfg, err := load()
	if err != nil {
		return branchState{}, nil, err
	}
	if baseFlag != "" {
		if _, err := gitOut(".", "rev-parse", "--verify", "--quiet", baseFlag+"^{commit}"); err != nil {
			return branchState{}, nil, usageErr("give a branch name (`git branch -a` lists them) or a commit hash, or leave --base out to compare with "+cfg.Main,
				"--base %s names no branch, tag or commit in this repo", baseFlag)
		}
	}
	base, err := branch.Base(".", baseFlag, cfg.Main, cfg.AdoptedAt)
	if err != nil {
		return branchState{}, nil, err
	}
	commits, err := branch.Read(".", base)
	if err != nil {
		return branchState{}, nil, err
	}
	headFS, err := branch.OpenRev(".", "HEAD")
	if err != nil {
		return branchState{}, nil, err
	}
	head, _ := headFS.Files()
	headTrace, _ := check.TraceSpec(headFS, cfg, head)
	headUncited := headTrace.Uncited
	problems := branch.Check(cfg, commits, head, branch.SpecAtHead{IDs: headTrace.IDs, Uncited: headUncited})

	var baseSpec branch.SpecAtHead
	if base != "" {
		baseFS, err := branch.OpenRev(".", base)
		if err != nil {
			return branchState{}, nil, err
		}
		baseFiles, _ := baseFS.Files()
		baseTrace, _ := check.TraceSpec(baseFS, cfg, baseFiles)
		baseSpec = branch.SpecAtHead{IDs: baseTrace.IDs, Uncited: baseTrace.Uncited}
	}
	problems = append(problems, branch.SpecRatchet(cfg, commits, baseSpec, branch.SpecAtHead{IDs: headTrace.IDs, Uncited: headUncited})...)
	problems = append(problems, specCollisions(cfg)...)

	changed := map[string]bool{}
	for _, c := range commits {
		for _, f := range c.Files {
			changed[f] = true
		}
	}
	st := branchState{cfg: cfg, base: base, commits: commits}
	for f := range changed {
		st.files = append(st.files, f)
	}
	sort.Strings(st.files)
	return st, problems, nil
}

func baseFlag(name string, args []string) (string, error) {
	var o baseOpts
	fs, err := parseFlags(name, o.define, args)
	if err == nil && fs.NArg() > 0 {
		err = callErr("branch", "unexpected %q; give the revision with --base REV", fs.Args())
	}
	return o.base, err
}

func cmdBranch(args []string) error {
	b, err := baseFlag("branch", args)
	if err != nil {
		return err
	}
	st, problems, err := readBranch(b)
	if err != nil {
		return err
	}
	if !branch.Contains(".", st.cfg.Main) {
		fmt.Printf("note: this branch does not contain the tip of %s; rebase before review\n", st.cfg.Main)
	}
	if blocking, warnings, err := overlapsHere(st); err == nil {
		for _, w := range warnings {
			fmt.Println("note: overlap:", w)
		}
		for _, b := range blocking {
			fmt.Println("note: overlap:", b)
		}
	}
	return reportScoped("branch", fmt.Sprintf(" (%d commits since %s)", len(st.commits), orAll(st.base)), problems)
}

func orAll(base string) string {
	if base == "" {
		return "the first commit"
	}
	if len(base) > 10 {
		return base[:10]
	}
	return base
}

// addedSpecIDs lists the spec IDs at ref that were not where it left main.
func addedSpecIDs(cfg config.Config, ref string) []string {
	mb := branch.ForkPoint(".", ref, cfg.Main)
	if mb == "" {
		return nil
	}
	at := func(rev string) []string {
		fsys, err := branch.OpenRev(".", rev)
		if err != nil {
			return nil
		}
		tr, _ := check.TraceSpec(fsys, cfg, nil)
		return tr.IDs
	}
	before := map[string]bool{}
	for _, id := range at(mb) {
		before[id] = true
	}
	var out []string
	for _, id := range at(ref) {
		if !before[id] {
			out = append(out, id)
		}
	}
	return out
}

// specCollisions compares the spec IDs this branch adds with those other
// open issues' branches add.
func specCollisions(cfg config.Config) []check.Problem {
	s, err := store()
	if err != nil {
		return nil
	}
	all, err := s.All()
	if err != nil {
		return nil
	}
	cur, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	others := map[int][]string{}
	for _, is := range all {
		if is.Branch == "" || is.Branch == cur || is.Repo != cfg.Name || is.State == "done" {
			continue
		}
		others[is.ID] = addedSpecIDs(cfg, is.Branch)
	}
	return branch.SpecIDCollisions(addedSpecIDs(cfg, "HEAD"), others)
}

// overlapsHere compares this branch's files with other open issues' branches.
func overlapsHere(st branchState) (blocking, warnings []string, err error) {
	s, err := store()
	if err != nil {
		return nil, nil, err
	}
	all, err := s.All()
	if err != nil {
		return nil, nil, err
	}
	cur, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	self := tracker.Issue{Repo: st.cfg.Name}
	theirs := map[int][]string{}
	for _, is := range all {
		if is.Branch == cur && is.Repo == st.cfg.Name {
			self = is
			continue
		}
		if is.Branch == "" || is.Repo != st.cfg.Name {
			continue
		}
		files, err := branch.ChangedFiles(".", st.cfg.Main, is.Branch)
		if err == nil {
			theirs[is.ID] = files
		}
	}
	blocking, warnings = tracker.Overlaps(self, st.files, all, theirs, func(o tracker.Issue) bool {
		w, err := workflowOf(o)
		return err == nil && w.WaitsForMerge(o.State)
	})
	return blocking, warnings, nil
}

func cmdGate(args []string) error {
	var o gateOpts
	fs, err := parseFlags("gate", o.define, args)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return callErr("gate", "unexpected %q; `andon gate` runs the gate from andon.yaml and takes only flags", fs.Args())
	}
	if o.issue != 0 && o.as == "" {
		return callErr("gate", "--issue needs --as, the role recording the pass (developer, by default)")
	}
	out, issueID, as := &o.out, &o.issue, &o.as
	cfg, err := load()
	if err != nil {
		return err
	}
	// The repo's own description is part of every gate: a doc that names a
	// missing file fails the build like a failing test does. So is the
	// secret scan, which no repo can turn off.
	checkProblems := append(repoCheck(cfg), secretProblems(cfg)...)
	r, runErr := gate.Run(".", cfg.Gate)
	if r.Tree == "" {
		return runErr // never ran: dirty tree or not a repo
	}
	gateErr := runErr
	if len(checkProblems) > 0 {
		var b strings.Builder
		b.WriteString("$ andon check\n")
		for _, p := range checkProblems {
			fmt.Fprintf(&b, "check problem: %s\n", p)
		}
		r.Output = b.String() + r.Output
		r.Cached = false
		runErr = errors.Join(fmt.Errorf("andon check: %d problem(s)", len(checkProblems)), runErr)
	}
	evidenceText := fmt.Sprintf("failing gate run on tree %s\n\n%s", r.Tree, r.Output) // names the code it ran on
	if runErr == nil {
		evidenceText = r.Evidence()
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(evidenceText), 0o644); err != nil {
			return err
		}
	}
	failures := 0
	switch {
	case runErr != nil:
		failures = len(checkProblems)
		if gateErr != nil {
			failures += countFailures(cfg.FailureLine, r.Output)
		}
		fmt.Print(r.Output)
	case r.Cached:
		fmt.Printf("gate: pass (cached; tree %.10s already passed)\n", r.Tree)
	default:
		fmt.Print(r.Output)
		fmt.Printf("gate: pass (tree %.10s)\n", r.Tree)
	}
	if *issueID != 0 {
		if err := recordPass(*issueID, *as, r.Tree, failures, cfg.FailureLine != "", *out, evidenceText); err != nil {
			return errors.Join(runErr, err)
		}
	}
	return runErr
}

// countFailures counts failing cases in gate output. A failed gate with no
// recognisable case lines (a format or vet failure) counts as one.
// countFailures counts the failing cases in a failed gate run: the lines
// failure_line matches, when the repo set one, or else one for the run.
func countFailures(pattern, output string) int {
	if pattern == "" {
		return 1
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return 1
	}
	if n := len(re.FindAllStringIndex(output, -1)); n > 0 {
		return n
	}
	return 1
}

func recordPass(id int, as, tree string, failures int, counted bool, outFile, text string) error {
	s, err := store()
	if err != nil {
		return err
	}
	if outFile == "" {
		f, err := os.CreateTemp("", "gate-*.txt")
		if err != nil {
			return err
		}
		_, werr := f.WriteString(text)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("writing the gate evidence: %w", werr)
		}
		outFile = f.Name()
	}
	sum, err := evStore().Put(outFile)
	if err != nil {
		return err
	}
	cur, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	cfg, _ := load()
	if cur == cfg.Main {
		return fmt.Errorf("build passes happen on the issue's branch, not on %s", cfg.Main)
	}
	is, err := s.Update(id, func(is tracker.Issue) (tracker.Issue, error) {
		w, err := workflowOf(is)
		if err != nil {
			return is, err
		}
		if is.Branch == "" {
			is.Branch = cur
		}
		if is.Branch != cur {
			return is, fmt.Errorf("#%d is built on branch %s, you are on %s", id, is.Branch, cur)
		}
		next, note, err := tracker.Pass(is, w, as, tree, failures, counted, tracker.Proof{Kind: tracker.FileEv, Ref: filepath.Base(outFile), Hash: sum}, time.Now().UTC())
		if note != "" {
			fmt.Println(note)
		}
		return next, err
	})
	if err != nil {
		return err
	}
	if is.State == tracker.NeedsPerson {
		fmt.Printf("#%d went to needs-person (the safety exit above): this run is in its history as the exit, not counted as a pass. Only the person can move it now: `andon issue move %d STATE --as person --reason \"...\"`\n", id, id)
	} else {
		fmt.Printf("recorded pass %d on #%d: %d failure(s), tree %.10s\n", is.Passes, id, failures, tree)
	}
	printIssue(is, false)
	return nil
}

func cmdVerify(args []string) error {
	err1 := cmdCheck()
	err2 := cmdBranch(args)
	err4 := verifyAudit()
	var err3 error
	if err1 == nil && err2 == nil {
		err3 = cmdGate(nil)
	}
	return errors.Join(err1, err2, err4, err3)
}

func cmdContext(paths []string) error {
	cfg, err := load()
	if err != nil {
		return err
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			_, _ = fmt.Fprintf(errOut(), "andon: note: %s does not exist yet; listing what applies to that path anyway\n", p)
		}
	}
	for _, it := range fctx.For(os.DirFS("."), cfg, paths) {
		fmt.Printf("%-40s %s\n", it.Path, it.Reason)
	}
	return nil
}

// cmdHook is the commit-msg check: the message names a role and every
// staged file is in that role's lane.
func cmdHook(args []string) error {
	if len(args) != 1 {
		return callErr("hook commit-msg", "usage: andon hook commit-msg FILE")
	}
	msg, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	// Read trailers as git does, so the hook, the branch rules and the audit
	// agree on what the role is.
	trailers, err := gitOut(".", "interpret-trailers", "--parse", args[0])
	if err != nil {
		return err
	}
	role := ""
	for line := range strings.SplitSeq(trailers, "\n") {
		if v, ok := strings.CutPrefix(line, "Role:"); ok {
			role = strings.TrimSpace(v)
		}
	}
	if role == "" {
		hint := ""
		if strings.Contains(string(msg), "\nRole:") {
			hint = "; the Role: line is there but not in the trailer block (the last paragraph), so git does not read it as a trailer"
		}
		return fmt.Errorf("commit message needs a `Role: <%s>` trailer%s", strings.Join(branch.Roles(cfg), "|"), hint)
	}
	out, err := gitOut(".", "diff", "--cached", "--name-only")
	if err != nil {
		return err
	}
	// A merge brings in files each checked when they were committed, so
	// whoever merges is not held to their lane for them.
	_, merging := gitOut(".", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	var bad []string
	for f := range strings.FieldsSeq(out) {
		if merging != nil && !branch.MayWrite(cfg, role, f) {
			bad = append(bad, f)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("role %s may not write: %s", role, strings.Join(bad, ", "))
	}
	var found []string
	for f := range strings.FieldsSeq(out) {
		if glob.Any(cfg.Ignore, f) {
			continue
		}
		staged, err := gitOut(".", "show", ":"+f)
		if err != nil {
			continue // deleted
		}
		for _, s := range secrets.Scan(f, staged) {
			found = append(found, s.String())
		}
	}
	if len(found) > 0 {
		return fmt.Errorf("refusing to commit a secret; once committed it is in history for good:\n  %s", strings.Join(found, "\n  "))
	}
	if role != "person" {
		return nil
	}
	var settings []string
	for f := range strings.FieldsSeq(out) {
		if branch.Guarded(f) {
			settings = append(settings, f)
		}
	}
	if len(settings) == 0 {
		return nil
	}
	how, err := confirmSettingsCommit(settings, cfg.Confirm())
	if err != nil {
		return err
	}
	// Mark the commit, so the audit can tell it from one that skipped this
	// hook (git commit --no-verify).
	_, err = gitOut(".", "interpret-trailers", "--in-place", "--if-exists", "replace", "--trailer", branch.ConfirmedTrailer+": "+how, args[0])
	return err
}

// secretProblems scans every tracked file outside the repo's data paths.
func secretProblems(cfg config.Config) []check.Problem {
	out, err := gitOut(".", "ls-files")
	if err != nil {
		return nil
	}
	var problems []check.Problem
	for f := range strings.SplitSeq(out, "\n") {
		if f == "" || glob.Any(cfg.Ignore, f) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil || len(b) > maxScanBytes {
			continue
		}
		for _, s := range secrets.Scan(f, string(b)) {
			problems = append(problems, check.Problem{Rule: "secret", Path: fmt.Sprintf("%s:%d", s.Path, s.Line), Msg: "looks like a " + s.Kind + "; keep the value in the secret manager and commit a reference to it"})
		}
	}
	return problems
}

const maxScanBytes = 1 << 20

func cmdRebase() error {
	cfg, err := load()
	if err != nil {
		return err
	}
	if cur, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD"); cur == cfg.Main {
		return fmt.Errorf("you are on %s; rebase runs on an issue's branch", cfg.Main)
	}
	if err := branch.Rebase(".", cfg.Main); err != nil {
		return err
	}
	head, _ := gitOut(".", "rev-parse", "--short", "HEAD")
	fmt.Printf("rebased onto %s, now at %s; rerun the gate for the new tree\n", cfg.Main, head)
	return nil
}

// redCheck proves the branch's tests fail without its code: it lays the
// branch's tests (its first code commit, and the tester's commits) over the
// point where it left main (branch.ForkPoint) and runs the red commands there, which must exit
// with a failure. It returns the history
// event that records the proof.
func redCheck(cfg config.Config, state string) (tracker.Event, error) {
	mb := branch.ForkPoint(".", "HEAD", cfg.Main)
	if mb == "" {
		return tracker.Event{}, fmt.Errorf("the red check needs where this branch left %s, and git finds no common commit with %s or origin's copy of it", cfg.Main, cfg.Main)
	}
	commits, err := branch.Read(".", mb)
	if err != nil {
		return tracker.Event{}, err
	}
	// No file name or language says which code is a test: the tests are the
	// branch's first code commit and what the tester committed.
	tests := branch.TestFiles(cfg, commits)
	cmds := cfg.Red
	if len(cmds) == 0 {
		cmds = cfg.Gate
	}
	r, err := red.Run(".", mb, tests, cmds)
	if err != nil {
		return tracker.Event{}, err
	}
	ok, note := red.Verdict(r, cfg.FailureLine)
	if !ok {
		return tracker.Event{}, fmt.Errorf("red check: %s", note)
	}
	f, err := os.CreateTemp("", "red-*.txt")
	if err != nil {
		return tracker.Event{}, err
	}
	_, werr := fmt.Fprintf(f, "andon-red: base=%s tests=%s\n%s\n%s", mb, strings.Join(tests, ","), note, r.Output)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return tracker.Event{}, fmt.Errorf("writing the red-check evidence: %w", werr)
	}
	sum, err := evStore().Put(f.Name())
	if err != nil {
		return tracker.Event{}, err
	}
	fmt.Println(note)
	return tracker.Event{From: state, To: state, Actor: "andon", Evidence: filepath.Base(f.Name()), EvidenceHash: sum, Note: note, At: time.Now().UTC()}, nil
}

// andonDir is andon's folder inside git's own directory: shared by every
// worktree of a clone, never committed, and out of sight of file searches.
func andonDir() (string, error) {
	common, err := gitOut(".", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(common, "andon"), nil
}

// trackerWhere is where issues are kept and what said so: ANDON_TRACKER,
// else andon.yaml's tracker, else .git/andon/issues.
func trackerWhere() (where, from string, err error) {
	if v := os.Getenv("ANDON_TRACKER"); v != "" {
		return v, "ANDON_TRACKER", nil
	}
	if cfg, err := config.Load("."); err == nil && cfg.Tracker != "" {
		return cfg.Tracker, "andon.yaml", nil
	}
	dir, err := andonDir()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(dir, "issues"), "the default", nil
}

// store is the tracker trackerWhere names: `github:OWNER/REPO` for GitHub
// Issues, anything else a local directory.
func store() (tracker.Backend, error) {
	where, from, err := trackerWhere()
	if err != nil {
		return nil, err
	}
	trace.Printf("tracker %s (from %s)", where, from)
	repo, ok := strings.CutPrefix(where, "github:")
	if !ok {
		return tracker.Local{Dir: where}, nil
	}
	if owner, name, ok := strings.Cut(repo, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, usageErr("for example github:my-org/my-app; for a folder instead, give its path", "the tracker %s (from %s) names no GitHub repository: after github: it needs OWNER/REPO", where, from)
	}
	gh := tracker.GitHub{Repo: repo, Run: tracker.GHCLI, Flow: workflowOf}
	if cfg, err := config.Load("."); err == nil && cfg.PersonGitHub != "" {
		gh.Approver = cfg.PersonGitHub
	}
	return gh, nil
}

// evStore is where evidence files go: ANDON_EVIDENCE, else beside a tracker
// folder someone named, else .git/andon/evidence, shared through the GitHub
// tracker when there is one.
func evStore() evidence.Store {
	if d := os.Getenv("ANDON_EVIDENCE"); d != "" {
		return evidence.Store{Dir: d}
	}
	if where, from, err := trackerWhere(); err == nil && from != "the default" && !strings.HasPrefix(where, "github:") {
		return evidence.Store{Dir: filepath.Join(where, "evidence")}
	}
	dir, _ := andonDir()
	st := evidence.Store{Dir: filepath.Join(dir, "evidence")}
	// A GitHub tracker is shared by every clone and machine, so the
	// evidence it names is too (B-TRACK-05).
	if where, _, err := trackerWhere(); err == nil {
		if repo, ok := strings.CutPrefix(where, "github:"); ok && evidenceRun != nil {
			st.Remote = tracker.GitHubEvidence{G: tracker.GitHub{Repo: repo, Run: evidenceRun}}
		}
	}
	return st
}

// cmdEvidenceShare sends the evidence files in this machine's folder to the
// tracker's shared copy (B-TRACK-05).
func cmdEvidenceShare(args []string) error {
	if len(args) > 0 {
		return callErr("evidence share", "`andon evidence share` takes no arguments")
	}
	st := evStore()
	n, err := st.ShareAll()
	if err != nil {
		return err
	}
	fmt.Printf("shared: %d evidence file(s) from %s\n", n, st.Dir)
	return nil
}

// evidenceRun runs gh for the shared evidence copy. Tests set it to nil, or
// to a fake.
var evidenceRun = tracker.GHCLI

// workflowExt is the extension a workflow copy is stored under.
const workflowExt = ".workflow.json"

// workflowOf is the workflow an issue follows: the copy saved when it was
// created, or, for an issue from before workflows were saved, the built-in
// one.
func workflowOf(is tracker.Issue) (tracker.Workflow, error) {
	if is.Workflow == "" {
		return tracker.Default(), nil
	}
	raw, err := evStore().Read(is.Workflow, workflowExt)
	if err != nil {
		return tracker.Workflow{}, fmt.Errorf("#%d's workflow: %w", is.ID, err)
	}
	var w tracker.Workflow
	if err := json.Unmarshal(raw, &w); err != nil {
		return tracker.Workflow{}, fmt.Errorf("#%d's workflow %.12s: %w", is.ID, is.Workflow, err)
	}
	return w.WithActors(), nil
}

// currentWorkflow is the repo's workflow as it is now, saved in the evidence
// store so a new issue can keep it. It returns the workflow and its hash.
func currentWorkflow(cfg config.Config) (tracker.Workflow, string, error) {
	w := cfg.Flow()
	sum, err := evStore().PutBytes(w.Canonical(), workflowExt)
	if err != nil {
		return w, "", fmt.Errorf("saving the workflow: %w", err)
	}
	return w, sum, nil
}

// withStore opens the tracker (see trackerWhere) before running an
// issue command.
func withStore(fn func(tracker.Backend, []string) error) func([]string) error {
	return func(args []string) error {
		s, err := store()
		if err != nil {
			return err
		}
		return fn(s, args)
	}
}

// issueNumber reads an issue number argument.
func issueNumber(arg string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil || n <= 0 {
		return 0, usageErr("issue numbers are plain numbers, as `andon issue list` shows them", "%q is not an issue number; give it as a number, e.g. 12", arg)
	}
	return n, nil
}

func issueShow(s tracker.Backend, args []string) error {
	if len(args) != 1 {
		return callErr("issue show", "usage: andon issue show N")
	}
	id, err := issueNumber(args[0])
	if err != nil {
		return err
	}
	is, err := s.Get(id)
	if err != nil {
		return err
	}
	printIssue(is, true)
	return nil
}

func issueList(s tracker.Backend, _ []string) error {
	all, err := s.All()
	for _, is := range all {
		printIssue(is, false)
	}
	if err == nil && len(all) == 0 {
		where, from, _ := trackerWhere()
		fmt.Printf("no issues yet in %s (the tracker, from %s); file one with `andon issue new`\n", where, from)
	}
	return err
}

// freeText reads a flag's text, from standard input when it is "-", and
// checks it (I-INPUT-01). A flag not given stays "".
func freeText(name, v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if v == "-" {
		var err error
		if v, err = text.Read(os.Stdin, text.MaxWords); err != nil {
			return "", fmt.Errorf("%s -: %w", name, err)
		}
	}
	return text.Clean(name, v, text.MaxWords, false)
}

func issueFind(s tracker.Backend, args []string) error {
	var o findOpts
	fs, err := parseFlags("issue find", o.define, args)
	if err != nil {
		return err
	}
	all, err := s.All()
	if err != nil {
		return err
	}
	next := func(is tracker.Issue) string {
		w, err := workflowOf(is)
		if err != nil {
			return ""
		}
		return w.Next(is.State)
	}
	found := tracker.Find(all, strings.Join(fs.Args(), " "), o.next, next)
	if len(found) == 0 {
		fmt.Println("no open issue matches; to file one, `andon issue new --as ROLE --type feature TITLE` (`andon help issue new`)")
		return nil
	}
	for _, is := range found {
		printIssue(is, false)
	}
	return nil
}

func issueReady(s tracker.Backend, _ []string) error {
	all, err := s.All()
	if err != nil {
		return err
	}
	ready := tracker.Ready(all, func(is tracker.Issue) tracker.Workflow {
		w, err := workflowOf(is)
		if err != nil {
			return tracker.Workflow{} // nobody's turn: it is listed under "" until its workflow is found
		}
		return w
	})
	if len(ready) == 0 {
		fmt.Println("nothing is ready: every open issue is blocked, or there are none (`andon issue list` shows them all)")
		return nil
	}
	actors := make([]string, 0, len(ready))
	for a := range ready {
		actors = append(actors, a)
	}
	sort.Strings(actors)
	for _, a := range actors {
		fmt.Printf("%s:\n", a)
		for _, is := range ready[a] {
			fmt.Print("  ")
			printIssue(is, false)
		}
	}
	return nil
}

func knownRole(cfg config.Config, r string) bool {
	return slices.Contains(branch.Roles(cfg), r)
}

// repoDir is the main checkout of the repo the command runs in, shared by
// all its worktrees.
func repoDir() string {
	common, err := gitOut(".", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	return filepath.Dir(common)
}

func issueNew(s tracker.Backend, args []string) error {
	var o newOpts
	fs, err := parseFlags("issue new", o.define, args)
	if err != nil {
		return err
	}
	as, typ, parent, branchName := &o.as, &o.typ, &o.parent, &o.branch
	cfg, err := load()
	if err != nil {
		return fmt.Errorf("run inside the repo the issue is for: %w", err)
	}
	for _, a := range fs.Args() {
		if strings.HasPrefix(a, "--") {
			return fmt.Errorf("%q comes after the title, so it would be read as part of it; put every flag before the title", a)
		}
	}
	if fs.NArg() == 0 || !knownRole(cfg, *as) {
		return callErr("issue new", "usage: issue new --as ROLE --type TYPE TITLE (ROLE one of %v)", branch.Roles(cfg))
	}
	flow, flowHash, err := currentWorkflow(cfg)
	if err != nil {
		return err
	}
	start, err := flow.StartOf(*typ)
	if err != nil {
		return err
	}
	var blockers []int
	if o.blocked != "" {
		for b := range strings.SplitSeq(o.blocked, ",") {
			n, err := issueNumber(strings.TrimSpace(b))
			if err != nil {
				return fmt.Errorf("--blocked-by: %w", err)
			}
			blockers = append(blockers, n)
		}
	}
	title, err := text.Clean("the title", strings.Join(fs.Args(), " "), text.MaxTitle, true)
	if err != nil {
		return err
	}
	warnSimilar(s, cfg.Name, title)
	is, err := s.Create(func(int) tracker.Issue {
		return tracker.Issue{Title: title, Type: *typ, Repo: cfg.Name, Dir: repoDir(),
			State: start, Parent: *parent, BlockedBy: blockers, CreatedBy: *as, Branch: *branchName, Workflow: flowHash}
	})
	if err != nil {
		return err
	}
	printIssue(is, false)
	return nil
}

func issueMove(s tracker.Backend, args []string) error {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return callErr("issue move", "usage: andon issue move N STATE --as ROLE [flags]: the number and the state come first")
	}
	id, err := issueNumber(args[0])
	if err != nil {
		return err
	}
	to := args[1]
	var o moveOpts
	fs, err := parseFlags("issue move", o.define, args[2:])
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return callErr("issue move", "unexpected %q; quote a reason with spaces as one argument, e.g. --reason \"the spec is silent on refunds\"", fs.Args())
	}
	if o.as == "" {
		return callErr("issue move", "--as is required: the role making the move")
	}
	given := 0
	for _, v := range []string{o.evidence, o.reason, o.spec} {
		if v != "" {
			given++
		}
	}
	if given > 1 {
		return callErr("issue move", "give at most one of --evidence, --reason and --spec; a move records one piece of evidence")
	}
	if o.said != "" && o.as != "person" {
		return callErr("issue move", "--said relays the person's words, so it goes only with --as person; a role's move needs none")
	}
	if len(o.then) > 0 && o.as != "person" {
		return callErr("issue move", "--then chains the person's own moves under one confirmation, so it goes only with --as person; an agent makes one move at a time")
	}
	if o.comment != "" && o.as != "person" {
		return callErr("issue move", "--comment is the person's own comment confirming their move, so it goes only with --as person; a role's move needs none")
	}
	if o.comment != "" && o.said != "" {
		return callErr("issue move", "give one of --said and --comment: each confirms the person's move on its own")
	}
	if o.said == "-" && o.reason == "-" {
		return callErr("issue move", "only one of --said and --reason can read standard input; give the other as text")
	}
	if o.said, err = freeText("--said", o.said); err != nil {
		return err
	}
	if o.reason, err = freeText("--reason", o.reason); err != nil {
		return err
	}
	if o.spinOff != "" {
		if o.spinOff, err = text.Clean("--spin-off", o.spinOff, text.MaxTitle, true); err != nil {
			return err
		}
	}
	as, evFile, reason, spec, spinOff := &o.as, &o.evidence, &o.reason, &o.spec, &o.spinOff
	current, err := s.Get(id)
	if err != nil {
		return err
	}
	if to == tracker.Done {
		// A merged pull request that closed the issue is the move to done,
		// whoever asks for it (B-WORKFLOW-04).
		if w, err := workflowOf(current); err == nil {
			if moved, err := pickUpMerge(s, current, w); err != nil || moved {
				return err
			}
		}
	}
	if *as != "person" {
		if f := issueFindings(s, current); len(f) > 0 {
			return fmt.Errorf("audit: #%d's record does not hold up, so no agent may move it:\n  %s\na person pulls it with `issue move %d needs-person --as person --reason ...`", id, strings.Join(f, "\n  "), id)
		}
	}
	w, err := workflowOf(current)
	if err != nil {
		return err
	}
	var approval tracker.Approval
	if o.comment != "" {
		if approval, err = commentConfirms(s, current, w, to, o.comment); err != nil {
			return err
		}
		if approval.Verb == "revise" && *reason == "" {
			*reason = approval.Reason
		}
	}
	p, err := proof(current, *evFile, *reason, *spec)
	if err != nil {
		return err
	}
	targets := append([]string{to}, o.then...)
	if err := chainAllowed(current, w, targets, *as, p); err != nil {
		return err
	}
	mode := "dialog"
	if cfg, err := load(); err == nil {
		mode = cfg.Confirm()
	}
	switch {
	case o.said != "" && mode != "agent":
		return fmt.Errorf("this repo's andon.yaml has person_confirm: %s, so relayed words (--said) cannot make the person's move: that needs person_confirm: agent, which only the person sets. Ask the person to confirm the move themselves", mode)
	case o.said != "":
		p.Said = o.said
	case o.comment != "":
		p.Approved = approval.Record()
	case *as == "person":
		if p.Prompted = takeHarnessPass(append([]string{"issue", "move"}, args...)); p.Prompted != "" {
			break
		}
		if p.ActedFor, err = confirmPerson(moveQuestion(current, targets), mode); err != nil {
			return err
		}
	}
	var is tracker.Issue
	for _, t := range targets {
		if is, err = moveStep(s, id, t, *as, p, w); err != nil {
			return err
		}
	}
	if *spinOff != "" {
		warnSimilar(s, is.Repo, *spinOff)
		cfg, err := load()
		if err != nil {
			return err
		}
		flow, flowHash, err := currentWorkflow(cfg)
		if err != nil {
			return err
		}
		start, err := flow.StartOf("feature")
		if err != nil {
			return fmt.Errorf("--spin-off files a feature: %w", err)
		}
		child, err := s.Create(func(int) tracker.Issue {
			return tracker.Issue{Title: *spinOff, Type: "feature", Repo: is.Repo, Dir: is.Dir, State: start, Parent: is.ID, CreatedBy: *as, Workflow: flowHash,
				History: []tracker.Event{{To: start, Actor: *as, Evidence: p.Ref, EvidenceHash: p.Hash, Note: fmt.Sprintf("spun off from #%d", is.ID), At: time.Now().UTC()}}}
		})
		if err != nil {
			return err
		}
		fmt.Print("spun off: ")
		printIssue(child, false)
	}
	return nil
}

// moveStep makes one move of issue id to state to, after running the checks
// that move needs.
func moveStep(s tracker.Backend, id int, to, as string, p tracker.Proof, w tracker.Workflow) (tracker.Issue, error) {
	var checks []string
	current, err := s.Get(id)
	if err != nil {
		return tracker.Issue{}, err
	}
	if e, err := w.Edge(current.State, to); err == nil {
		checks = e.Checks
	}
	if slices.Contains(checks, tracker.CheckSpecIDsUnique) {
		if cfg, err := load(); err == nil {
			if c := specCollisions(cfg); len(c) > 0 {
				for _, p := range c {
					fmt.Println(p)
				}
				return tracker.Issue{}, fmt.Errorf("spec IDs collide with another open branch")
			}
		}
	}
	if err := branchChecks(current, checks); err != nil {
		return tracker.Issue{}, err
	}
	if slices.Contains(checks, tracker.CheckPRGreen) {
		branchName, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
		head, _ := gitOut(".", "rev-parse", "HEAD")
		if err := prGreen(s, branchName, head); err != nil {
			return tracker.Issue{}, err
		}
	}
	proofEvent, proofMD, err := evidenceChecks(current, checks, p, w)
	if err != nil {
		return tracker.Issue{}, err
	}
	var redEvent *tracker.Event
	if slices.Contains(checks, tracker.CheckRed) {
		cfg, err := load()
		if err != nil {
			return tracker.Issue{}, err
		}
		e, err := redCheck(cfg, current.State)
		if err != nil {
			return tracker.Issue{}, err
		}
		redEvent = &e
	}
	cur, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	var note string
	is, err := s.Update(id, func(is tracker.Issue) (tracker.Issue, error) {
		// In the order they ran: the audit refuses a record whose times run
		// backwards, and nobody could move the issue again.
		if proofEvent != nil {
			is.History = append(is.History, *proofEvent)
		}
		if redEvent != nil {
			is.History = append(is.History, *redEvent)
		}
		next, n, err := tracker.Move(is, w, to, as, p, time.Now().UTC())
		note = n
		if err == nil && next.Branch == "" && to == w.BuildState && cur != "" && cur != "HEAD" {
			if cfg, cerr := load(); cerr == nil && cur != cfg.Main {
				next.Branch = cur
			}
		}
		return next, err
	})
	if err != nil {
		return tracker.Issue{}, err
	}
	if note != "" {
		fmt.Println(note)
	}
	postProof(s, id, proofMD)
	postForApproval(s, id, to, cur, p, w)
	printIssue(is, false)
	return is, nil
}

// evidenceChecks runs the checks that make "done" checkable: the spec was
// questioned (spec-questioned), the tester's tests are kept (tests-kept),
// and each item is proven before the code (accepted) or before and after
// (proven). A proof run returns the event that records it and its table.
func evidenceChecks(is tracker.Issue, checks []string, p tracker.Proof, w tracker.Workflow) (*tracker.Event, string, error) {
	wants := func(c string) bool { return slices.Contains(checks, c) }
	if !wants(tracker.CheckQuestioned) && !wants(tracker.CheckTestsKept) && !wants(tracker.CheckAccepted) && !wants(tracker.CheckProven) {
		return nil, "", nil
	}
	cfg, err := load()
	if err != nil {
		return nil, "", err
	}
	if wants(tracker.CheckQuestioned) {
		if err := questioned(cfg, is, p); err != nil {
			return nil, "", err
		}
	}
	if wants(tracker.CheckTestsKept) {
		if err := testsKept(cfg); err != nil {
			return nil, "", err
		}
	}
	if !wants(tracker.CheckAccepted) && !wants(tracker.CheckProven) {
		return nil, "", nil
	}
	e, md, err := proveIssue(cfg, is, w, wants(tracker.CheckProven))
	if err != nil {
		return nil, "", err
	}
	return &e, md, nil
}

// chainAllowed checks, without changing anything, that the issue can make
// each move in targets in turn, so a chain is refused whole before the
// person is asked.
func chainAllowed(is tracker.Issue, w tracker.Workflow, targets []string, as string, p tracker.Proof) error {
	for _, t := range targets {
		next, _, err := tracker.Move(is, w, t, as, p, time.Now().UTC())
		if err != nil {
			if len(targets) > 1 {
				return fmt.Errorf("the chain %s → %s is refused, and nothing changed: %w", is.State, strings.Join(targets, " → "), err)
			}
			return err
		}
		is = next
	}
	return nil
}

// moveQuestion names a person's move, or chain of moves, in plain words.
func moveQuestion(is tracker.Issue, targets []string) string {
	return fmt.Sprintf("As the person: move #%d “%s” from %s to %s. Approve?", is.ID, is.Title, is.State, strings.Join(targets, ", then "))
}

// branchChecks runs the checks a move lists that look at the branch: its
// rules, whether it includes main, and overlap with branches waiting to
// merge.
func branchChecks(is tracker.Issue, checks []string) error {
	wants := func(c string) bool { return slices.Contains(checks, c) }
	if !wants(tracker.CheckBranchRules) && !wants(tracker.CheckIncludesMain) && !wants(tracker.CheckNoOverlap) {
		return nil
	}
	st, problems, err := readBranch("")
	if err != nil {
		return err
	}
	if wants(tracker.CheckBranchRules) {
		if len(problems) > 0 {
			for _, p := range problems {
				fmt.Println(p)
			}
			return fmt.Errorf("`andon branch` has %d problem(s)", len(problems))
		}
		if err := tracker.LearnedNoneRefused(is, branch.LearnedNoneOnly(st.commits)); err != nil {
			return err
		}
	}
	if wants(tracker.CheckIncludesMain) && !branch.Contains(".", st.cfg.Main) {
		return fmt.Errorf("the branch does not contain the tip of %s; rebase it, rerun the gate, then move", st.cfg.Main)
	}
	if wants(tracker.CheckNoOverlap) {
		blocking, _, err := overlapsHere(st)
		if err != nil {
			return err
		}
		if len(blocking) > 0 {
			return fmt.Errorf("overlap: %s", strings.Join(blocking, "; "))
		}
	}
	return nil
}

var ttyPath = "/dev/tty"

// confirmPerson asks the person to confirm their move, as the repo's
// person_confirm says: a dialog, falling back to the terminal, or the
// terminal alone. question names the move. ANDON_ACT_FOR_PERSON stands in
// for the person only when andon itself is tested; its reason is returned to
// be recorded.
func confirmPerson(question, mode string) (string, error) {
	if why := os.Getenv("ANDON_ACT_FOR_PERSON"); why != "" {
		why, err := text.Clean("ANDON_ACT_FOR_PERSON", why, text.MaxWords, false)
		if err != nil {
			return "", err
		}
		if len(strings.Fields(why)) < 3 {
			return "", fmt.Errorf("ANDON_ACT_FOR_PERSON needs a reason of at least three words")
		}
		return why, nil
	}
	how, err := askPerson(question, mode)
	if errors.Is(err, errNoTerminal) {
		return "", fmt.Errorf("a person move needs the person to confirm it, and there is no dialog to show it in and no terminal to ask at. The person runs this same command in their own terminal; an agent stops here and asks them, or, in a repo with person_confirm: agent, relays their answer with --said")
	}
	if err != nil {
		return "", err
	}
	trace.Printf("person move confirmed %s", how)
	return "", nil
}

// askPerson asks question and says how it was confirmed: "in a dialog" or
// "at a terminal". With mode terminal, no dialog is tried.
func askPerson(question, mode string) (string, error) {
	if mode != "terminal" {
		switch askDialog(question) {
		case confirm.Approved:
			return "in a dialog", nil
		case confirm.Declined:
			return "", errors.New("not confirmed: the dialog was cancelled or not answered; nothing changed")
		}
	}
	typed, err := askAtTerminal(question + " Type yes to confirm: ")
	if err != nil {
		return "", err
	}
	if !affirmed(typed) {
		return "", errors.New("not confirmed; nothing changed")
	}
	return "at a terminal", nil
}

// affirmed is the one word every andon prompt takes: yes, or y.
func affirmed(typed string) bool {
	t := strings.ToLower(strings.TrimSpace(typed))
	return t == "yes" || t == "y"
}

// dialogTimeout is how long a dialog waits for the person.
const dialogTimeout = 5 * time.Minute

// askDialog shows question in the system's own dialog. Tests replace it.
var askDialog = func(question string) confirm.Answer {
	ctx, cancel := context.WithTimeout(context.Background(), dialogTimeout)
	defer cancel()
	return confirm.Ask(ctx, confirm.System(runtime.GOOS), question, confirm.Run)
}

var errNoTerminal = errors.New("no terminal")

// askAtTerminal asks the person a question at the controlling terminal and
// returns the word typed. It reads the terminal, not stdin: a pipe or
// /dev/null cannot answer, and a process with no terminal, such as an
// agent's shell, cannot open one. Tests replace it.
var askAtTerminal = func(question string) (string, error) {
	tty, err := os.OpenFile(ttyPath, os.O_RDWR, 0)
	if err != nil {
		return "", errNoTerminal
	}
	defer func() { _ = tty.Close() }()
	if _, err := io.WriteString(tty, question); err != nil {
		return "", fmt.Errorf("asking at the terminal: %w", err)
	}
	var typed string
	if _, err := fmt.Fscanln(tty, &typed); err != nil {
		return "", fmt.Errorf("no answer")
	}
	return typed, nil
}

// confirmSettingsCommit: a person commit that changes andon's own settings
// needs the person to confirm it, in a dialog or at a terminal, whatever
// person_confirm says: with agent, an agent could otherwise switch that
// setting on for itself. Nothing lets an agent past this. It says how it
// was confirmed.
func confirmSettingsCommit(files []string, mode string) (string, error) {
	if mode == "agent" {
		mode = "dialog"
	}
	how, err := askPerson(fmt.Sprintf("As the person: commit this change to andon's own settings (%s)? Agents never make this commit.", strings.Join(files, ", ")), mode)
	if errors.Is(err, errNoTerminal) {
		return "", fmt.Errorf("a commit marked `Role: person` that changes andon's settings (%s) needs the person to confirm it, and there is no dialog to show it in and no terminal to ask at. The person makes this commit themselves; an agent stops here and asks them. Nothing lets an agent past this", strings.Join(files, ", "))
	}
	if err != nil {
		return "", fmt.Errorf("%w; nothing was committed", err)
	}
	return how, nil
}

// proof turns flags into evidence, verifying what can be verified: a gate
// file must prove a pass for the repo's current tree, a spec ID must exist
// in this repo's standing spec, and every file goes to the evidence store.
func proof(is tracker.Issue, file, reason, spec string) (tracker.Proof, error) {
	switch {
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return tracker.Proof{}, err
		}
		if len(strings.TrimSpace(string(b))) == 0 {
			return tracker.Proof{}, fmt.Errorf("evidence file %s is empty", file)
		}
		p := tracker.Proof{Kind: tracker.FileEv, Ref: filepath.Base(file)}
		if strings.HasPrefix(string(b), gate.Header) {
			_, tree, err := gate.Verify(b)
			if err != nil {
				return tracker.Proof{}, err
			}
			p.Kind, p.Tree = tracker.GateEv, tree
		}
		if p.Hash, err = evStore().Put(file); err != nil {
			return tracker.Proof{}, err
		}
		return p, nil
	case spec != "":
		cfg, err := load()
		if err != nil {
			return tracker.Proof{}, fmt.Errorf("--spec is checked against the repo you run in: %w", err)
		}
		if cfg.Name != is.Repo {
			return tracker.Proof{}, fmt.Errorf("#%d is for %s; this is %s", is.ID, is.Repo, cfg.Name)
		}
		tr, _ := check.TraceSpec(workTree(), cfg, nil)
		if slices.Contains(tr.IDs, spec) {
			b, _ := os.ReadFile(cfg.Spec)
			return tracker.Proof{Kind: tracker.SpecEv, Ref: spec, Hash: gate.Hash(b)}, nil
		}
		return tracker.Proof{}, fmt.Errorf("%s is not in %s; add it (as pm) and commit first", spec, cfg.Spec)
	case reason != "":
		return tracker.Proof{Kind: tracker.ReasonEv, Ref: reason}, nil
	}
	return tracker.Proof{}, nil
}

func issueBrief(s tracker.Backend, args []string) error {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		return callErr("issue brief", "usage: andon issue brief N [--dir DIR]: the number comes first")
	}
	id, err := issueNumber(args[0])
	if err != nil {
		return err
	}
	var o briefOpts
	fs, err := parseFlags("issue brief", o.define, args[1:])
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return callErr("issue brief", "unexpected %q; `andon issue brief` takes one issue number", fs.Args())
	}
	dir := &o.dir
	is, err := s.Get(id)
	if err != nil {
		return err
	}
	w, err := workflowOf(is)
	if err != nil {
		return err
	}
	if moved, err := pickUpMerge(s, is, w); err != nil || moved {
		// A merge leaves the issue done: there is no next step to brief.
		return err
	}
	role := w.Next(is.State)
	if role == "person" {
		moved, err := pickUpComment(s, is, w)
		if err != nil {
			return err
		}
		if moved {
			if is, err = s.Get(id); err != nil {
				return err
			}
			role = w.Next(is.State)
		}
	}
	if role == "person" || is.State == tracker.Done {
		return fmt.Errorf("#%d is %s; the next step is the person's, not an agent's: %s", id, is.State, personNext(is, w))
	}
	if *dir == "" {
		*dir = worktreeFor(is)
	}
	common, contract, err := instructions(*dir, role)
	if err != nil {
		return err
	}
	self, _ := os.Executable()
	fmt.Printf("You are the %s for issue #%d.\n\n", role, id)
	fmt.Printf("Work in: %s\n", *dir)
	if warning := hooksWarning(*dir); warning != "" {
		fmt.Print(warning)
	}
	cur, curErr := gitOut(*dir, "rev-parse", "--abbrev-ref", "HEAD")
	switch {
	case is.Branch != "" && curErr == nil && cur == is.Branch:
		fmt.Printf("Branch: %s (already checked out there; commit only to it, never to the main branch)\n", is.Branch)
	case is.Branch != "":
		fmt.Printf("Branch: %s, but %s is not on it. Before changing anything, run git switch %s there (if git says it is checked out elsewhere, work in that checkout instead). Commit only to %s, never to the main branch.\n", is.Branch, *dir, is.Branch, is.Branch)
	case curErr == nil && cur != "HEAD" && cur != mainBranch(*dir):
		fmt.Printf("Branch: none recorded yet; %s is on branch %s. If that branch is for this issue, keep working on it: andon records it on the issue when it enters %s from there. Never commit to the main branch.\n", *dir, cur, w.BuildState)
	default:
		fmt.Printf("Branch: none recorded yet. Never commit to the main branch. If you will commit, check out a branch of your own first (git switch -c issue-%d); andon records it on the issue when it enters %s from that branch. If you cannot create a branch, stop and ask the person.\n", is.ID, w.BuildState)
	}
	var exports strings.Builder
	exports.WriteString("PATH=" + filepath.Dir(self) + ":$PATH")
	for _, v := range []string{"ANDON_TRACKER", "ANDON_EVIDENCE"} { // overrides this shell has; andon.yaml has the rest
		if val := os.Getenv(v); val != "" {
			exports.WriteString(" " + v + "=" + trace.Command([]string{val}))
		}
	}
	fmt.Printf("Start every shell command with this, so `andon` and the git hooks work:\n\n    export %s\n\n", exports.String())
	fmt.Println("## The issue")
	fmt.Println()
	printIssue(is, true)
	fmt.Printf("\nEvidence files are in the evidence store, named by hash: %s/<hash><ext>\n\n", evStore().Dir)
	fmt.Println(string(common))
	fmt.Println(string(contract))
	return nil
}

// mainBranch is the branch work merges into in dir, "main" if unknown.
func mainBranch(dir string) string {
	if cfg, err := config.Load(dir); err == nil {
		return cfg.Main
	}
	return "main"
}

// personNext says which command the person runs next on an issue.
func personNext(is tracker.Issue, w tracker.Workflow) string {
	switch is.State {
	case tracker.Done:
		return "nothing; it is done"
	case tracker.NeedsPerson:
		return fmt.Sprintf("they decide what happens and run `andon issue move %d STATE --as person --reason \"...\"` to put it in any state", is.ID)
	}
	var cmds []string
	for _, e := range w.Moves {
		if e.From == is.State {
			cmds = append(cmds, fmt.Sprintf("`andon issue move %d %s --as person`", is.ID, e.To))
		}
	}
	return "ask the person, in plain words, which they choose; relay their answer by adding --said \"<their exact words>\" to " + strings.Join(cmds, " or ") + ", or they run it in their own terminal"
}

// instructions are the shared and the role's own instructions for a brief:
// the repo's files when its andon.yaml lists roles, otherwise the copies
// built into andon.
func instructions(dir, role string) (common, own []byte, err error) {
	cfg, cerr := config.Load(dir)
	if cerr != nil || len(cfg.Roles) == 0 {
		common, _ = scaffold.BuiltinRole("common")
		own, err = scaffold.BuiltinRole(role)
		if err != nil {
			return nil, nil, fmt.Errorf("no built-in instructions for role %q, and the repo's andon.yaml lists no roles", role)
		}
		return common, own, nil
	}
	r, ok := cfg.Roles[role]
	if !ok {
		return nil, nil, fmt.Errorf("the next step belongs to %q, which is not a role in %s's andon.yaml; a person adds it, or moves the issue", role, dir)
	}
	if cfg.SharedInstructions != "" {
		if common, err = os.ReadFile(filepath.Join(dir, cfg.SharedInstructions)); err != nil {
			return nil, nil, fmt.Errorf("shared_instructions: %w", err)
		}
	}
	if own, err = os.ReadFile(filepath.Join(dir, r.Instructions)); err != nil {
		return nil, nil, fmt.Errorf("roles: %s: instructions: %w", role, err)
	}
	return common, own, nil
}

// worktreeFor finds the checkout where the issue's branch is checked out,
// else the checkout the command runs in when it is a worktree of the
// issue's repo (agents usually work in worktrees, and the main checkout is
// shared), else the repo's main checkout.
func worktreeFor(is tracker.Issue) string {
	if is.Dir == "" {
		// A GitHub record keeps no path: the repo is the one andon runs in.
		is.Dir = repoDir()
	}
	fallback := is.Dir
	if here, err := gitOut(".", "rev-parse", "--show-toplevel"); err == nil && sameRepo(here, is.Dir) {
		fallback = here
	}
	if is.Branch == "" || is.Dir == "" {
		return fallback
	}
	out, err := gitOut(is.Dir, "worktree", "list", "--porcelain")
	if err != nil {
		return fallback
	}
	path := ""
	for line := range strings.SplitSeq(out, "\n") {
		if v, ok := strings.CutPrefix(line, "worktree "); ok {
			path = v
		}
		if line == "branch refs/heads/"+is.Branch {
			return path
		}
	}
	return fallback
}

// sameRepo reports whether two checkouts are worktrees of one clone.
func sameRepo(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca, errA := gitOut(a, "rev-parse", "--path-format=absolute", "--git-common-dir")
	cb, errB := gitOut(b, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return errA == nil && errB == nil && ca == cb
}

func printIssue(is tracker.Issue, full bool) {
	w, err := workflowOf(is)
	next := w.Next(is.State)
	if next == "" {
		next = "nobody"
	}
	if err != nil {
		next = "? (" + err.Error() + ")"
	}
	fmt.Printf("#%d [%s] %s (%s, %s) next: %s\n", is.ID, is.State, text.OneLine(is.Title), is.Type, is.Repo, next)
	if !full {
		return
	}
	if is.Branch != "" {
		fmt.Printf("  branch: %s\n", is.Branch)
	}
	if is.Parent != 0 {
		fmt.Printf("  parent: #%d\n", is.Parent)
	}
	for _, e := range is.History {
		line := fmt.Sprintf("  %s  %-10s %s → %s", e.At.Format("15:04:05"), e.Actor, e.From, e.To)
		switch {
		case e.EvidenceHash != "" && len(e.EvidenceHash) >= 12:
			line += fmt.Sprintf("  evidence: %s (%.12s)", text.OneLine(e.Evidence), e.EvidenceHash)
		case e.Evidence != "":
			line += "  " + text.OneLine(e.Evidence)
		}
		if e.Note != "" {
			line += "  (" + text.OneLine(e.Note) + ")"
		}
		if e.ActedFor != "" {
			line += "  [an agent acted for the person: " + text.OneLine(e.ActedFor) + "]"
		}
		if e.Said != "" {
			line += "  [relayed by an agent]"
		}
		if e.Prompted != "" {
			line += "  [confirmed " + text.OneLine(e.Prompted) + "]"
		}
		if e.Approved != "" {
			line += "  [confirmed on GitHub: " + text.OneLine(e.Approved) + "]"
		}
		fmt.Println(line)
	}
	for k, v := range is.Returns {
		fmt.Printf("  returns %s: %d of %d\n", k, v, w.MaxReturns)
	}
}

// repoCheck runs the doc checks on the current folder, asking git which
// paths the repo ignores.
func repoCheck(cfg config.Config) []check.Problem {
	return check.RunWith(workTree(), cfg, gitIgnored)
}

// gitIgnored returns the paths, of those given, that the repo's .gitignore
// files cover, whether or not they exist. Outside a git repo it returns none.
func gitIgnored(paths []string) map[string]bool {
	cmd := exec.Command("git", "check-ignore", "--no-index", "--stdin")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	out, _ := trace.Output(cmd) // exit status 1 means none is ignored
	ignored := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		ignored[strings.TrimSuffix(line, "\n")] = true
	}
	return ignored
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := trace.CombinedOutput(cmd)
	if err != nil {
		return "", trace.Failed(cmd.Args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// warnSimilar names open issues that look like the one being filed. The
// filer decides; a duplicate is cheaper to close than to build twice.
func warnSimilar(s tracker.Backend, repo, title string) {
	all, err := s.All()
	if err != nil {
		return
	}
	for _, o := range tracker.Similar(repo, title, all) {
		fmt.Printf("note: #%d (%s) looks like the same issue: %q; if it is, add to it instead\n", o.ID, o.State, o.Title)
	}
}

// auditFindings is everything the audit can find in the repo it runs in and
// its issues: commits since adoption that break the commit rules, issue
// histories that do not replay through the graph, and evidence that is gone
// or changed.
func auditFindings() []string {
	blocking, elsewhere := pushFindings()
	return append(elsewhere, blocking...)
}

// pushFindings is the audit split for a push: findings this push can
// fix, and the rest (elsewhere): commits already on the main branch, which
// no push can change, and issues not built on this branch.
func pushFindings() (blocking, elsewhere []string) {
	cfg, err := load()
	if err != nil {
		return []string{err.Error()}, nil
	}
	commits, err := branch.Read(".", cfg.AdoptedAt)
	if err != nil {
		return []string{err.Error()}, nil
	}
	added, err := branch.Added(".", cfg.AdoptedAt)
	if err != nil {
		return []string{err.Error()}, nil
	}
	merged := mainCommits(cfg)
	for _, c := range commits {
		found := commitFindings(cfg, c, added[c.Hash])
		if merged[c.Hash] {
			elsewhere = append(elsewhere, found...)
		} else {
			blocking = append(blocking, found...)
		}
	}
	s, err := store()
	if err != nil {
		return append(blocking, err.Error()), elsewhere
	}
	all, err := s.All()
	if err != nil {
		return append(blocking, err.Error()), elsewhere
	}
	current, _ := gitOut(".", "rev-parse", "--abbrev-ref", "HEAD")
	current = strings.TrimSpace(current)
	for _, is := range all {
		if is.Repo != cfg.Name {
			continue
		}
		if is.Branch != "" && is.Branch == current {
			blocking = append(blocking, issueFindings(s, is)...)
		} else {
			elsewhere = append(elsewhere, issueFindings(s, is)...)
		}
	}
	return blocking, elsewhere
}

// commitFindings audits one commit: its role and lane, and the lines it
// adds for secrets.
func commitFindings(cfg config.Config, c branch.Commit, added map[string]string) []string {
	var out []string
	for _, p := range branch.Audit(cfg, []branch.Commit{c}) {
		out = append(out, p.String())
	}
	for path, text := range added {
		if glob.Any(cfg.Ignore, path) {
			continue
		}
		for _, f := range secrets.Scan(path, text) {
			out = append(out, fmt.Sprintf("secret: %.7s: adds what looks like a %s to %s; rotate it, it is in the history", c.Hash, f.Kind, path))
		}
	}
	return out
}

// mainCommits are the commits since adoption already on the main branch:
// origin's copy when there is one, else the local branch.
func mainCommits(cfg config.Config) map[string]bool {
	ref := "origin/" + cfg.Main
	if _, err := gitOut(".", "rev-parse", "-q", "--verify", ref); err != nil {
		ref = cfg.Main
	}
	rng := ref
	if cfg.AdoptedAt != "" {
		rng = cfg.AdoptedAt + ".." + ref
	}
	out, err := gitOut(".", "rev-list", rng)
	merged := map[string]bool{}
	if err != nil {
		return merged
	}
	for h := range strings.FieldsSeq(out) {
		merged[h] = true
	}
	return merged
}

// issueFindings audits one issue: its history replays, each piece of
// evidence it names is still in the store with the bytes it was hashed from,
// and, where the tracker can tell, nothing changed it around andon.
func issueFindings(s tracker.Backend, is tracker.Issue) []string {
	w, err := workflowOf(is)
	if err != nil {
		return []string{err.Error()}
	}
	out := tracker.Audit(is, w)
	if v, ok := s.(tracker.Verifier); ok {
		out = append(out, v.Verify(is)...)
	}
	for i, e := range is.History {
		// A move that takes a spec ID records the spec file's hash, not a
		// stored file.
		if edge, err := w.Edge(e.From, e.To); e.EvidenceHash == "" || (err == nil && slices.Equal(edge.Accepts, []string{tracker.SpecEv})) {
			continue
		}
		if err := evStore().Verify(e.EvidenceHash, e.Evidence); err != nil {
			out = append(out, fmt.Sprintf("#%d event %d: %v", is.ID, i+1, err))
		}
	}
	return out
}

func cmdAudit() error {
	findings := auditFindings()
	if len(findings) == 0 {
		fmt.Println("audit: ok")
		return nil
	}
	for _, f := range findings {
		fmt.Println("audit:", f)
	}
	return fmt.Errorf("audit: %d finding(s)", len(findings))
}

// verifyAudit is the audit as a push sees it: findings about commits
// already on main are shown, and only the rest fail.
func verifyAudit() error {
	blocking, elsewhere := pushFindings()
	for _, f := range elsewhere {
		fmt.Println("audit (on main or another branch's issue; this push cannot change it):", f)
	}
	if len(blocking) == 0 {
		fmt.Println("audit: ok")
		return nil
	}
	for _, f := range blocking {
		fmt.Println("audit:", f)
	}
	return fmt.Errorf("audit: %d finding(s)", len(blocking))
}

// guide prints docs/process/guide.md with its tables filled from the rules
// andon enforces: the graph, the lanes for cfg, and the caps.
func guide(w io.Writer, cfg config.Config) error {
	flow := cfg.Flow()
	lanes := branch.Lanes(cfg)
	var lines []string
	for _, r := range cfg.RoleNames() {
		l := fmt.Sprintf("- **%s** writes %s", r, strings.Join(slices.Compact(slices.Sorted(slices.Values(lanes[r].Write))), ", "))
		if len(lanes[r].NeverWrite) > 0 {
			l += "; never " + strings.Join(slices.Compact(slices.Sorted(slices.Values(lanes[r].NeverWrite))), ", ")
		}
		lines = append(lines, l)
	}
	lines = append(lines, "- **person** writes anything")
	types := slices.Sorted(maps.Keys(flow.Start))
	var checks []string
	for _, c := range slices.Sorted(maps.Keys(tracker.CheckNames)) {
		checks = append(checks, fmt.Sprintf("- `%s`: %s", c, tracker.CheckNames[c]))
	}
	here := "This repo's" // outside a repo, cmdGuide passes the defaults, which have no name
	if cfg.Name == "" {
		here = "The built-in"
	}
	out := strings.NewReplacer(
		"{{here}}", here,
		"{{version}}", versionString(version, builtFrom, buildInfo()),
		"{{flow}}", flowSection(flow),
		"{{moves}}", movesTable(flow),
		"{{states}}", statesTable(flow),
		"{{roles}}", strings.Join(cfg.RoleNames(), ", "),
		"{{types}}", strings.Join(types, ", "),
		"{{checks}}", strings.Join(checks, "\n"),
		"{{lanes}}", strings.Join(lines, "\n"),
		"{{returns}}", strconv.Itoa(flow.MaxReturns),
		"{{passes}}", strconv.Itoa(flow.MaxPasses),
		"{{build}}", flow.BuildState,
		"{{builder}}", flow.Next(flow.BuildState),
		"{{usage}}", strings.TrimSpace(reference()),
	).Replace(andon.Guide)
	// The drawing names the caps too.
	out = strings.NewReplacer("{{returns}}", strconv.Itoa(flow.MaxReturns)).Replace(out)
	_, err := io.WriteString(w, out)
	return err
}

// flowSection is the drawing of the built-in workflow, or, for a repo that
// changed it, a listing generated from its andon.yaml.
func flowSection(w tracker.Workflow) string {
	if w.Equal(tracker.Default()) {
		return "A feature or task starts on the left; a bug starts on the right. Each arrow\n" +
			"is one move. Beside each arrow is the role that makes it and the evidence it\n" +
			"must hand over. Square brackets mark a check andon runs before it\n" +
			"allows the move.\n\n```text\n" + andon.BuiltinFlow + "```"
	}
	var b strings.Builder
	b.WriteString("This repo has its own workflow, so this listing is generated from its\n")
	b.WriteString("`andon.yaml`. Each state shows whose turn it is, then every move out of it,\n")
	b.WriteString("with the evidence it needs and the checks andon runs first.\n\n```text\n")
	for _, typ := range slices.Sorted(maps.Keys(w.Start)) {
		fmt.Fprintf(&b, "a new %s starts in %s\n", typ, w.Start[typ])
	}
	b.WriteString("\n")
	for _, st := range w.StateOrder() {
		if st == tracker.Done {
			b.WriteString("done           the end\n")
			continue
		}
		fmt.Fprintf(&b, "%-14s %s's turn\n", st, w.Next(st))
		if st == tracker.NeedsPerson {
			b.WriteString("    -> any state, by the person\n")
		}
		for _, e := range w.Moves {
			if e.From != st {
				continue
			}
			line := "    -> " + e.To
			if e.Rework {
				line += " (back)"
			}
			if len(e.Accepts) > 0 {
				line += "   needs: " + strings.Join(e.Accepts, " or ")
			}
			if len(e.Checks) > 0 {
				line += "   checks: " + strings.Join(e.Checks, ", ")
			}
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("```")
	return b.String()
}

func statesTable(w tracker.Workflow) string {
	rows := []string{"| state | whose turn | meaning |", "|---|---|---|"}
	for _, st := range w.StateOrder() {
		means := w.States[st].Means
		switch st {
		case tracker.NeedsPerson:
			means = "stuck: only the person can decide what happens next"
		case tracker.Done:
			means = "finished and merged"
		}
		who := w.Next(st)
		if who == "" {
			who = "nobody"
		}
		rows = append(rows, fmt.Sprintf("| %s | %s | %s |", st, who, means))
	}
	return strings.Join(rows, "\n")
}

func movesTable(w tracker.Workflow) string {
	rows := []string{"| move | who | evidence | what andon checks first |", "|---|---|---|---|"}
	for _, e := range w.Moves {
		var ev []string
		for _, k := range e.Accepts {
			ev = append(ev, tracker.Describe(k))
		}
		if len(ev) == 0 {
			ev = []string{"none"}
		}
		var checks []string
		if e.Actor == "person" {
			checks = append(checks, "a person confirms at the terminal")
		}
		for _, c := range e.Checks {
			checks = append(checks, tracker.CheckNames[c])
		}
		if len(checks) == 0 {
			checks = []string{"nothing more"}
		}
		who := e.Actor
		if e.Rework {
			who += " (rework)"
		}
		rows = append(rows, fmt.Sprintf("| %s → %s | %s | %s | %s |", e.From, e.To, who, strings.Join(ev, ", or "), strings.Join(checks, "; ")))
	}
	return strings.Join(rows, "\n")
}

func cmdGuide() error {
	cfg, err := load()
	if err != nil {
		cfg = config.Defaults() // outside a repo: the default lanes
	}
	return guide(os.Stdout, cfg)
}

// Set at release time with -ldflags "-X main.version=... -X main.builtFrom=...".
var (
	version   = "dev"
	builtFrom = "" // the commit
)

func cmdVersion() error {
	fmt.Println("andon", versionString(version, builtFrom, buildInfo()))
	return nil
}

// buildInfo is what the Go toolchain recorded in this binary.
func buildInfo() *debug.BuildInfo {
	info, _ := debug.ReadBuildInfo()
	return info
}

// versionString names andon that is running: the release version and
// commit when a release build set them; otherwise what the Go toolchain
// recorded, the module version (go install ...@v1.2.3) or the commit the
// binary was built from (go build in a checkout), marked "modified" when
// the checkout had uncommitted changes; "dev" when nothing is known.
func versionString(version, commit string, info *debug.BuildInfo) string {
	if version != "dev" {
		// Written as the tag is, the way go install reports it too.
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		if commit == "" {
			return version
		}
		return fmt.Sprintf("%s (%s)", version, commit)
	}
	if info == nil {
		return version
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	rev := settings["vcs.revision"]
	// A tagged module version, unless it is the pseudo-version Go makes up
	// for a checkout, which names the same commit.
	if v := info.Main.Version; v != "" && v != "(devel)" && (rev == "" || !strings.Contains(v, rev[:min(12, len(rev))])) {
		return v
	}
	if rev == "" {
		return version
	}
	out := fmt.Sprintf("dev (%.7s", rev)
	if settings["vcs.modified"] == "true" {
		out += ", modified"
	}
	return out + ")"
}

// commentApprover is a tracker that can read the person's comment on an
// issue: the GitHub one.
type commentApprover interface {
	Approval(issue int, id int64, person string) (tracker.Approval, error)
}

// mergeFinder is a tracker that can tell when a merged pull request closed
// an issue: the GitHub one.
type mergeFinder interface {
	ClosedByMerge(issue int) (string, bool, error)
}

// pickUpMerge finishes an issue that a merged pull request closed, when its
// state has a move to done (B-WORKFLOW-04), and says whether it moved it.
func pickUpMerge(s tracker.Backend, is tracker.Issue, w tracker.Workflow) (bool, error) {
	f, ok := s.(mergeFinder)
	if !ok || is.State == tracker.Done {
		return false, nil
	}
	if _, err := w.Edge(is.State, tracker.Done); err != nil {
		return false, nil //nolint:nilerr // no move to done from here: nothing to pick up
	}
	url, closed, err := f.ClosedByMerge(is.ID)
	if err != nil || !closed {
		return false, err
	}
	p := tracker.Proof{Kind: tracker.MergeEv, Ref: url}
	if _, err := s.Update(is.ID, func(cur tracker.Issue) (tracker.Issue, error) {
		next, _, err := tracker.Move(cur, w, tracker.Done, tracker.MergedActor, p, time.Now().UTC())
		return next, err
	}); err != nil {
		return false, err
	}
	fmt.Printf("picked up the merge of %s: moved #%d to %s\n\n", url, is.ID, tracker.Done)
	return true, nil
}

// commentFinder is a tracker that can find the person's newest /approve or
// /revise comment on an issue: the GitHub one.
type commentFinder interface {
	commentApprover
	PersonComment(issue int, person string) (int64, bool, error)
}

// pickUpComment makes the move the person asked for in a comment on the
// issue, when there is one andon has not recorded yet, and says whether it
// moved the issue.
func pickUpComment(s tracker.Backend, is tracker.Issue, w tracker.Workflow) (bool, error) {
	cfg, err := load()
	if err != nil {
		return false, err
	}
	if cfg.PersonGitHub == "" {
		return false, nil
	}
	f, ok := s.(commentFinder)
	if !ok {
		return false, nil
	}
	cid, found, err := f.PersonComment(is.ID, cfg.PersonGitHub)
	if err != nil || !found {
		return false, err
	}
	a, err := f.Approval(is.ID, cid, cfg.PersonGitHub)
	if err != nil {
		return false, err
	}
	var targets []string
	for _, e := range w.Moves {
		if e.From == is.State && e.To != tracker.NeedsPerson && e.Rework == (a.Verb == "revise") {
			targets = append(targets, e.To)
		}
	}
	if len(targets) == 0 {
		return false, fmt.Errorf("@%s commented /%s on #%d (%s), and no such move leaves %s; the person says what they want instead", a.Login, a.Verb, is.ID, a.URL, is.State)
	}
	if len(targets) > 1 {
		return false, fmt.Errorf("@%s commented /%s on #%d (%s), and from %s that could mean %s; make the move by hand with `andon issue move %d STATE --as person --comment %d`", a.Login, a.Verb, is.ID, a.URL, is.State, strings.Join(targets, " or "), is.ID, cid)
	}
	if err := issueMove(s, []string{strconv.Itoa(is.ID), targets[0], "--as", "person", "--comment", strconv.FormatInt(cid, 10)}); err != nil {
		return false, err
	}
	fmt.Printf("picked up %s: moved #%d to %s\n\n", a.Record(), is.ID, targets[0])
	return true, nil
}

// commentConfirms checks that the comment ref confirms the person's move of
// is to state to: the repo takes comments (person_confirm: github), the
// tracker can read them, and the comment is the person's /approve for a
// move on, or /revise for a move back.
func commentConfirms(s tracker.Backend, is tracker.Issue, w tracker.Workflow, to, ref string) (tracker.Approval, error) {
	cfg, err := load()
	if err != nil {
		return tracker.Approval{}, err
	}
	if cfg.PersonGitHub == "" {
		return tracker.Approval{}, fmt.Errorf("this repo's andon.yaml names no person_github, so a comment (--comment) cannot make the person's move: andon would not know whose comment counts. Only the person sets it")
	}
	id, err := commentID(ref)
	if err != nil {
		return tracker.Approval{}, err
	}
	gh, ok := s.(commentApprover)
	if !ok {
		return tracker.Approval{}, fmt.Errorf("--comment reads the person's comment on a GitHub issue, and this tracker is not GitHub Issues; set ANDON_TRACKER or tracker to github:OWNER/REPO")
	}
	back := to == tracker.NeedsPerson
	if e, err := w.Edge(is.State, to); err == nil {
		back = back || e.Rework
	}
	a, err := gh.Approval(is.ID, id, cfg.PersonGitHub)
	if err != nil {
		return tracker.Approval{}, err
	}
	switch {
	case back && a.Verb != "revise":
		return tracker.Approval{}, fmt.Errorf("comment %s says /%s, but #%d → %s sends the work back: that takes a /revise comment with a reason", a.URL, a.Verb, is.ID, to)
	case !back && a.Verb != "approve":
		return tracker.Approval{}, fmt.Errorf("comment %s says /%s, but #%d → %s moves the work on: that takes an /approve comment", a.URL, a.Verb, is.ID, to)
	}
	return a, nil
}

// commentID reads a comment's ID, given bare or as its URL.
func commentID(ref string) (int64, error) {
	if _, after, ok := strings.Cut(ref, "#issuecomment-"); ok {
		ref = after
	}
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || id <= 0 {
		return 0, callErr("issue move", "--comment %q: give the comment ID or its URL, e.g. https://github.com/OWNER/REPO/issues/9#issuecomment-2468013579", ref)
	}
	return id, nil
}
