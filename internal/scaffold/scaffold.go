// Package scaffold writes what a repo needs to use andon: its
// andon.yaml, with the built-in roles and workflow spelled out, each role's
// instructions under andon/roles, and the hooks. It never overwrites a file
// that exists.
package scaffold

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/dvhthomas/andon"
	"github.com/dvhthomas/andon/internal/config"
)

//go:embed all:templates
var templates embed.FS

// Options are what only the repo's owner knows.
type Options struct {
	Name      string
	Gate      []string
	Red       []string // when empty, the red check runs the gate
	Ignore    []string // when empty, the default
	AdoptedAt string   // the commit an existing repo adopts andon at
	Main      string   // the branch work merges into, when it is not "main"
	Tracker   string   // where issues are kept; empty is git's own directory
}

// Init writes the scaffold into dir. It returns the files written and the
// files left alone because they existed.
func Init(dir string, o Options) (written, skipped []string, err error) {
	cfg := config.Defaults()
	cfg.Name, cfg.Gate, cfg.Red, cfg.AdoptedAt, cfg.Tracker = o.Name, o.Gate, o.Red, o.AdoptedAt, o.Tracker
	if o.Main != "" {
		cfg.Main = o.Main
	}
	if len(o.Ignore) > 0 {
		cfg.Ignore = o.Ignore
	}
	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{config.FileName: settings(cfg)}

	fill := strings.NewReplacer("{{name}}", o.Name, "{{person_rule}}", strings.TrimRight(PersonRule, "\n"))
	add := func(from embed.FS, root, to string) error {
		return fs.WalkDir(from, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			body, err := from.ReadFile(p)
			if err != nil {
				return err
			}
			rel := strings.ReplaceAll(strings.TrimPrefix(p, root+"/"), "dot-", ".")
			files[path.Join(to, rel)] = []byte(fill.Replace(string(body)))
			return nil
		})
	}
	if err := add(templates, "templates", ""); err != nil {
		return nil, nil, err
	}
	if err := add(andon.Roles, "roles", RolesDir); err != nil {
		return nil, nil, err
	}

	for rel, body := range files {
		target := filepath.Join(dir, rel)
		if _, statErr := os.Stat(target); statErr == nil {
			skipped = append(skipped, rel)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return written, skipped, err
		}
		mode := os.FileMode(0o644)
		if strings.HasPrefix(rel, ".githooks/") {
			mode = 0o755
		}
		if err := os.WriteFile(target, body, mode); err != nil {
			return written, skipped, err
		}
		written = append(written, rel)
	}
	return written, skipped, nil
}
