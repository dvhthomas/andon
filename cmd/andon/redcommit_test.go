package main

import (
	"testing"
)

// spec: B-RED-03
func TestTheFirstCodeCommitOnABranchMayHoldFailingTests(t *testing.T) {
	labRepo(t)
	stage := func(name, body string) {
		t.Helper()
		mustWrite(t, name, body)
		mustGit(t, ".", "add", name)
	}

	stage("impl_test.go", "package x\n")
	if err := cmdRedCommit(nil); err == nil {
		t.Fatal("a commit on main was let through as a red commit")
	}

	mustGit(t, ".", "checkout", "-q", "-b", "feat")
	if err := cmdRedCommit(nil); err != nil {
		t.Fatalf("the branch's first code commit was not taken as its red commit: %v", err)
	}

	mustGit(t, ".", "reset", "-q")
	stage("NOTES.md", "notes\n")
	if err := cmdRedCommit(nil); err == nil {
		t.Fatal("a commit staging no code was taken as the red commit")
	}
	mustGit(t, ".", "commit", "-q", "--no-verify", "-m", "notes")

	stage("impl_test.go", "package x\n")
	if err := cmdRedCommit(nil); err != nil {
		t.Fatalf("a docs-only commit before it stopped the first code commit counting: %v", err)
	}
	mustGit(t, ".", "commit", "-q", "--no-verify", "-m", "red")

	stage("impl.go", "package x // fixed\n")
	if err := cmdRedCommit(nil); err == nil {
		t.Fatal("a second code commit was let skip the tests")
	}
}
