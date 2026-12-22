// Package text checks the free text andon records (a person's relayed words,
// reasons, issue titles) and shows it where it cannot change how anything
// around it is shown. The text comes from agents, so it is treated as input
// from someone who might be trying to mislead.
package text

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on the text andon records.
const (
	MaxWords = 2000 // a person's relayed words, or a reason
	MaxTitle = 200  // an issue's title
)

// reorders are the characters that change the order text is shown in, which
// can make what a reader sees differ from what is recorded.
var reorders = map[rune]bool{
	'\u061c': true, '\u200e': true, '\u200f': true,
	'\u202a': true, '\u202b': true, '\u202c': true, '\u202d': true, '\u202e': true,
	'\u2066': true, '\u2067': true, '\u2068': true, '\u2069': true,
}

// Clean returns s ready to record: line endings made \n and the surrounding
// space trimmed. It refuses text that is empty, longer than limit characters,
// not UTF-8, or that holds a control character (other than a line break or
// tab) or one that reorders text; with oneLine, a line break too. name is the
// flag or variable the text came from, for the error.
func Clean(name, s string, limit int, oneLine bool) (string, error) {
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("%s is not valid UTF-8 text", name)
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return "", fmt.Errorf("%s is empty", name)
	}
	if n := utf8.RuneCountInString(s); n > limit {
		return "", fmt.Errorf("%s is %d characters; at most %d are allowed", name, n, limit)
	}
	for _, r := range s {
		switch {
		case r == '\n' && oneLine:
			return "", fmt.Errorf("%s must be one line", name)
		case r == '\n' || r == '\t':
		case unicode.IsControl(r):
			return "", fmt.Errorf("%s holds the control character U+%04X, which could change how the text is shown; remove it", name, r)
		case reorders[r]:
			return "", fmt.Errorf("%s holds U+%04X, which reorders how the text is shown; remove it", name, r)
		}
	}
	return s, nil
}

// Read reads text from r, such as standard input, and stops reading once it
// has more than limit characters could take, so an endless pipe cannot fill
// memory. Clean checks what it returns.
func Read(r io.Reader, limit int) (string, error) {
	max := int64(limit*utf8.UTFMax + 1)
	b, err := io.ReadAll(io.LimitReader(r, max))
	if err != nil {
		return "", err
	}
	if int64(len(b)) == max {
		return "", fmt.Errorf("the text on standard input is longer than allowed: at most %d characters", limit)
	}
	return string(b), nil
}

// Fence puts s in a Markdown code block that nothing in s can close: the
// fence is longer than any run of backticks in it. Inside, Markdown, HTML,
// links and @-mentions are shown as written and do nothing.
func Fence(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "text\n" + s + "\n" + fence
}

// OneLine shows s on one terminal line: line breaks become spaces, and any
// other character that could move the cursor, recolour or reorder the
// terminal becomes U+FFFD. It is for text recorded before Clean existed, or
// changed by hand.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r) || reorders[r]:
			return utf8.RuneError
		}
		return r
	}, s)
}

// Fingerprint stands in for a person's words in a record that may be public:
// whoever has the words can check them against it, and nobody can read them
// from it (I-PERSON-06). Text that is already a fingerprint is kept as is.
func Fingerprint(words string) string {
	if strings.HasPrefix(words, "sha256:") {
		return words
	}
	sum := sha256.Sum256([]byte(words))
	return "sha256:" + hex.EncodeToString(sum[:])
}
