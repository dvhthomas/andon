package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func flagsOf(c command) *flag.FlagSet {
	fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
	if c.Flags != nil {
		c.Flags(fs)
	}
	return fs
}

// spec: B-CLI-01
func TestEveryCommandIsDocumentedWellEnoughForAnAgent(t *testing.T) {
	documentedEnv := map[string]bool{}
	for _, e := range envDocs {
		documentedEnv[e.Name] = true
	}
	for _, c := range commands() {
		fs := flagsOf(c)
		if c.Summary == "" || strings.HasSuffix(c.Summary, ".") {
			t.Errorf("%s: the summary is empty or ends in a period: %q", c.Name, c.Summary)
		}
		if n := len(strings.Fields(c.About)); n < 25 {
			t.Errorf("%s: the description has %d words; say what it does, when to use it and what it changes", c.Name, n)
		}
		fs.VisitAll(func(f *flag.Flag) {
			if n := len(strings.Fields(f.Usage)); n < 15 {
				t.Errorf("%s --%s: described in %d words, fewer than 15", c.Name, f.Name, n)
			}
			if _, isBool := f.Value.(interface{ IsBoolFlag() bool }); !isBool && !strings.Contains(f.Usage, "`") {
				t.Errorf("%s --%s: no `PLACEHOLDER` naming its value", c.Name, f.Name)
			}
		})
		if len(c.Examples) == 0 {
			t.Errorf("%s: no example", c.Name)
		}
		for _, e := range c.Examples {
			words := strings.Fields(e.Cmd)
			for len(words) > 0 && strings.Contains(words[0], "=") {
				words = words[1:] // VAR=value prefixes
			}
			if !strings.HasPrefix(strings.Join(words, " "), "andon "+c.Name) {
				t.Errorf("%s: example %q does not run this command", c.Name, e.Cmd)
			}
			for _, w := range words {
				if name, ok := strings.CutPrefix(w, "--"); ok && fs.Lookup(name) == nil {
					t.Errorf("%s: example %q uses --%s, which does not exist", c.Name, e.Cmd, name)
				}
			}
			if e.Says == "" {
				t.Errorf("%s: example %q does not say what it does", c.Name, e.Cmd)
			}
		}
		positional := synopsisArgs(t, c, fs)
		for _, a := range c.Args {
			if !slices.Contains(positional, a.Name) {
				t.Errorf("%s: argument %s is documented but not in the synopsis %q", c.Name, a.Name, c.Synopsis)
			}
			if len(strings.Fields(a.Doc)) < 8 {
				t.Errorf("%s: argument %s is described in fewer than 8 words", c.Name, a.Name)
			}
		}
		for _, p := range positional {
			if !slices.ContainsFunc(c.Args, func(a argDoc) bool { return a.Name == p }) {
				t.Errorf("%s: %s in the synopsis is not explained under Args", c.Name, p)
			}
		}
		for _, e := range c.Env {
			if !documentedEnv[e] {
				t.Errorf("%s: environment variable %s is not in envDocs", c.Name, e)
			}
		}
	}
}

// synopsisArgs checks the synopsis's flags exist and returns its positional
// arguments: the capitalized words that are not a flag's value.
func synopsisArgs(t *testing.T, c command, fs *flag.FlagSet) []string {
	t.Helper()
	words := strings.Fields(strings.NewReplacer("[", " ", "]", " ", "|", " ").Replace(c.Synopsis))
	var out []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if name, ok := strings.CutPrefix(w, "--"); ok {
			f := fs.Lookup(name)
			if f == nil {
				t.Errorf("%s: the synopsis names --%s, which does not exist", c.Name, name)
				continue
			}
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				continue // a switch takes no value
			}
			if i+1 < len(words) && words[i+1] == strings.ToUpper(words[i+1]) && !strings.HasPrefix(words[i+1], "-") {
				i++ // the flag's value
			}
			continue
		}
		if w == "flags" {
			continue
		}
		out = append(out, strings.TrimSuffix(w, "..."))
	}
	return out
}

// spec: B-CLI-01
func TestEveryEnvironmentVariableReadIsDocumented(t *testing.T) {
	read := regexp.MustCompile(`(?:Getenv\("|\$\{)(ANDON_[A-Z_]+)`)
	var sources []string
	for _, pattern := range []string{"*.go", "../../internal/*/*.go", "../../internal/scaffold/templates/dot-githooks/*"} {
		m, _ := filepath.Glob(pattern)
		sources = append(sources, m...)
	}
	found := map[string]bool{}
	for _, f := range sources {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range read.FindAllStringSubmatch(string(b), -1) {
			found[m[1]] = true
		}
	}
	for name := range found {
		if envDoc(name) == "" {
			t.Errorf("%s is read but not documented in envDocs", name)
		}
	}
	for _, e := range envDocs {
		if !found[e.Name] {
			t.Errorf("%s is documented but nothing reads it", e.Name)
		}
	}
}

// spec: B-CLI-01
func TestHelpWorksForEveryCommandBothWays(t *testing.T) {
	list := captureStdout(t, func() error { return run([]string{"help"}) })
	for _, c := range commands() {
		if !strings.Contains(list, c.Name) {
			t.Errorf("`andon help` does not list %s", c.Name)
		}
		for _, args := range [][]string{
			append(strings.Fields(c.Name), "--help"),
			append([]string{"help"}, strings.Fields(c.Name)...),
		} {
			out := captureStdout(t, func() error { return run(args) })
			if !strings.Contains(strings.ToLower(strings.Join(strings.Fields(out), " ")), strings.ToLower(c.Summary)) || !strings.Contains(out, "Examples:") {
				t.Errorf("%v: no summary or examples:\n%s", args, out)
			}
			flagsOf(c).VisitAll(func(f *flag.Flag) {
				if !strings.Contains(out, "--"+f.Name) {
					t.Errorf("%v: --%s missing", args, f.Name)
				}
			})
		}
	}
}

// spec: B-CLI-01
func TestAMistakeOnTheCommandLineSaysWhatWasExpected(t *testing.T) {
	labRepo(t) // some mistakes are only found once the settings are read
	t.Setenv("ANDON_TRACKER", t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"gate", "--bogus"}, "andon gate --help"},
		{[]string{"gate", "--issue", "3"}, "--issue needs --as"},
		{[]string{"check", "extra"}, "takes nothing after its name"},
		{[]string{"issue", "show", "#x"}, "not an issue number"},
		{[]string{"issue", "move", "--as", "pm", "3", "specifying"}, "the number and the state come first"},
		{[]string{"issue", "move", "3", "specifying"}, "--as is required"},
		{[]string{"issue", "move", "3", "specifying", "--as", "pm", "--reason", "a b c", "--spec", "X-1"}, "at most one of"},
		{[]string{"issue", "move", "3", "specifying", "--as", "pm", "--reason", "too", "many", "words"}, "quote a reason"},
		{[]string{"issue", "new", "--as", "pm", "--blocked-by", "4,x", "title"}, "--blocked-by"},
		{[]string{"nonsense"}, "no command `andon nonsense`"},
		{[]string{"issue", "move", "3", "design-review", "--as", "tester", "--evidence", "a.mp4", "--evidence", "b.md"}, "--evidence was given more than once"},
		{[]string{"issue", "edit", "3"}, "`andon issue move`"},
	} {
		got, code := say(t, tc.args...)
		if code == exitOK || !strings.Contains(got, tc.want) {
			t.Errorf("%v: want an error or hint containing %q, got (exit %d):\n%s", tc.args, tc.want, code, got)
		}
	}
}
