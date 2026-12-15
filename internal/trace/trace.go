// Package trace writes what andon is doing, for --verbose: each process it
// starts, in which folder, how long it took and how it ended. With no
// writer set it does nothing, so normal output never changes.
package trace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

var out io.Writer

// To sends the trace to w; nil turns it off.
func To(w io.Writer) { out = w }

// On reports whether the trace is being written.
func On() bool { return out != nil }

// Printf writes one line of the trace, prefixed "andon: ".
func Printf(format string, a ...any) {
	if out != nil {
		_, _ = fmt.Fprintf(out, "andon: "+format+"\n", a...)
	}
}

// Output runs cmd as cmd.Output does, and traces it.
func Output(cmd *exec.Cmd) ([]byte, error) {
	var stderr bytes.Buffer
	if cmd.Stderr == nil {
		cmd.Stderr = &stderr
	}
	start := time.Now()
	b, err := cmd.Output()
	done(cmd, start, err, stderr.String())
	if err != nil && stderr.Len() > 0 {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			exit.Stderr = stderr.Bytes()
		}
	}
	return b, err
}

// CombinedOutput runs cmd as cmd.CombinedOutput does, and traces it.
func CombinedOutput(cmd *exec.Cmd) ([]byte, error) {
	start := time.Now()
	b, err := cmd.CombinedOutput()
	errText := ""
	if err != nil {
		errText = string(b)
	}
	done(cmd, start, err, errText)
	return b, err
}

// Run runs cmd as cmd.Run does, and traces it.
func Run(cmd *exec.Cmd) error {
	start := time.Now()
	err := cmd.Run()
	done(cmd, start, err, "")
	return err
}

func done(cmd *exec.Cmd, start time.Time, err error, errText string) {
	if out == nil {
		return
	}
	ms := time.Since(start).Milliseconds()
	where := ""
	if cmd.Dir != "" && cmd.Dir != "." {
		where = " (in " + cmd.Dir + ")"
	}
	status := "ok"
	if err != nil {
		status = err.Error()
	}
	Printf("ran %s%s: %d ms, %s", Command(cmd.Args), where, ms, status)
	for line := range strings.Lines(strings.TrimSpace(errText)) {
		Printf("  | %s", strings.TrimRight(line, "\n"))
	}
}

// Command is args as a person would type them, quoting what needs it.
func Command(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"$`\\|&;<>()*?[]{}%\x1e\x1f") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		quoted[i] = a
	}
	return strings.Join(quoted, " ")
}

// Short is the first line a failed command wrote, for an error message
// that stays readable; --verbose shows the rest.
func Short(text string) string {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "fatal: ")
		line = strings.TrimPrefix(line, "error: ")
		if line != "" {
			return line
		}
	}
	return ""
}

// Failed is the error for a command that failed: its name and subcommand
// and the first line it wrote, wrapping err. The full command and output
// are in the --verbose trace.
func Failed(args []string, err error, output []byte) error {
	name := strings.Join(args[:min(2, len(args))], " ")
	if why := Short(string(output)); why != "" {
		return &failed{fmt.Sprintf("%s: %s", name, why), err}
	}
	return &failed{name + " failed; run again with --verbose to see the command and its output", err}
}

type failed struct {
	msg string
	err error
}

func (f *failed) Error() string { return f.msg }
func (f *failed) Unwrap() error { return f.err }
