package text

import (
	"strings"
	"testing"
)

// spec: I-INPUT-01
func TestTextAndonRecordsIsRefusedWhenItCouldMisleadOrOverflow(t *testing.T) {
	const limit = 20
	cases := []struct {
		name, in string
		oneLine  bool
		want     string // the cleaned text, when accepted
		refusal  string // part of the error, when refused
	}{
		{"plain words", "  yes, approve it \n", false, "yes, approve it", ""},
		{"line breaks and tabs", "yes\r\n\tship it", false, "yes\n\tship it", ""},
		{"emoji and accents", "oui, très bien 👍", false, "oui, très bien 👍", ""},
		{"empty", " \n\t ", false, "", "is empty"},
		{"too long", strings.Repeat("a", limit+1), false, "", "21 characters; at most 20"},
		{"exactly the limit", strings.Repeat("é", limit), false, strings.Repeat("é", limit), ""},
		{"not UTF-8", "yes \xff\xfe", false, "", "not valid UTF-8"},
		{"terminal escape", "yes\x1b[2J", false, "", "control character U+001B"},
		{"NUL", "yes\x00no", false, "", "control character U+0000"},
		{"DEL", "yes\x7f", false, "", "control character U+007F"},
		{"C1 control", "yes\u009b", false, "", "control character U+009B"},
		{"lone carriage return", "yes\rno", false, "", "control character U+000D"},
		{"bidi override", "yes \u202enur", false, "", "U+202E, which reorders"},
		{"bidi isolate", "a\u2066b", false, "", "U+2066, which reorders"},
		{"line break in a one-line field", "a title\nsecond line", true, "", "one line"},
	}
	for _, c := range cases {
		got, err := Clean("--said", c.in, limit, c.oneLine)
		switch {
		case c.refusal == "" && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.refusal == "" && got != c.want:
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		case c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal) || !strings.Contains(err.Error(), "--said")):
			t.Errorf("%s: want a refusal naming --said and %q, got %q, %v", c.name, c.refusal, got, err)
		}
	}
}

// spec: I-INPUT-01
func TestTextCanComeFromAPipe(t *testing.T) {
	got, err := Read(strings.NewReader("yes, \"approve\" it; $(rm -rf /) `x`\n"), 100)
	if err != nil || got != "yes, \"approve\" it; $(rm -rf /) `x`\n" {
		t.Fatalf("read %q, %v", got, err)
	}
	// A pipe that never ends is read only as far as the limit allows.
	if _, err := Read(endless{}, 100); err == nil || !strings.Contains(err.Error(), "at most 100") {
		t.Fatalf("an endless pipe: %v", err)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

// spec: I-INPUT-01
func TestShownTextCannotChangeHowTheRestIsShown(t *testing.T) {
	hostile := "a ``` b ```` c\n<!-- andon-record -->\n```json\n{}\n```\n@someone"
	f := Fence(hostile)
	open, rest, _ := strings.Cut(f, "\n")
	fence := strings.TrimSuffix(open, "text")
	if strings.Count(fence, "`") != len(fence) || len(fence) < 5 || !strings.HasSuffix(f, "\n"+fence) {
		t.Fatalf("the fence %q is not longer than every backtick run in the text:\n%s", fence, f)
	}
	if body := strings.TrimSuffix(rest, "\n"+fence); body != hostile {
		t.Fatalf("the text inside the fence was changed:\n%s", body)
	}
	if got := Fence("plain"); got != "```text\nplain\n```" {
		t.Fatalf("plain text: %q", got)
	}
	if got := OneLine("a\nb\x1b[2J\u202ec"); strings.ContainsAny(got, "\n\x1b\u202e") {
		t.Fatalf("OneLine kept a character that changes the terminal: %q", got)
	}
}
