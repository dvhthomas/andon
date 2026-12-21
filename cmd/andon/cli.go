package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Exit statuses. A script or an agent can tell a wrong call (fix the
// command line) from work that failed its checks (fix the work).
const (
	exitOK      = 0
	exitFailed  = 1  // a check found problems, or something andon ran failed
	exitRefused = 2  // guard refused a write; agent hooks read 2 as "blocked"
	exitStopped = 3  // andon stopped the work for the person: start no agent
	exitUsage   = 64 // the call was wrong: command, flag, argument, folder or variable (EX_USAGE)
)

// cliError is an error that says what to do next. usage marks a wrong
// call, as opposed to work that failed.
type cliError struct {
	msg, hint string
	usage     bool
	err       error
}

func (e *cliError) Error() string { return e.msg }
func (e *cliError) Unwrap() error { return e.err }

// usageErr is a wrong call: what was wrong, and how to call it instead.
func usageErr(hint, format string, a ...any) error {
	return &cliError{msg: fmt.Sprintf(format, a...), hint: hint, usage: true}
}

// callErr is a wrong call to the command named: the hint points at its help.
func callErr(name, format string, a ...any) error {
	return usageErr(fmt.Sprintf("`andon %s --help` shows every flag and argument, with examples", name), format, a...)
}

// withHint keeps err and adds what to do about it.
func withHint(err error, hint string) error {
	if err == nil {
		return nil
	}
	return &cliError{msg: err.Error(), hint: hint, err: err}
}

// stderr is where notes and the --verbose trace go; nil is os.Stderr.
var stderr io.Writer

func errOut() io.Writer {
	if stderr == nil {
		return os.Stderr
	}
	return stderr
}

// describe prints err the way andon reports every failure, one "andon:" line
// each, then the hints, and returns the exit status.
func describe(w io.Writer, err error) int {
	if err == nil {
		return exitOK
	}
	for line := range strings.Lines(err.Error()) {
		_, _ = fmt.Fprintln(w, "andon: "+strings.TrimRight(line, "\n"))
	}
	var hints []string
	usage := false
	for _, e := range joined(err) {
		if c, ok := errors.AsType[*cliError](e); ok {
			usage = usage || c.usage
			if c.hint != "" && !slices.Contains(hints, c.hint) {
				hints = append(hints, c.hint)
			}
		}
	}
	for _, h := range hints {
		_, _ = fmt.Fprintln(w, "hint: "+h)
	}
	switch {
	case usage:
		return exitUsage
	case errors.As(err, new(refusal)):
		return exitRefused
	case errors.As(err, new(stopped)):
		return exitStopped
	}
	return exitFailed
}

// joined splits an errors.Join into its parts.
func joined(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// verboseFlag reports whether args ask for the trace, and returns args
// without -v or --verbose. They may stand anywhere before `--`.
func verboseFlag(args []string) (bool, []string) {
	on := false
	var rest []string
	for i, a := range args {
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if a == "-v" || a == "--verbose" || a == "-verbose" {
			on = true
			continue
		}
		rest = append(rest, a)
	}
	if v := os.Getenv("ANDON_VERBOSE"); v != "" && v != "0" {
		on = true
	}
	return on, rest
}

// noCommand is the error for words that name no command: the nearest
// commands by spelling, or the commands that start with the first word.
func noCommand(args []string) error {
	typed := strings.Join(args, " ")
	const hint = "`andon help` lists every command; `andon guide` explains how they fit together"
	var family, near []string
	for _, c := range commands() {
		words := strings.Fields(c.Name)
		if strings.HasPrefix(c.Name, args[0]+" ") {
			family = append(family, "`andon "+c.Name+"`")
		}
		if len(args) >= len(words) && nearly(strings.Join(args[:len(words)], " "), c.Name) {
			near = append(near, "`andon "+c.Name+"`")
		}
	}
	switch {
	case len(near) > 0:
		return usageErr(hint, "no command `andon %s`; did you mean %s?", typed, strings.Join(near, " or "))
	case len(family) > 0:
		return usageErr(hint, "no command `andon %s`; the %s commands are %s", typed, args[0], strings.Join(family, ", "))
	}
	return usageErr(hint, "no command `andon %s`", typed)
}

// checkCall refuses a call the command table says is wrong, before the
// command runs: an unknown flag (anywhere on the line), a flag missing its
// value, an argument the command does not take, or a missing one.
func checkCall(c command, args []string) error {
	fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
	if c.Flags != nil {
		c.Flags(fs)
	}
	help := fmt.Sprintf("`andon %s --help` shows every flag and argument, with examples", c.Name)
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f := fs.Lookup(name)
		if f == nil {
			return unknownFlag(c, fs, name, help)
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() || hasValue {
			continue
		}
		if i+1 == len(args) {
			value, _ := flag.UnquoteUsage(f)
			return usageErr(help, "--%s needs a value: --%s %s", name, name, value)
		}
		i++ // the flag's value
	}
	if len(c.Args) == 0 && len(positional) > 0 {
		what := "only the flags shown by --help"
		if c.Flags == nil {
			what = "nothing after its name"
		}
		return usageErr(help+quoteHint(positional), "`andon %s` takes %s, but was given %s", c.Name, what, quoteAll(positional))
	}
	if need := requiredArgs(c); len(positional) < len(need) {
		ex := ""
		if len(c.Examples) > 0 {
			ex = "; for example `" + c.Examples[0].Cmd + "`"
		}
		return usageErr(help, "`andon %s` needs %s: andon %s %s%s", c.Name, strings.Join(need, " "), c.Name, c.Synopsis, ex)
	}
	return nil
}

// unknownFlag names the flag the person probably meant, or the commands
// the flag belongs to.
func unknownFlag(c command, fs *flag.FlagSet, name, help string) error {
	var near []string
	fs.VisitAll(func(f *flag.Flag) {
		if nearly(name, f.Name) {
			near = append(near, "--"+f.Name)
		}
	})
	if len(near) > 0 {
		return usageErr(help, "`andon %s` has no flag --%s; did you mean %s?", c.Name, name, strings.Join(near, " or "))
	}
	var owners []string
	for _, o := range commands() {
		if o.Flags == nil || o.Name == c.Name {
			continue
		}
		ofs := flag.NewFlagSet(o.Name, flag.ContinueOnError)
		o.Flags(ofs)
		if ofs.Lookup(name) != nil {
			owners = append(owners, "`andon "+o.Name+"`")
		}
	}
	if len(owners) > 0 {
		return usageErr(help, "`andon %s` takes no flag --%s; --%s belongs to %s", c.Name, name, name, strings.Join(owners, ", "))
	}
	if c.Flags == nil {
		return usageErr(help, "`andon %s` takes no flags, but was given --%s", c.Name, name)
	}
	return usageErr(help, "`andon %s` has no flag --%s", c.Name, name)
}

// requiredArgs are the arguments the synopsis shows outside brackets.
func requiredArgs(c command) []string {
	depth := 0
	var outside strings.Builder
	for _, r := range c.Synopsis {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case depth == 0:
			outside.WriteRune(r)
		}
	}
	words := strings.Fields(outside.String())
	var need []string
	for _, a := range c.Args {
		if slices.Contains(words, a.Name) {
			need = append(need, a.Name)
		}
	}
	return need
}

func quoteAll(s []string) string {
	q := make([]string, len(s))
	for i, v := range s {
		q[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(q, " ")
}

// quoteHint adds a hint when stray words look like one value that lost
// its quotes, the commonest cause of a stray argument.
func quoteHint(positional []string) string {
	if len(positional) > 1 {
		return "; a value with spaces needs quotes, e.g. --reason 'two words'"
	}
	return ""
}

// nearly reports whether typed is probably a misspelling of want: one
// starts the other, or they differ by at most two letters.
func nearly(typed, want string) bool {
	if typed == want || typed == "" {
		return false
	}
	if len(typed) >= 3 && strings.HasPrefix(want, typed) {
		return true
	}
	return distance(typed, want) <= 2 && len(typed) > 2
}

// distance is the Levenshtein edit distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// runsAnywhere are the commands that need no repo: they print what andon
// is, or (guard) find the repo from the agent's own folder.
var runsAnywhere = map[string]bool{"guide": true, "version": true, "guard": true}

// atRepoTop refuses a folder that is not the top of a git repo. andon's
// evidence is git's: commits, their messages, the tree a gate passed on. Its
// settings live at the top, so a command run from a subfolder would not find
// them and init would adopt the subfolder. It looks for .git on disk instead
// of asking git, so every command stays a few milliseconds.
func atRepoTop(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil { // a folder, or a file in a worktree
			if d == abs {
				return nil
			}
			return usageErr("cd "+d+" and run the command again", "this is %s, a folder inside the repo; run andon from the repo's top folder, %s: andon's settings and checks are for the whole repo", abs, d)
		}
		if filepath.Dir(d) == d {
			return usageErr("run `git init`, commit what is here, then `andon init`", "%s is not in a git repo; andon checks work by its commits, so it needs one", abs)
		}
	}
}
