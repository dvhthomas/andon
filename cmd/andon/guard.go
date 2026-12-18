package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dvhthomas/andon/internal/branch"
	"github.com/dvhthomas/andon/internal/config"
)

// refusal is an error that exits with status 2: the code harnesses read as
// "do not run this tool call".
type refusal struct{ msg string }

func (r refusal) Error() string { return r.msg }

// pathKeys are the names harnesses give the file a tool call writes.
var pathKeys = []string{"file_path", "path", "notebook_path", "filePath", "absolute_path", "target_file", "TargetFile"}

// skipsHooks matches shell commands that would commit or push without the
// repo's git hooks, or point git at other hooks.
var skipsHooks = regexp.MustCompile(`--no-verify|core\.hooksPath|\bgit\b[^;&|]*\bcommit\b[^;&|]*\s-[a-zA-Z]*n[a-zA-Z]*(\s|$)`)

// toolCall is what guard checks: the files a tool call writes and the shell
// command it runs, read from the JSON a harness hands its hooks.
type toolCall struct {
	Paths   []string
	Command string
	Dir     string
	Mode    string // the harness's permission_mode, when it sends one
}

// readToolCall collects every file path and shell command in a harness's
// hook input, wherever it sits in the JSON.
func readToolCall(r io.Reader) (toolCall, error) {
	var v any
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return toolCall{}, fmt.Errorf("reading the tool call as JSON on stdin: %w", err)
	}
	var c toolCall
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				s, isString := val.(string)
				switch {
				case isString && slices.Contains(pathKeys, k):
					c.Paths = append(c.Paths, s)
				case isString && k == "command":
					c.Command += s + "\n"
				case isString && k == "cwd":
					c.Dir = s
				case isString && k == "permission_mode":
					c.Mode = s
				default:
					walk(val)
				}
			}
		case []any:
			for _, val := range x {
				walk(val)
			}
		}
	}
	walk(v)
	return c, nil
}

// guardProblems says why role may not make the tool call in the repo at
// root, under cfg; none means it may. An empty role is any agent: it is
// kept only from the person's own files.
func guardProblems(cfg config.Config, root, role string, c toolCall) []string {
	var out []string
	if skipsHooks.MatchString(c.Command) {
		out = append(out, "this command would commit or push without the repo's git hooks, or change which hooks run; the hooks are how andon checks every commit. Commit normally, and if the hook refuses, do what its message says")
	}
	for _, p := range c.Paths {
		rel, inside := relToRepo(root, c.Dir, p)
		if !inside {
			continue
		}
		switch {
		case branch.Guarded(rel):
			out = append(out, rel+" is the person's own file (andon's settings, role instructions or hooks); no agent changes it. Stop and ask the person to make this change")
		case rel == ".git" || strings.HasPrefix(rel, ".git/"):
			out = append(out, rel+" is one of git's own files, where andon keeps its records and the person's one-time pass; no agent edits it")
		case role != "" && !branch.MayWrite(cfg, role, rel):
			out = append(out, fmt.Sprintf("%s is outside the %s role's lane; `andon roles` lists what each role may write. If the work needs this file, hand the issue on or ask the person", rel, role))
		}
	}
	return out
}

// relToRepo is path relative to the repo root, and whether it is inside the
// repo. A relative path is taken from dir, or the current directory.
func relToRepo(root, dir, path string) (string, bool) {
	if !filepath.IsAbs(path) {
		if dir == "" {
			dir, _ = os.Getwd()
		}
		path = filepath.Join(dir, path)
	}
	path = resolve(path)
	rel, err := filepath.Rel(resolve(root), path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// resolve follows symlinks in the longest part of path that exists, so
// /tmp and /private/tmp compare equal; the file and its folders may not
// exist yet.
func resolve(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{resolved}, rest...)...)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
	}
}

// repoRoot is the top of the git repo dir is in, if it is in one.
func repoRoot(dir string) (string, bool) {
	root, err := gitOut(dir, "rev-parse", "--show-toplevel")
	return root, err == nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func cmdGuard(args []string) error {
	var o guardOpts
	fs, err := parseFlags("guard", o.define, args)
	if err != nil {
		return err
	}
	c := toolCall{Paths: fs.Args()}
	if o.json {
		if c, err = readToolCall(os.Stdin); err != nil {
			return err
		}
	} else if len(c.Paths) == 0 {
		return errors.New("give the paths to check, or --json with the tool call on stdin; run `andon guard --help`")
	}
	role := o.as
	if role == "" {
		role = os.Getenv("ANDON_ROLE")
	}
	return guard(c, role, os.Stdout)
}

// guard checks one tool call for an agent playing role (empty: any agent)
// and, for the person's own move, prints the harness's answer to out.
func guard(c toolCall, role string, out io.Writer) error {
	dir := c.Dir
	if dir == "" {
		dir = "."
	}
	root, inRepo := repoRoot(dir)
	if !inRepo {
		return nil // not in a git repo: nothing of andon's to guard
	}
	if !fileExists(filepath.Join(root, config.FileName)) && !fileExists(filepath.Join(root, config.LegacyFileName)) {
		return nil // not an andon repo
	}
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	if role == "person" {
		return errors.New("guard checks agents; the person is never guarded, and an agent never acts as the person")
	}
	if role != "" && !slices.Contains(cfg.RoleNames(), role) {
		return fmt.Errorf("unknown role %q; this repo's roles are %s", role, strings.Join(cfg.RoleNames(), ", "))
	}
	clearHarnessPass(root) // any tool call after a prompt the person refused
	problems := guardProblems(cfg, root, role, c)
	move, moveProblem := personMove(c.Command)
	if moveProblem != "" {
		problems = append(problems, moveProblem)
	}
	if move != nil && !slices.Contains(promptingModes, c.Mode) {
		problems = append(problems, fmt.Sprintf("this is the person's own move, and the harness's permission mode (%q) does not ask the person before a command runs, so andon cannot show it to them here. The person runs it in their own terminal or confirms it the way andon.yaml's person_confirm says; stop and ask them", c.Mode))
	}
	if len(problems) > 0 {
		return refusal{"refused: " + strings.Join(problems, "; ")}
	}
	if move == nil {
		return nil
	}
	if err := writeHarnessPass(root, move, c.Mode); err != nil {
		return err
	}
	return askThePerson(out, move)
}
