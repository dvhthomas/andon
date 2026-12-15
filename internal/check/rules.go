package check

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dvhthomas/andon/internal/config"
)

// AgentsFiles keeps always-loaded context small. The root AGENTS.md has a
// size cap. A nested AGENTS.md has a smaller cap, the number of them is
// capped, and each must be listed in the root file so any tool can find it.
func AgentsFiles(fsys fs.FS, cfg config.Config, files []string) []Problem {
	var out []Problem
	root := read(fsys, "AGENTS.md")
	if root == "" {
		return []Problem{{"agents", "AGENTS.md", "missing; every repo describes itself here"}}
	}
	if n := len(root); cfg.AgentsCapBytes > 0 && n > cfg.AgentsCapBytes {
		out = append(out, Problem{"agents", "AGENTS.md", fmt.Sprintf("%d bytes, cap is %d; move task-specific rules into notes or a nested AGENTS.md", n, cfg.AgentsCapBytes)})
	}
	var nested []string
	for _, f := range files {
		if path.Base(f) == "AGENTS.md" && f != "AGENTS.md" {
			nested = append(nested, f)
		}
	}
	if cfg.NestedAgentsMax > 0 && len(nested) > cfg.NestedAgentsMax {
		out = append(out, Problem{"agents", ".", fmt.Sprintf("%d nested AGENTS.md files, cap is %d", len(nested), cfg.NestedAgentsMax)})
	}
	for _, f := range nested {
		if n := len(read(fsys, f)); cfg.NestedAgentsCapBytes > 0 && n > cfg.NestedAgentsCapBytes {
			out = append(out, Problem{"agents", f, fmt.Sprintf("%d bytes, cap is %d", n, cfg.NestedAgentsCapBytes)})
		}
		if !strings.Contains(root, f) {
			out = append(out, Problem{"agents", f, "not listed in the root AGENTS.md index"})
		}
	}
	return out
}

var (
	codeSpan  = regexp.MustCompile("`([^`\\s]+)`")
	pathLike  = regexp.MustCompile(`^[A-Za-z0-9_.\-*/]+\.(go|md|json|ts|js|css|html|gohtml|sh|ya?ml|txt|toml)$|^[A-Za-z0-9_.\-]+(/[A-Za-z0-9_.\-*]+)+/?$`)
	fenceLine = regexp.MustCompile("^\\s*```")
)

// References checks that every repo path a doc names in `code` still exists.
// It is how a doc that drifts from the code gets caught: rename a file and
// every doc that mentions the old name fails. Routes (`/api/x`), URLs and
// fenced code blocks are skipped. A glob must match at least one file.
func References(fsys fs.FS, cfg config.Config, files []string, ignored Ignored) []Problem {
	// files are the docs to check: ignored folders are left out of it. A
	// reference may still name a file in an ignored folder, so whether it
	// exists is judged against every file.
	all := listFiles(fsys)
	top := topLevel(all)
	var missing []unresolved
	for _, doc := range matching(files, cfg.Docs) {
		inFence := false
		for i, line := range strings.Split(read(fsys, doc), "\n") {
			if fenceLine.MatchString(line) {
				inFence = !inFence
				continue
			}
			if inFence {
				continue
			}
			for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
				ref := m[1]
				if !pathLike.MatchString(ref) || strings.HasPrefix(ref, "/") || strings.Contains(ref, "://") || !claimsAPath(ref, top) {
					continue
				}
				if !resolves(all, ref, path.Dir(doc)) {
					missing = append(missing, unresolved{doc, i + 1, ref})
				}
			}
		}
	}
	return withoutIgnored(missing, ignored)
}

// unresolved is a reference to a path that no file in the repo has.
type unresolved struct {
	doc  string
	line int
	ref  string
}

