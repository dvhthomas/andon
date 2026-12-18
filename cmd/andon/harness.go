package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// promptingModes are the harness permission modes that show the person a
// command and wait for them before it runs, when a hook answers "ask".
// Any other mode, or none, may run it unseen.
var promptingModes = []string{"default", "acceptEdits", "plan"}

// harnessPassFile is the one-time pass guard leaves for a person move the
// harness is asking the person about, in the repo's git directory.
const harnessPassFile = "harness-pass"

// harnessPassLife is how long the person has to answer the prompt.
const harnessPassLife = 10 * time.Minute

// harnessPass is what guard leaves: which exact command the person is being
// asked about, in which mode, and when.
type harnessPass struct {
	Args string    `json:"args"` // argsKey of the command's arguments after andon
	Mode string    `json:"mode"`
	At   time.Time `json:"at"`
}

// argsKey fingerprints an andon command's arguments, so a pass fits one
// exact command.
func argsKey(args []string) string {
	sum := sha256.Sum256([]byte(strings.Join(args, "\x00")))
	return hex.EncodeToString(sum[:])
}

// shellSegment is one simple command in a shell line: its words, the text
// it was read from, and whether it holds anything guard cannot read
// without running a shell (variables, substitutions, redirections).
type shellSegment struct {
	words      []string
	raw        string
	unreadable bool
}

// shellSegments splits a shell line into simple commands and their words,
// with the quoting a shell applies. It never runs anything.
func shellSegments(line string) []shellSegment {
	var segs []shellSegment
	var cur shellSegment
	var word strings.Builder
	inWord, quote, escaped := false, rune(0), false
	endWord := func() {
		if inWord {
			cur.words = append(cur.words, word.String())
		}
		word.Reset()
		inWord = false
	}
	endSegment := func() {
		endWord()
		if len(cur.words) > 0 || cur.unreadable {
			segs = append(segs, cur)
		}
		cur = shellSegment{}
	}
	for _, r := range line {
		cur.raw += string(r)
		switch {
		case escaped:
			word.WriteRune(r)
			inWord, escaped = true, false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			case '$', '`':
				cur.unreadable = true
				word.WriteRune(r)
			default:
				word.WriteRune(r)
			}
		case r == '\\':
			escaped = true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ';' || r == '&' || r == '|' || r == '\n':
			endSegment()
		case r == ' ' || r == '\t':
			endWord()
		case strings.ContainsRune("$`<>(){}", r):
			cur.unreadable = true
			word.WriteRune(r)
			inWord = true
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	endSegment()
	return segs
}

// andonArgs is a segment's arguments after the andon command, skipping any
// VAR=value assignments before it; ok is false when it does not run andon.
func andonArgs(words []string) ([]string, bool) {
	for i, w := range words {
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "-") && i < len(words)-1 && !strings.Contains(w, "/") {
			continue
		}
		return words[i+1:], path.Base(w) == "andon"
	}
	return nil, false
}

// asPerson reports whether andon arguments make the move as the person.
func asPerson(args []string) bool {
	for i, a := range args {
		switch {
		case a == "--as=person" || a == "-as=person":
			return true
		case (a == "--as" || a == "-as") && i+1 < len(args) && args[i+1] == "person":
			return true
		}
	}
	return false
}

// personMove finds the person's move in a shell command: the andon
// arguments of `andon issue move ... --as person`. problem says why guard
// cannot let the command ask the person: it names the pass, it hides the
// move from guard, or it makes more than one.
func personMove(command string) (move []string, problem string) {
	if strings.Contains(command, harnessPassFile) {
		return nil, "this command names the pass andon keeps for the person's own confirmation; no agent reads or writes the pass"
	}
	if !strings.Contains(command, "andon") || !strings.Contains(command, "person") {
		return nil, ""
	}
	var moves [][]string
	for _, seg := range shellSegments(command) {
		args, isAndon := andonArgs(seg.words)
		plain := isAndon && !seg.unreadable && len(args) >= 2 && args[0] == "issue" && args[1] == "move"
		switch {
		case plain && asPerson(args):
			moves = append(moves, args)
		case strings.Contains(seg.raw, "person") && strings.Contains(seg.raw, "move") && (seg.unreadable || !plain):
			return nil, "write the person's move as a plain command, `andon issue move N STATE --as person`, with no variables, substitutions or redirections, so the person sees exactly what runs"
		}
	}
	switch len(moves) {
	case 0:
		return nil, ""
	case 1:
		return moves[0], ""
	}
	return nil, "make one person move per command, so the person approves each one on its own (or chain them in one move with --then)"
}

// harnessPassPath is where the pass lives for the repo at root: its git
// directory, shared by every worktree.
func harnessPassPath(root string) (string, error) {
	dir, err := gitOut(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "andon", harnessPassFile), nil
}

// clearHarnessPass removes any pass: the tool call guard is checking is not
// the command the person was asked about.
func clearHarnessPass(root string) {
	if p, err := harnessPassPath(root); err == nil {
		_ = os.Remove(p)
	}
}

// writeHarnessPass leaves the pass for one person move the harness is about
// to ask the person about.
func writeHarnessPass(root string, args []string, mode string) error {
	p, err := harnessPassPath(root)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(harnessPass{Args: argsKey(args), Mode: mode, At: time.Now().UTC()})
	return os.WriteFile(p, b, 0o600)
}

// takeHarnessPass uses up the pass for args, the arguments andon was given
// after its name, and says how the person confirmed; "" when there is no
// fresh pass for exactly this command.
func takeHarnessPass(args []string) string {
	p, err := harnessPassPath(".")
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var pass harnessPass
	if json.Unmarshal(b, &pass) != nil || pass.Args != argsKey(args) || time.Since(pass.At) > harnessPassLife || !slices.Contains(promptingModes, pass.Mode) {
		return ""
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ""
	}
	return fmt.Sprintf("in the harness's permission prompt (%s mode)", pass.Mode)
}

// askThePerson prints the harness's "ask" answer for a person move, naming
// it, so the harness shows the person the command and waits for them.
func askThePerson(out io.Writer, args []string) error {
	what := "andon " + strings.Join(args, " ")
	if len(args) >= 4 {
		what = fmt.Sprintf("move #%s to %s (andon %s)", args[2], args[3], strings.Join(args, " "))
	}
	answer := map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "ask",
		"permissionDecisionReason": "andon: this is the person's own move: " + what + ". Allow it only if you, the person, approve it; andon records that you confirmed it in this prompt.",
	}}
	return json.NewEncoder(out).Encode(answer)
}
