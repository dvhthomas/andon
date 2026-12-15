package tracker

import (
	"regexp"
	"strings"
)

// SimilarThreshold is the share of the shorter title's words the two titles
// must have in common. Lab run 2's duplicate pair scored 0.73; the next
// highest open pair scored 0.31.
const SimilarThreshold = 0.6

var word = regexp.MustCompile(`[a-z0-9]+`)

var stopWords = map[string]bool{}

func init() {
	for w := range strings.FieldsSeq("the and for are with what should must does how when from that this its not but can will has have was") {
		stopWords[w] = true
	}
}

// Similar lists the open issues in repo whose titles share most of their
// words with title. It is a warning, not a refusal: the filer decides.
func Similar(repo, title string, all []Issue) []Issue {
	mine := words(title)
	var out []Issue
	for _, is := range all {
		if is.Repo != repo || is.State == "done" {
			continue
		}
		if overlap(mine, words(is.Title)) >= SimilarThreshold {
			out = append(out, is)
		}
	}
	return out
}

func words(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range word.FindAllString(strings.ToLower(s), -1) {
		if len(w) >= 3 && !stopWords[w] {
			set[w] = true
		}
	}
	return set
}

func overlap(a, b map[string]bool) float64 {
	small, large := a, b
	if len(b) < len(a) {
		small, large = b, a
	}
	if len(small) == 0 {
		return 0
	}
	n := 0
	for w := range small {
		if large[w] {
			n++
		}
	}
	return float64(n) / float64(len(small))
}