// withoutIgnored reports each unresolved reference unless the repo ignores
// the path it names, read from the repo root or from the doc's folder.
func withoutIgnored(missing []unresolved, ignored Ignored) []Problem {
	candidates := func(u unresolved) []string {
		var out []string
		for _, base := range []string{"", path.Dir(u.doc)} {
			p := path.Clean(path.Join(base, u.ref))
			// A folder-only pattern such as build/ matches only a path that
			// says it is a folder.
			out = append(out, p, p+"/")
		}
		return out
	}
	skip := map[string]bool{}
	if ignored != nil && len(missing) > 0 {
		var ask []string
		for _, u := range missing {
			ask = append(ask, candidates(u)...)
		}
		skip = ignored(ask)
	}
	var out []Problem
	for _, u := range missing {
		if !slices.ContainsFunc(candidates(u), func(p string) bool { return skip[p] }) {
			out = append(out, Problem{"references", fmt.Sprintf("%s:%d", u.doc, u.line), fmt.Sprintf("`%s` does not exist", u.ref)})
		}
	}
	return out
}

func resolves(files []string, ref, docDir string) bool {
	for _, base := range []string{"", docDir} {
		p := path.Clean(path.Join(base, ref))
		if strings.ContainsAny(p, "*?") {
			if len(matching(files, []string{p})) > 0 {
				return true
			}
			continue
		}
		if exists(files, p) || existsDir(files, p) {
			return true
		}
	}
	// A bare name, such as `handler.go` or `*_test.go`, is found when any file
	// in the repo has that name. One starting with . or _ may be a suffix
	// (`.test.ts`, `_test.go`), found when a file name ends with it.
	if !strings.Contains(ref, "/") {
		suffix := strings.HasPrefix(ref, ".") || strings.HasPrefix(ref, "_")
		for _, f := range files {
			base := path.Base(f)
			if ok, _ := path.Match(ref, base); ok || suffix && strings.HasSuffix(base, ref) {
				return true
			}
		}
	}
	return false
}

// claimsAPath says whether text in `code` claims to be a file of this repo.
// Backticks also hold import paths (`net/http`), MIME types, platforms and
// patterns relative to some folder, none of them claims about the repo. So
// a path with a slash is a claim when it starts with ./ or ../, or its first
// part is a top-level file or folder of the repo; a bare name is always a
// claim, resolved anywhere in the repo.
func claimsAPath(ref string, top map[string]bool) bool {
	if strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") {
		return true
	}
	first, _, nested := strings.Cut(ref, "/")
	if !nested {
		return true
	}
	return top[first] || strings.ContainsAny(first, "*?")
}

// topLevel is the set of files and folders at the root of the repo.
func topLevel(files []string) map[string]bool {
	top := map[string]bool{}
	for _, f := range files {
		first, _, _ := strings.Cut(f, "/")
		top[first] = true
	}
	return top
}

// Notes checks knowledge notes. The frontmatter is the interface: a reader
// decides whether to open a note from `applies_to` (what you are touching)
// and `symptoms` (what you are seeing) without opening it. `verified_by` is
// the receipt. A note whose `applies_to` matches nothing has gone stale.
func Notes(fsys fs.FS, cfg config.Config, files []string) []Problem {
	var out []Problem
	for _, f := range matching(files, []string{cfg.Knowledge + "/*.md"}) {
		if path.Base(f) == "README.md" {
			continue
		}
		fm, ok := frontmatter(read(fsys, f))
		if !ok {
			out = append(out, Problem{"notes", f, "no frontmatter"})
			continue
		}
		for _, key := range []string{"title", "status", "updated", "applies_to", "symptoms", "verified_by"} {
			if len(fm[key]) == 0 {
				out = append(out, Problem{"notes", f, "frontmatter needs " + key})
			}
		}
		out = append(out, noteValues(f, fm, read(fsys, f))...)
		if first(fm["status"]) == "retired" {
			continue
		}
		for _, name := range testName.FindAllString(strings.Join(fm["verified_by"], " "), -1) {
			if !declaresTest(fsys, cfg, files, name) {
				out = append(out, Problem{"notes", f, fmt.Sprintf("verified_by names %s, which no test file declares", name)})
			}
		}
		for _, p := range fm["applies_to"] {
			if len(matching(files, []string{p})) == 0 {
				out = append(out, Problem{"notes", f, fmt.Sprintf("applies_to %q matches no file; update or retire the note", p)})
			}
		}
	}
	return out
}

