package tracker

import (
	"cmp"
	"regexp"
	"slices"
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

// Find lists the open issues a person means: those whose titles share words
// with what they said, best match first, or with no words every open issue.
// A role keeps only the issues waiting on it; next says whose turn an issue
// is.
func Find(all []Issue, said, role string, next func(Issue) string) []Issue {
	want := words(said)
	type scored struct {
		is    Issue
		score float64
	}
	var hits []scored
	for _, is := range all {
		if is.State == Done || (role != "" && next(is) != role) {
			continue
		}
		score := 1.0
		if len(want) > 0 {
			score = share(want, words(is.Title))
		}
		if score > 0 {
			hits = append(hits, scored{is, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	out := make([]Issue, len(hits))
	for i, h := range hits {
		out[i] = h.is
	}
	return out
}

// share is the part of want's words that have is in them.
func share(want, have map[string]bool) float64 {
	n := 0
	for w := range want {
		if have[w] {
			n++
		}
	}
	return float64(n) / float64(len(want))
}
