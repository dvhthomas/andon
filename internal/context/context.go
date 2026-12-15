// Package context answers "what should I read before touching these files?"
// with the nested AGENTS.md files above them and the notes whose applies_to
// matches them. Everything else stays unloaded.
package context

import (
	"io/fs"
	"path"
	"strings"

	"github.com/dvhthomas/andon/internal/config"
	"github.com/dvhthomas/andon/internal/glob"
)

// Item is one thing to read and why.
type Item struct {
	Path   string
	Reason string
}

// For returns what to read for the given repo paths, root AGENTS.md first.
func For(fsys fs.FS, cfg config.Config, paths []string) []Item {
	items := []Item{{"AGENTS.md", "always"}}
	seen := map[string]bool{"AGENTS.md": true}
	add := func(p, why string) {
		if !seen[p] {
			seen[p] = true
			items = append(items, Item{p, why})
		}
	}
	for _, p := range paths {
		for dir := path.Dir(p); dir != "." && dir != "/"; dir = path.Dir(dir) {
			candidate := dir + "/AGENTS.md"
			if _, err := fs.Stat(fsys, candidate); err == nil {
				add(candidate, "governs "+dir+"/")
			}
		}
	}
	notes, _ := fs.Glob(fsys, cfg.Knowledge+"/*.md")
	for _, n := range notes {
		body, _ := fs.ReadFile(fsys, n)
		for _, pattern := range appliesTo(string(body)) {
			for _, p := range paths {
				if glob.Match(pattern, p) {
					add(n, "applies_to "+pattern)
				}
			}
		}
	}
	return items
}

// appliesTo reads the applies_to list from a note's frontmatter.
func appliesTo(doc string) []string {
	var out []string
	in := false
	for line := range strings.SplitSeq(doc, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "applies_to:"):
			in = true
		case in && strings.HasPrefix(t, "- "):
			out = append(out, strings.Trim(strings.TrimPrefix(t, "- "), `"'`))
		case in && t != "":
			in = false
		}
		if t == "---" && len(out) > 0 {
			break
		}
	}
	return out
}
