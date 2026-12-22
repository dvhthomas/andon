package proof

import (
	"slices"
	"strings"
	"testing"
)

const standing = `# spec

## Behaviours

### B-TAX-01 Tax is added
Example: ` + "`price = 10 + 10%`" + ` shows 11.

### B-TAX-02 Rounding
Rounds to cents.

## Invariants

### I-TAX-01 Never negative
Example: -1 shows an error.
`

func TestItemsAreHeadingsWithTheirBodies(t *testing.T) {
	items := Items(standing)
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	if !slices.Equal(ids, []string{"B-TAX-01", "B-TAX-02", "I-TAX-01"}) {
		t.Fatalf("ids = %v", ids)
	}
	if items[1].Title != "Rounding" || strings.TrimSpace(items[1].Body) != "Rounds to cents." {
		t.Errorf("item 2 = %+v", items[1])
	}
	// The body stops at the next section heading, not only at the next item.
	if strings.Contains(items[1].Body, "Invariants") {
		t.Errorf("body ran into the next section: %q", items[1].Body)
	}
}

// spec: B-PROOF-02
func TestChangedItemsIgnoreWhitespace(t *testing.T) {
	base := Items(standing)
	head := Items(strings.Replace(standing, "Rounds to cents.", "Rounds to\n  cents.", 1) +
		"\n### B-TAX-03 New\nExample: x\n")
	got := Changed(base, head)
	if len(got) != 1 || got[0].ID != "B-TAX-03" {
		t.Fatalf("changed = %+v, want only the new item", got)
	}
	head2 := Items(strings.Replace(standing, "Rounds to cents.", "Rounds to dollars.", 1))
	if got := Changed(base, head2); len(got) != 1 || got[0].ID != "B-TAX-02" {
		t.Fatalf("changed = %+v, want B-TAX-02", got)
	}
}

func TestAnExampleIsAFenceOrAnExampleLine(t *testing.T) {
	for body, want := range map[string]bool{
		"Example: `1 + 1` shows 2.":        true,
		"- **Example:** a → b":             true,
		"```calcmark\nx = 1\n```\nshows 1": true,
		"Rounds to cents.":                 false,
		"For example, it rounds.":          false,
	} {
		if got := HasExample(body); got != want {
			t.Errorf("HasExample(%q) = %v, want %v", body, got, want)
		}
	}
}

const goodSpec = `# 12: Tax

## Why
Because.

## Questions

1. Should tax round per line or per total? Proposed: per line.
   Decision: Tax is rounded on each line, as on a printed receipt.
2. Who reads it? Decision: Shop owners, mostly on phones.
3. What if the price is negative? Decision: A negative price shows an error and never a negative tax.

## Behaviours

### B-TAX-04 Tax shows per line
Example: ` + "`10 + 10%`" + ` shows 11.
Proven by: a golden test of the line.

## Challenges

- architect-1: per-line rounding is what the engine does already.
- tester-1: answered by the example above; a negative price is out of scope.
- reviewer-1: B-TAX-02 could regress; it is under Must not break.

## Must not break

- B-TAX-02
`

func goodInput() SpecInput {
	return SpecInput{
		Doc: goodSpec,
		Challenges: map[string]string{
			"architect": "- architect-1: does the engine round per line?\n",
			"tester":    "- tester-1: what does a negative price do?\n",
			"reviewer":  "- reviewer-1: rounding of B-TAX-02 could change.\n",
		},
		ByOwnRole: map[string]bool{"architect": true, "tester": true, "reviewer": true},
		Answers: []Answer{
			{Question: "Round per line?", Decision: "Tax is rounded on each line, as on a printed receipt."},
			{Question: "Who reads it?", Decision: "Shop owners, mostly on phones."},
			{Question: "Negative price?", Decision: "A negative price shows an error and never a negative tax.", Point: "tester-1"},
		},
		MinQuestions: 3,
		Challengers:  []string{"architect", "tester", "reviewer"},
		Standing:     map[string]bool{"B-TAX-01": true, "B-TAX-02": true},
		Cited:        map[string]bool{"B-TAX-02": true},
	}
}

// spec: B-SPECQ-01
func TestAQuestionedSpecIsReady(t *testing.T) {
	if p := Readiness(goodInput()); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
}

