package check

import (
	"io/fs"
	"regexp"
	"strings"

	"github.com/dvhthomas/andon/internal/config"
)

// Lister is a file system that can list its files without walking them:
// a git checkout lists what git tracks or would track, never ignored build
// output or dependencies.
type Lister interface {
	Files() ([]string, error)
}

// Grepper is a file system that can search its own files, as git grep does,
// instead of having each one read. It returns, for each file with a match,
// the matching lines. The pattern is a POSIX extended regular expression.
type Grepper interface {
	Grep(ere string) (map[string][]string, error)
}

// pattern is one search, written twice: as a POSIX extended regular
// expression for a Grepper, and in Go's syntax for reading files and for
// pulling out what matched.
type pattern struct {
	ere string
	re  *regexp.Regexp
}

var (
	// A citation is a comment line: `// spec: B-X-01`, `# spec: ...`.
	citationPattern = pattern{
		ere: `^[[:space:]]*(//|#|--|\*|/\*)[[:space:]]*spec:[[:space:]]*[BI]-[A-Z0-9]+-[0-9]{2}`,
		re:  regexp.MustCompile(`^\s*(?://|#|--|\*|/\*)\s*spec:\s*([BI]-[A-Z0-9]+-\d{2})`),
	}
	// A Go test function, which a knowledge note's receipt may name.
	testDeclPattern = pattern{
		ere: `func[[:space:]]+Test[A-Za-z0-9_]*\(`,
		re:  regexp.MustCompile(`\bfunc\s+(Test\w*)\(`),
	}
)

// grepCode returns, for each of files that is code and has a match, the
// first group of each matching line. A Grepper searches itself in one go;
// otherwise, or if its search fails, the files are read one by one.
func grepCode(fsys fs.FS, cfg config.Config, files []string, p pattern) map[string][]string {
	want := map[string]bool{}
	for _, f := range files {
		if cfg.KindOf(f) == config.Code {
			want[f] = true
		}
	}
	if len(want) == 0 {
		return map[string][]string{}
	}
	lines, err := map[string][]string(nil), error(nil)
	if g, ok := fsys.(Grepper); ok {
		lines, err = g.Grep(p.ere)
	}
	if lines == nil || err != nil {
		lines = map[string][]string{}
		for f := range want {
			for line := range strings.Lines(read(fsys, f)) {
				if p.re.MatchString(line) {
					lines[f] = append(lines[f], line)
				}
			}
		}
	}
	out := map[string][]string{}
	for f, ls := range lines {
		if !want[f] {
			continue
		}
		for _, l := range ls {
			if m := p.re.FindStringSubmatch(l); m != nil {
				out[f] = append(out[f], m[1])
			}
		}
	}
	return out
}
