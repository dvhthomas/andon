package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitCalls runs one adn command with git wrapped, and returns how many git
// processes it started. Counting processes, not timing them, keeps the test
// exact on any machine.
func gitCalls(t *testing.T, args ...string) int {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	wrapper := fmt.Sprintf("#!/bin/sh\necho x >> %q\nexec %q \"$@\"\n", log, real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_ = run(args) // findings are not the point here
	data, _ := os.ReadFile(log)
	return strings.Count(string(data), "x\n")
}

// grownLab is a lab repo on a feature branch with files code files, every
// one a test citing a spec item, made in commits commits.
func grownLab(t *testing.T, files, commits int) {
	t.Helper()
	labRepo(t)
	spec, _ := os.ReadFile("SPEC.md")
	commitMsg(t, "spec\n\nRole: pm", map[string]string{"SPEC.md": string(spec) + "\n### B-LAB-01 A rule\nThe lab does the thing.\n"})
	mustGit(t, ".", "switch", "-q", "-c", "grow")
	per := files / commits
	for c := range commits {
		batch := map[string]string{}
		for f := range per {
			batch[fmt.Sprintf("pkg%d/f%d_test.go", c, f)] = "package x\n\n// spec: B-LAB-01\n"
		}
		for d := range batch {
			if err := os.MkdirAll(filepath.Dir(d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		commitMsg(t, "grow\n\nLearned: none — a repo grown for counting\nRole: developer\nSpec: none — no behaviour", batch)
	}
}

// spec: I-FAST-01
func TestACommandsGitCallsDoNotGrowWithTheRepo(t *testing.T) {
	commands := [][]string{{"check"}, {"spec"}, {"branch"}, {"audit"}, {"context", "impl.go"}}
	small := map[string]int{}
	grownLab(t, 4, 2)
	for _, c := range commands {
		small[c[0]] = gitCalls(t, c...)
	}
	grownLab(t, 160, 80)
	for _, c := range commands {
		if got := gitCalls(t, c...); got != small[c[0]] {
			t.Errorf("adn %s: %d git processes on a repo of 4 files in 2 commits, %d on 160 files in 80 commits; the cost must not grow with the repo", c[0], small[c[0]], got)
		}
	}
}