// noteValues checks what a note's fields say, not only that they are there,
// and that its body states the lesson.
func noteValues(f string, fm map[string][]string, doc string) []Problem {
	var out []Problem
	if st := first(fm["status"]); st != "" && st != "current" && st != "retired" {
		out = append(out, Problem{"notes", f, "status is " + st + "; use current or retired"})
	}
	if u := first(fm["updated"]); u != "" && !isDate(u) {
		out = append(out, Problem{"notes", f, fmt.Sprintf("updated is %q; use YYYY-MM-DD", u)})
	}
	if !lessonPara.MatchString(doc) {
		out = append(out, Problem{"notes", f, "no paragraph starting **The lesson.**; say what to do differently"})
	}
	return out
}

func isDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// Decisions checks dated decision records: the date is in the file name, the
// status says whether it still binds, and a superseded one points to what
// replaced it, so a reader who lands on an old decision is led to the new one.
func Decisions(fsys fs.FS, cfg config.Config, files []string) []Problem {
	var out []Problem
	for _, f := range matching(files, []string{cfg.Decisions + "/*.md"}) {
		base := path.Base(f)
		if base == "README.md" {
			continue
		}
		if m := adrName.FindStringSubmatch(base); m == nil || !isDate(m[1]) {
			out = append(out, Problem{"decisions", f, "name it YYYY-MM-DD-<slug>.md, dated the day it was decided"})
		}
		fm, _ := frontmatter(read(fsys, f))
		switch st := first(fm["status"]); st {
		case "accepted":
		case "superseded":
			next := first(fm["superseded_by"])
			if next == "" {
				out = append(out, Problem{"decisions", f, "superseded, so superseded_by must name its replacement"})
			} else if !exists(files, cfg.Decisions+"/"+path.Base(next)) {
				out = append(out, Problem{"decisions", f, fmt.Sprintf("superseded_by %q is not in %s", next, cfg.Decisions)})
			}
		case "":
			out = append(out, Problem{"decisions", f, "status is missing; use accepted or superseded"})
		default:
			out = append(out, Problem{"decisions", f, "status is " + st + "; use accepted or superseded"})
		}
	}
	return out
}

// declaresTest reports whether a code file declares a test function name.
// Only Go-style names are recognised; other receipts are not checked.
func declaresTest(fsys fs.FS, cfg config.Config, files []string, name string) bool {
	decl := regexp.MustCompile(`\bfunc\s+` + name + `\(`)
	for _, f := range files {
		if cfg.KindOf(f) == config.Code && decl.MatchString(read(fsys, f)) {
			return true
		}
	}
	return false
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// frontmatter parses the flat YAML subset notes use: `key: value` and
// `key:` followed by `  - item` lines.
func frontmatter(doc string) (map[string][]string, bool) {
	if !strings.HasPrefix(doc, "---\n") {
		return nil, false
	}
	end := strings.Index(doc[4:], "\n---")
	if end < 0 {
		return nil, false
	}
	fm := map[string][]string{}
	key := ""
	for line := range strings.SplitSeq(doc[4:4+end], "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") && key != "" {
			fm[key] = append(fm[key], unquote(strings.TrimPrefix(trimmed, "- ")))
			continue
		}
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key = strings.TrimSpace(k)
		if v = strings.TrimSpace(v); v != "" {
			fm[key] = append(fm[key], unquote(v))
		}
	}
	return fm, true
}

func unquote(s string) string { return strings.Trim(s, `"'`) }

