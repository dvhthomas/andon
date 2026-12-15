package propose

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// githubURL matches a github.com remote in its https, ssh and scp forms.
var githubURL = regexp.MustCompile(`^(?:https?://|ssh://git@|git@)github\.com[/:]([^/]+)/([^/]+?)(?:\.git)?/?$`)

// GitHub is OWNER/REPO for a github.com remote URL, or "" for any other.
func GitHub(remote string) string {
	m := githubURL.FindStringSubmatch(strings.TrimSpace(remote))
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

// Tracker proposes keeping issues where the code is hosted: GitHub Issues
// for a github.com remote. Otherwise it proposes nothing, and issues are
// kept in a folder inside git's own directory.
func Tracker(remote string) Setting {
	if repo := GitHub(remote); repo != "" {
		return Setting{Key: "tracker", Values: []string{"github:" + repo}, Why: "origin is github.com/" + repo + ", so its GitHub Issues"}
	}
	return Setting{Key: "tracker", Why: "no GitHub remote, so a folder in git's own directory (.git/andon/issues), shared by every worktree"}
}

// Name proposes the repo's name: the remote's repository name, else the
// folder of the main checkout. A worktree's own folder is never used: it is
// named for a task, not the repo.
func Name(remote, toplevel, mainCheckout string) Setting {
	if remote != "" {
		base := strings.TrimSuffix(path.Base(strings.TrimRight(strings.ReplaceAll(remote, ":", "/"), "/")), ".git")
		if base != "" && base != "." {
			return Setting{Key: "name", Values: []string{base}, Why: "the repository origin points at"}
		}
	}
	if mainCheckout != "" && mainCheckout != toplevel {
		return Setting{Key: "name", Values: []string{path.Base(mainCheckout)}, Why: "the main checkout's folder (this is a worktree)"}
	}
	return Setting{Key: "name", Values: []string{path.Base(toplevel)}, Why: "the repo's folder"}
}

// Main proposes the branch work merges into: origin's default branch, else
// a main or master that exists, else the branch checked out (a fresh repo).
// The branch checked out is never preferred: in a worktree it is a task's.
func Main(originHead string, branches []string, current string) Setting {
	if b, ok := strings.CutPrefix(originHead, "origin/"); ok && b != "" {
		return Setting{Key: "main", Values: []string{b}, Why: "origin's default branch"}
	}
	for _, b := range []string{"main", "master"} {
		if slices.Contains(branches, b) {
			return Setting{Key: "main", Values: []string{b}, Why: "the repo has a " + b + " branch"}
		}
	}
	return Setting{Key: "main", Values: []string{current}, Why: "the only branch so far"}
}
