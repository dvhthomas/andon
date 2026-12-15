// Package glob matches slash-separated repo paths against patterns where
// `*` matches within one path segment and `**` matches across segments.
package glob

import (
	"regexp"
	"strings"
	"sync"
)

// compiled holds each pattern's regexp, built once: a check matches every
// file in the repo against the same few patterns.
var compiled sync.Map // pattern -> *regexp.Regexp

// Match reports whether path matches pattern.
func Match(pattern, path string) bool {
	return compile(pattern).MatchString(path)
}

// Any reports whether path matches at least one pattern.
func Any(patterns []string, path string) bool {
	for _, p := range patterns {
		if Match(p, path) {
			return true
		}
	}
	return false
}

func compile(pattern string) *regexp.Regexp {
	if re, ok := compiled.Load(pattern); ok {
		return re.(*regexp.Regexp)
	}
	re, _ := compiled.LoadOrStore(pattern, build(pattern))
	return re.(*regexp.Regexp)
}

func build(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}
