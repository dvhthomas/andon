// Package proof holds what makes "done" checkable: a spec questioned before
// the person sees it, and, for each spec item an issue touches, tests that
// fail without the change and pass with it, matched against what the person
// approved. Everything here is pure; running commands is the caller's,
// passed in as a function.
package proof

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Item is one spec item: a heading `### B-AREA-NN Title` and the text under it.
type Item struct {
	ID, Title, Body string
}

var (
	anyHeading  = regexp.MustCompile(`^#{1,6}\s`)
	itemHeading = regexp.MustCompile(`^#{2,4}\s+([BI]-[A-Z0-9]+-\d{2})\b\s*(.*)$`)
	idPattern   = regexp.MustCompile(`\b[BI]-[A-Z0-9]+-\d{2}\b`)
	exampleLine = regexp.MustCompile(`(?im)^\s*(?:[-*]\s+)?(?:\*\*)?example:`)
	provenLine  = regexp.MustCompile(`(?im)^\s*(?:[-*]\s+)?(?:\*\*)?proven by:`)
)

// Items lists the items in a spec document, in order. An item's body runs to
// the next heading of any kind.
func Items(doc string) []Item {
	var out []Item
	var cur *Item
	var body []string
	flush := func() {
		if cur != nil {
			cur.Body = strings.Join(body, "\n")
			out = append(out, *cur)
		}
		cur, body = nil, nil
	}
	for line := range strings.SplitSeq(doc, "\n") {
		if m := itemHeading.FindStringSubmatch(line); m != nil {
			flush()
			cur = &Item{ID: m[1], Title: strings.TrimSpace(m[2])}
			continue
		}
		if anyHeading.MatchString(line) {
			flush()
			continue
		}
		if cur != nil {
			body = append(body, line)
		}
	}
	flush()
	return out
}

func normal(s string) string { return strings.Join(strings.Fields(s), " ") }

// Same reports whether two items say the same thing, whitespace aside.
func Same(a, b Item) bool {
	return a.ID == b.ID && normal(a.Title) == normal(b.Title) && normal(a.Body) == normal(b.Body)
}

// Changed lists the items of head that base lacks or words differently.
func Changed(base, head []Item) []Item {
	was := map[string]Item{}
	for _, it := range base {
		was[it.ID] = it
	}
	var out []Item
	for _, it := range head {
		if old, ok := was[it.ID]; !ok || !Same(old, it) {
			out = append(out, it)
		}
	}
	return out
}

// HasExample reports whether an item's text gives a concrete example: a
// fenced block, or a line starting `Example:`.
func HasExample(body string) bool {
	return strings.Contains(body, "```") || exampleLine.MatchString(body)
}

// section returns the text under the first `## <name>` heading, up to the
// next heading of level two or one, and whether there was one.
func section(doc, name string) (string, bool) {
	head := regexp.MustCompile(`(?im)^##\s+` + regexp.QuoteMeta(name) + `\b.*$`)
	loc := head.FindStringIndex(doc)
	if loc == nil {
		return "", false
	}
	rest := doc[loc[1]:]
	if end := regexp.MustCompile(`(?m)^#{1,2}\s`).FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	return rest, true
}