// spec: B-SPECQ-01
// spec: I-PERSON-06
func TestEachMissingPieceIsNamed(t *testing.T) {
	cases := []struct {
		name   string
		change func(*SpecInput)
		want   string
	}{
		{"no questions", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "## Questions", "## Notes", 1)
		}, "no ## Questions (or ## Clarifications) section"},
		{"too few recorded answers", func(in *SpecInput) {
			in.Answers = in.Answers[:2]
		}, "2 recorded answers, at least 3 needed"},
		{"a decision the spec does not state", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "Shop owners, mostly on phones.", "Everyone.", 1)
		}, "does not state the decision recorded for"},
		{"a spec that names the person", func(in *SpecInput) {
			in.Person = "octo"
			in.Doc = strings.Replace(in.Doc, "Because.", "Because @Octo asked for it.", 1)
		}, "names the person (octo)"},
		{"an answer the agent wrote, not recorded", func(in *SpecInput) {
			in.Answers = nil
			in.MinQuestions = 0
			in.Challenges["tester"] = "- tester-1 (ask): what does a negative price do?\n"
		}, "tester-1 asks the person, and the person has not answered it"},
		{"item with no proof line", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "Proven by: a golden test of the line.", "", 1)
		}, "B-TAX-04: no `Proven by:` line"},
		{"item with no example", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "Example: `10 + 10%` shows 11.", "It shows tax.", 1)
		}, "B-TAX-04: no example"},
		{"challenger missing", func(in *SpecInput) {
			delete(in.Challenges, "tester")
		}, "challenges/tester.md"},
		{"challenge written by another role", func(in *SpecInput) {
			in.ByOwnRole["reviewer"] = false
		}, "reviewer's challenge was not committed by the reviewer"},
		{"challenge with no points", func(in *SpecInput) {
			in.Challenges["architect"] = "Looks fine.\n"
		}, "architect raised no points"},
		{"point not answered", func(in *SpecInput) {
			in.Challenges["tester"] += "- tester-2: what about zero?\n"
		}, "tester-2 is not answered"},
		{"no must-not-break", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "## Must not break", "## Other", 1)
		}, "no ## Must not break section"},
		{"must-not-break item nobody tests", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "- B-TAX-02", "- B-TAX-01", 1)
		}, "B-TAX-01 is under Must not break but no test cites it"},
		{"must-not-break unknown item", func(in *SpecInput) {
			in.Doc = strings.Replace(in.Doc, "- B-TAX-02", "- B-NOPE-01", 1)
		}, "B-NOPE-01 is under Must not break but the standing spec has no such item"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := goodInput()
			c.change(&in)
			p := Readiness(in)
			if !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, c.want) }) {
				t.Fatalf("problems %v do not mention %q", p, c.want)
			}
		})
	}
}

// spec: B-SPECQ-01
func TestMustNotBreakMayBeNoneWithAReason(t *testing.T) {
	in := goodInput()
	in.Doc = strings.Replace(in.Doc, "- B-TAX-02\n", "none: a new page that nothing reads yet\n", 1)
	in.Doc = strings.Replace(in.Doc, "B-TAX-02 could regress; it is under Must not break.", "nothing to regress.", 1)
	if p := Readiness(in); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	in.Doc = strings.Replace(in.Doc, "none: a new page that nothing reads yet", "none", 1)
	if p := Readiness(in); len(p) == 0 {
		t.Fatal("a bare none was accepted")
	}
}

// spec: B-SPECQ-01
func TestAPointForThePersonPassesOnceTheyAnswerIt(t *testing.T) {
	in := goodInput()
	in.Challenges["tester"] = "- tester-1 (ask): what does a negative price do?\n"
	if got := Points("tester", in.Challenges["tester"]); !slices.Equal(got, []string{"tester-1"}) {
		t.Fatalf("points = %v", got)
	}
	if p := Readiness(in); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
}

// spec: B-SPECQ-01
func TestASpecToolsClarificationsCountAsTheInterview(t *testing.T) {
	in := goodInput()
	in.Doc = strings.Replace(in.Doc, "## Questions\n\n1. Should tax round per line or per total? Proposed: per line.\n   Decision: Tax is rounded on each line, as on a printed receipt.\n2. Who reads it? Decision: Shop owners, mostly on phones.\n3. What if the price is negative? Decision: A negative price shows an error and never a negative tax.\n",
		"## Clarifications\n\n### Session 2026-12-20\n\n- Q: Round per line or per total? → A: Tax is rounded on each line, as on a printed receipt.\n- Q: Who reads it? → A: Shop owners, mostly on phones.\n- Q: Negative price? → A: A negative price shows an error and never a negative tax.\n", 1)
	if !strings.Contains(in.Doc, "## Clarifications") {
		t.Fatal("the fixture did not change")
	}
	if p := Readiness(in); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
}

// spec: I-PERSON-06
func TestASpecNotNamingThePersonIsReady(t *testing.T) {
	in := goodInput()
	in.Person = "octo"
	if p := Readiness(in); len(p) > 0 {
		t.Fatalf("a spec that never names the person was refused: %v", p)
	}
}
