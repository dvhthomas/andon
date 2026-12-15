package propose

import "testing"

// spec: B-INIT-07
func TestTheRemoteNamesTheRepoAndItsTracker(t *testing.T) {
	for _, url := range []string{
		"https://github.com/CalcMark/cmw.git",
		"https://github.com/CalcMark/cmw",
		"git@github.com:CalcMark/cmw.git",
		"ssh://git@github.com/CalcMark/cmw.git",
	} {
		if got := GitHub(url); got != "CalcMark/cmw" {
			t.Errorf("GitHub(%q) = %q, want CalcMark/cmw", url, got)
		}
		if got := Tracker(url); len(got.Values) != 1 || got.Values[0] != "github:CalcMark/cmw" {
			t.Errorf("Tracker(%q) = %v, want github:CalcMark/cmw", url, got.Values)
		}
		if got := Name(url, "/work/cmw/.claude/worktrees/odd-folder-x1", "/work/cmw"); got.Values[0] != "cmw" {
			t.Errorf("Name from %q = %v, want cmw", url, got.Values)
		}
	}
	if got := Tracker("https://gitlab.com/a/b.git"); len(got.Values) != 0 || got.Why == "" {
		t.Errorf("a remote off GitHub should propose no tracker, with a reason; got %+v", got)
	}
	if got := GitHub(""); got != "" {
		t.Errorf("no remote should name no repository, got %q", got)
	}
}

// spec: B-INIT-07
func TestAWorktreeIsNamedForItsRepoNotItsFolder(t *testing.T) {
	got := Name("", "/work/cmw/.claude/worktrees/homebrew-postflight-x1", "/work/cmw")
	if got.Values[0] != "cmw" {
		t.Errorf("a worktree with no remote should take the main checkout's folder, got %v", got.Values)
	}
	if got := Name("/elsewhere/my-fork.git", "/work/app", "/work/app"); got.Values[0] != "my-fork" {
		t.Errorf("a local remote names the repo by its path, got %v", got.Values)
	}
}

// spec: B-INIT-04
func TestMainIsTheBranchWorkMergesIntoNotTheOneCheckedOut(t *testing.T) {
	for _, tc := range []struct {
		name, originHead, current, want string
		branches                        []string
	}{
		{"origin says", "origin/trunk", "claude/feature-x", "trunk", []string{"trunk", "claude/feature-x"}},
		{"main exists", "", "claude/feature-x", "main", []string{"main", "claude/feature-x"}},
		{"master exists", "", "topic", "master", []string{"master", "topic"}},
		{"fresh repo", "", "dev", "dev", []string{"dev"}},
	} {
		if got := Main(tc.originHead, tc.branches, tc.current); got.Values[0] != tc.want || got.Why == "" {
			t.Errorf("%s: Main = %+v, want %s with a reason", tc.name, got, tc.want)
		}
	}
}
