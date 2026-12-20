// Package escapes counts rework of fresh code: changes to the main branch
// that rewrite lines another change put there only a little earlier. A fix
// that lands within hours of the change it fixes is the clearest sign that
// the first change was not done when it merged.
package escapes

import (
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dvhthomas/andon/internal/trace"
)

// Change is one commit on the main branch's first-parent line.
type Change struct {
	Hash, Subject string
	At            time.Time
}

// Escape is a change that rewrote lines a fresh change had just added.
type Escape struct {
	Fix, Fresh Change
	Files      []string
	Gap        time.Duration
}

// Report is the escapes found in a period.
type Report struct {
	Since   time.Time
	Window  time.Duration
	Changes int
	Escapes []Escape
}

var hunk = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+`)

// Find looks at every first-parent change on main since since. For each, it
// blames the lines the change removed or rewrote, on its parent, and reports
// the changes those lines came from that merged less than window earlier.
func Find(dir, main string, since time.Time, window time.Duration) (Report, error) {
	r := Report{Since: since, Window: window}
	out, err := git(dir, "log", "--first-parent", "--format=%H%x1f%ct%x1f%s", "--since="+since.Format(time.RFC3339), main)
	if err != nil {
		return r, err
	}
	known := map[string]Change{}
	var changes []Change
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		c, err := parseChange(line)
		if err != nil {
			return r, err
		}
		changes = append(changes, c)
		known[c.Hash] = c
	}
	r.Changes = len(changes)
	for _, c := range slices.Backward(changes) { // oldest first

		found, err := rewritten(dir, c, known, window)
		if err != nil {
			return r, err
		}
		r.Escapes = append(r.Escapes, found...)
	}
	return r, nil
}

func parseChange(line string) (Change, error) {
	parts := strings.SplitN(line, "\x1f", 3)
	if len(parts) != 3 {
		return Change{}, fmt.Errorf("unexpected git log line %q", line)
	}
	sec, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return Change{}, err
	}
	return Change{Hash: parts[0], At: time.Unix(sec, 0).UTC(), Subject: parts[2]}, nil
}

// rewritten finds the fresh changes whose lines c rewrote.
func rewritten(dir string, c Change, known map[string]Change, window time.Duration) ([]Escape, error) {
	parent, err := git(dir, "rev-parse", "--verify", "--quiet", c.Hash+"^1")
	if err != nil {
		return nil, nil // the first commit rewrites nothing
	}
	parent = strings.TrimSpace(parent)
	diff, err := git(dir, "-c", "core.quotePath=false", "diff", "-U0", "--no-color", "--no-renames", "--no-ext-diff", parent, c.Hash)
	if err != nil {
		return nil, err
	}
	byFresh := map[string][]string{}
	file := ""
	for line := range strings.SplitSeq(diff, "\n") {
		if name, ok := strings.CutPrefix(line, "--- a/"); ok {
			file = name
			continue
		}
		if strings.HasPrefix(line, "--- /dev/null") {
			file = ""
			continue
		}
		m := hunk.FindStringSubmatch(line)
		if m == nil || file == "" {
			continue
		}
		start, _ := strconv.Atoi(m[1])
		n := 1
		if m[2] != "" {
			n, _ = strconv.Atoi(m[2])
		}
		if n == 0 {
			continue // only adds lines
		}
		blame, err := git(dir, "blame", "--first-parent", "-l", "-s", "-L", fmt.Sprintf("%d,+%d", start, n), parent, "--", file)
		if err != nil {
			return nil, err
		}
		for bl := range strings.SplitSeq(blame, "\n") {
			hash, _, _ := strings.Cut(bl, " ")
			from, ok := lookup(known, hash)
			hash = from.Hash
			if !ok || hash == c.Hash || c.At.Sub(from.At) >= window || c.At.Before(from.At) {
				continue
			}
			if !slices.Contains(byFresh[hash], file) {
				byFresh[hash] = append(byFresh[hash], file)
			}
		}
	}
	var out []Escape
	for _, h := range slices.Sorted(maps.Keys(byFresh)) {
		from := known[h]
		files := byFresh[h]
		slices.Sort(files)
		out = append(out, Escape{Fix: c, Fresh: from, Files: files, Gap: c.At.Sub(from.At)})
	}
	return out, nil
}

// lookup finds a blamed commit. Blame marks a boundary commit with ^ and
// shortens its hash by one character to fit.
func lookup(known map[string]Change, hash string) (Change, bool) {
	if c, ok := known[hash]; ok {
		return c, true
	}
	short, ok := strings.CutPrefix(hash, "^")
	if !ok || short == "" {
		return Change{}, false
	}
	for h, c := range known {
		if strings.HasPrefix(h, short) {
			return c, true
		}
	}
	return Change{}, false
}

// Text is the report for a person: the share, then each escape.
func (r Report) Text() string {
	var b strings.Builder
	fixes := map[string]bool{}
	for _, e := range r.Escapes {
		fixes[e.Fix.Hash] = true
	}
	share := 0.0
	if r.Changes > 0 {
		share = 100 * float64(len(fixes)) / float64(r.Changes)
	}
	fmt.Fprintf(&b, "%d of %d changes since %s (%.0f%%) rewrote lines merged less than %s before them.\n",
		len(fixes), r.Changes, r.Since.Format("Jan 2, 2006"), share, r.Window)
	for _, e := range r.Escapes {
		fmt.Fprintf(&b, "\n%.7s %s\n  rewrites %.7s %s, merged %s earlier\n  in %s\n",
			e.Fix.Hash, e.Fix.Subject, e.Fresh.Hash, e.Fresh.Subject, e.Gap, strings.Join(e.Files, ", "))
	}
	return b.String()
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := trace.Output(cmd)
	if err != nil {
		return "", trace.Failed(cmd.Args, err, nil)
	}
	return string(out), nil
}
