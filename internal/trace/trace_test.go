package trace

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// spec: B-CLI-03
func TestATracedCommandSaysWhatRanHowLongAndHowItEnded(t *testing.T) {
	var b bytes.Buffer
	To(&b)
	defer To(nil)
	_, _ = Output(exec.Command("sh", "-c", "echo oops >&2; exit 3"))
	got := b.String()
	for _, s := range []string{"andon: ran sh -c 'echo oops >&2; exit 3': ", " ms, exit status 3", "  | oops"} {
		if !strings.Contains(got, s) {
			t.Errorf("want %q in:\n%s", s, got)
		}
	}
}

func TestWithNoWriterNothingIsTraced(t *testing.T) {
	To(nil)
	if On() {
		t.Fatal("trace on with no writer")
	}
	if _, err := Output(exec.Command("true")); err != nil {
		t.Fatal(err)
	}
}

func TestShortIsTheFirstLineWithoutGitsPrefix(t *testing.T) {
	if got := Short("fatal: bad revision 'x'\nmore\n"); got != "bad revision 'x'" {
		t.Errorf("got %q", got)
	}
}