var (
	specHeading = regexp.MustCompile(`(?m)^#{2,4}\s+([BI]-[A-Z0-9]+-\d{2})\b`)
	// A citation is a comment line, so a string literal in a test fixture
	// that happens to contain "spec: B-X-01" is not one.
	citation = regexp.MustCompile(`(?m)^\s*(?://|#|--|\*|/\*)\s*spec:\s*([BI]-[A-Z0-9]+-\d{2})`)
	testName = regexp.MustCompile(`\bTest[A-Z][A-Za-z0-9_]*`)
	// The lesson is a paragraph of its own, not a phrase in passing.
	lessonPara = regexp.MustCompile(`(?m)^\*\*The lesson\.\*\*\s+\S`)
	adrName    = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-[a-z0-9]+(?:-[a-z0-9]+)*\.md$`)
)

// Trace is the standing spec against the tests: which items are cited, and
// which are not yet proven by any test.
type Trace struct {
	IDs      []string            // in spec order
	CitedBy  map[string][]string // ID -> test files
	Unknown  map[string][]string // cited ID not in the spec -> test files
	Uncited  []string
	Repeated map[string]int // ID heading more than one item -> how many
	SpecFile string
}

// TraceSpec reads the spec and every test file.
func TraceSpec(fsys fs.FS, cfg config.Config, files []string) (Trace, bool) {
	spec := read(fsys, cfg.Spec)
	tr := Trace{CitedBy: map[string][]string{}, Unknown: map[string][]string{}, Repeated: map[string]int{}, SpecFile: cfg.Spec}
	if spec == "" {
		return tr, false
	}
	ids := map[string]bool{}
	for _, m := range specHeading.FindAllStringSubmatch(spec, -1) {
		if ids[m[1]] {
			tr.Repeated[m[1]]++
			continue
		}
		tr.IDs = append(tr.IDs, m[1])
		ids[m[1]] = true
	}
	for _, f := range files {
		if cfg.KindOf(f) != config.Code {
			continue
		}
		for _, m := range citation.FindAllStringSubmatch(read(fsys, f), -1) {
			if ids[m[1]] {
				tr.CitedBy[m[1]] = append(tr.CitedBy[m[1]], f)
			} else {
				tr.Unknown[m[1]] = append(tr.Unknown[m[1]], f)
			}
		}
	}
	for _, id := range tr.IDs {
		if len(tr.CitedBy[id]) == 0 {
			tr.Uncited = append(tr.Uncited, id)
		}
	}
	return tr, true
}

// SpecTrace fails a citation of an ID the spec does not have. Which items
// are not yet proven is computed, never written down: `adn spec` lists
// them, and the branch check refuses a change that leaves an item unproven
// that was proven before, or adds one without a test.
func SpecTrace(fsys fs.FS, cfg config.Config, files []string) []Problem {
	tr, ok := TraceSpec(fsys, cfg, files)
	if !ok {
		return []Problem{{"spec", cfg.Spec, "missing; the standing spec says what the product must do today"}}
	}
	var out []Problem
	for _, id := range slices.Sorted(maps.Keys(tr.Repeated)) {
		out = append(out, Problem{"spec", cfg.Spec, fmt.Sprintf("%s heads %d items; give each item its own ID, or one test citing it seems to prove them all", id, tr.Repeated[id]+1)})
	}
	for _, id := range slices.Sorted(maps.Keys(tr.Unknown)) {
		where := tr.Unknown[id]
		out = append(out, Problem{"spec", where[0], "cites " + id + ", which is not in " + cfg.Spec + "; an item there is a heading line such as `### " + id + " <title>`"})
	}
	return out
}

// Uncited lists the spec items no test cites, for any file system (the
// working tree, or a git revision).
func Uncited(fsys fs.FS, cfg config.Config) []string {
	tr, _ := TraceSpec(fsys, cfg, listFiles(fsys))
	return tr.Uncited
}
