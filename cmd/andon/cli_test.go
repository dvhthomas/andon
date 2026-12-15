package main

import (
	"bytes"
	"strings"
	"testing"
)

// say runs andon as main does and returns what it prints for the error and
// the exit status.
func say(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out string
	var err error
	out = captureStdout(t, func() error { err = run(args); return nil })
	var msg bytes.Buffer
	code := describe(&msg, err)
	return out + msg.String(), code
}

// spec: B-CLI-02
func TestAMistakenCallSaysHowToFixIt(t *testing.T) {
	labRepo(t)
	t.Setenv("ANDON_TRACKER", "github:nope")
	for _, tc := range []struct {
		name string
		args []string
		says []string
	}{
		{"misspelt command", []string{"chek"}, []string{"no command `andon chek`", "did you mean `andon check`"}},
		{"unknown subcommand", []string{"issue", "create", "x"}, []string{"`andon issue new`"}},
		{"misspelt flag", []string{"init", "--gat", "x"}, []string{"--gat", "did you mean --gate", "andon init --help"}},
		{"flag of another command", []string{"check", "--base", "main"}, []string{"`andon check` takes no flag --base", "`andon branch`", "`andon verify`"}},
		{"flag after the arguments", []string{"issue", "move", "3", "done", "--ass", "pm"}, []string{"--ass", "did you mean --as"}},
		{"stray argument", []string{"gate", "extra"}, []string{"extra", "andon gate --help"}},
		{"no such base", []string{"branch", "--base", "nosuch"}, []string{"--base nosuch", "git branch"}},
		{"bad tracker", []string{"issue", "list"}, []string{"github:nope", "names no GitHub repository", "github:my-org/my-app"}},
		{"help for no command", []string{"help", "chek"}, []string{"did you mean `andon check`"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, code := say(t, tc.args...)
			if code != exitUsage {
				t.Errorf("exit %d, want %d (a mistaken call)\n%s", code, exitUsage, got)
			}
			for _, s := range tc.says {
				if !strings.Contains(got, s) {
					t.Errorf("want %q in:\n%s", s, got)
				}
			}
			if !strings.Contains(got, "\nhint: ") {
				t.Errorf("a mistaken call should end with a hint line:\n%s", got)
			}
			if strings.Contains(got, "exit status") || strings.Contains(got, "fatal:") {
				t.Errorf("raw git or process output reached the person:\n%s", got)
			}
		})
	}
}

// spec: B-CLI-02
func TestAMistakenCallChangesNothingAndRunsNothing(t *testing.T) {
	labRepo(t)
	got, code := say(t, "verify", "--json")
	if code != exitUsage {
		t.Fatalf("exit %d, want %d:\n%s", code, exitUsage, got)
	}
	if strings.Contains(got, "check: ok") || strings.Contains(got, "audit") {
		t.Errorf("verify ran checks before refusing its flag:\n%s", got)
	}
}

// spec: B-CLI-02
func TestFindingsAreNotMistakes(t *testing.T) {
	labRepo(t)
	mustWrite(t, "docs/a.md", "See `docs/gone.md`.\n")
	got, code := say(t, "check")
	if code != exitFailed {
		t.Errorf("exit %d, want %d for findings:\n%s", code, exitFailed, got)
	}
	for _, s := range []string{"references: docs/a.md:1: `docs/gone.md` does not exist", "check: 1 problem (references 1)", "hint: "} {
		if !strings.Contains(got, s) {
			t.Errorf("want %q in:\n%s", s, got)
		}
	}
}

// spec: B-CLI-03
func TestVerboseShowsWhatRanWithoutChangingTheOutput(t *testing.T) {
	labRepo(t)
	plain, _ := say(t, "check")
	for _, args := range [][]string{{"check", "--verbose"}, {"-v", "check"}, {"check", "-v"}} {
		var trace bytes.Buffer
		stderr = &trace
		got, code := say(t, args...)
		stderr = nil
		if code != 0 || got != plain {
			t.Errorf("%v: output changed with verbose (exit %d):\n%s\nwant:\n%s", args, code, got, plain)
		}
		for _, s := range []string{"andon: settings ", "andon.yaml", "git ls-files", " ms", "andon: check took "} {
			if !strings.Contains(trace.String(), s) {
				t.Errorf("%v: want %q in the verbose trace:\n%s", args, s, trace.String())
			}
		}
	}
	t.Setenv("ANDON_VERBOSE", "1")
	var trace bytes.Buffer
	stderr = &trace
	say(t, "check")
	stderr = nil
	if !strings.Contains(trace.String(), "git ls-files") {
		t.Errorf("ANDON_VERBOSE=1 should turn the trace on:\n%s", trace.String())
	}
}