func pointPattern(role string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\s*[-*]\s+(` + regexp.QuoteMeta(role) + `-\d+)\s*(\(ask\))?\s*:\s*\S`)
}

// Points lists the points a challenger raised: lines `- <role>-<n>: <text>`,
// or `- <role>-<n> (ask): <text>` for one only the person can settle.
func Points(role, doc string) []string {
	var out []string
	for _, m := range pointPattern(role).FindAllStringSubmatch(doc, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// AskPoints lists the points marked (ask): the person must answer them.
func AskPoints(role, doc string) []string {
	var out []string
	for _, m := range pointPattern(role).FindAllStringSubmatch(doc, -1) {
		if m[2] != "" && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// Answer is one answer the person gave, as andon recorded it.
type Answer struct {
	Question string
	Decision string // what was decided, in neutral words (B-SPECQ-02)
	Point    string // the challenger point it settles, if any
}

// SpecInput is what Readiness needs to judge a spec handed over for review.
type SpecInput struct {
	Doc          string            // the spec file
	Challenges   map[string]string // challenger role -> its challenge file; absent when there is none
	ByOwnRole    map[string]bool   // challenger role -> its file was committed by that role
	Challengers  []string
	Answers      []Answer // recorded on the issue
	MinQuestions int
	Person       string          // andon.yaml's person_github, which the spec must not name
	Standing     map[string]bool // IDs in the standing spec
	Cited        map[string]bool // standing IDs a test cites
}

// Readiness lists what keeps a spec from going to the person: an interview
// with answers, an example per item, every challenger's points answered, and
// what the change must not break.
func Readiness(in SpecInput) []string {
	var out []string
	out = append(out, interview(in)...)
	for _, it := range Items(in.Doc) {
		if !HasExample(it.Body) {
			out = append(out, fmt.Sprintf("%s: no example; add a line starting `Example:` (or a fenced block) with the exact input and the exact result or error", it.ID))
		}
		if !provenLine.MatchString(it.Body) {
			out = append(out, fmt.Sprintf("%s: no `Proven by:` line; name the evidence that will show it is met (a unit test, an end-to-end test at a named width, a golden output)", it.ID))
		}
	}
	answered := map[string]bool{}
	for _, a := range in.Answers {
		if a.Point != "" {
			answered[a.Point] = true
		}
	}
	for _, role := range in.Challengers {
		doc, ok := in.Challenges[role]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("spec: no challenges/%s.md; the %s reads the spec and commits its points there (`- %s-1: ...`)", role, role, role))
			continue
		case !in.ByOwnRole[role]:
			out = append(out, fmt.Sprintf("spec: the %s's challenge was not committed by the %s (`Role: %s`)", role, role, role))
		}
		for _, p := range AskPoints(role, doc) {
			if !answered[p] {
				out = append(out, fmt.Sprintf("spec: %s asks the person, and the person has not answered it; record their answer with `andon issue answer N --point %s`", p, p))
			}
		}
		pts := Points(role, doc)
		if len(pts) == 0 {
			out = append(out, fmt.Sprintf("spec: the %s raised no points; each is a line `- %s-1: <point>`", role, role))
		}
		for _, p := range pts {
			if !regexp.MustCompile(`\b` + regexp.QuoteMeta(p) + `\b`).MatchString(in.Doc) {
				out = append(out, fmt.Sprintf("spec: %s is not answered; say in the spec how it was resolved, naming %s", p, p))
			}
		}
	}
	out = append(out, mustNotBreak(in)...)
	return out
}

// interview checks the person was asked, that the spec states each decision
// recorded with their answers, and that it does not name them (I-PERSON-06).
func interview(in SpecInput) []string {
	// spec-kit's /speckit.clarify writes its questions under Clarifications.
	q, ok := section(in.Doc, "Questions")
	if !ok {
		q, ok = section(in.Doc, "Clarifications")
	}
	if !ok {
		return []string{"spec: no ## Questions (or ## Clarifications) section: interview the person and state each decision"}
	}
	var out []string
	if len(in.Answers) < in.MinQuestions {
		out = append(out, fmt.Sprintf("spec: %d recorded answers, at least %d needed; ask the person one question at a time and record each answer with `andon issue answer`", len(in.Answers), in.MinQuestions))
	}
	have := strings.ToLower(normal(q))
	for _, a := range in.Answers {
		if !strings.Contains(have, strings.ToLower(normal(a.Decision))) {
			out = append(out, fmt.Sprintf("spec: ## Questions does not state the decision recorded for %q (%q)", a.Question, a.Decision))
		}
	}
	if in.Person != "" && regexp.MustCompile(`(?i)(^|[^A-Za-z0-9-])@?`+regexp.QuoteMeta(in.Person)+`($|[^A-Za-z0-9-])`).MatchString(in.Doc) {
		out = append(out, fmt.Sprintf("spec: names the person (%s); describe the behaviour, the decision or the future state instead", in.Person))
	}
	return out
}

func mustNotBreak(in SpecInput) []string {
	sec, ok := section(in.Doc, "Must not break")
	if !ok {
		return []string{"spec: no ## Must not break section: list the standing spec items this change could regress, or `none: <reason>`"}
	}
	ids := idPattern.FindAllString(sec, -1)
	if len(ids) == 0 {
		reason, found := strings.CutPrefix(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(sec), "-* ")), "none")
		if found && len(strings.Fields(strings.Trim(reason, ":—- "))) >= 3 {
			return nil
		}
		return []string{"spec: ## Must not break names no item; list the IDs this could regress, or write `none: <reason of three or more words>`"}
	}
	var out []string
	for _, id := range ids {
		switch {
		case !in.Standing[id]:
			out = append(out, fmt.Sprintf("spec: %s is under Must not break but the standing spec has no such item", id))
		case !in.Cited[id]:
			out = append(out, fmt.Sprintf("spec: %s is under Must not break but no test cites it, so nothing would catch a regression; ask for a test first", id))
		}
	}
	return out
}
