// Package confirm asks the person to approve a move in a dialog, raised by
// the system's own tool, so andon stays one Go binary with nothing linked:
// osascript on macOS, zenity or kdialog on Linux, PowerShell on Windows. The
// question is always handed to the tool as data, never as part of a script.
//
// A dialog shows that someone at the screen clicked; an agent that can drive
// the screen can click it too. It is a speed bump, not a proof.
package confirm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/dvhthomas/andon/internal/text"
)

// MaxQuestion is the longest question a dialog shows, in characters.
const MaxQuestion = 300

// envQuestion carries the question to PowerShell.
const envQuestion = "ANDON_CONFIRM_QUESTION"

// Answer is how the person answered.
type Answer int

const (
	Unavailable Answer = iota // no dialog could be shown; ask another way
	Approved
	Declined // cancelled, closed, or not answered in time
)

func (a Answer) String() string {
	return [...]string{"unavailable", "approved", "declined"}[a]
}

// Env is what Command reads from the system: its name, its PATH and its
// variables. System is the running one; tests pass others.
type Env struct {
	GOOS     string
	LookPath func(string) (string, error)
	Getenv   func(string) string
}

// Cmd is one dialog command: the tool, its arguments, and variables to add.
type Cmd struct {
	Path string
	Args []string
	Env  []string
}

// Runner runs a command and returns its exit code; an error means it could
// not run, or was stopped.
type Runner func(context.Context, Cmd) (int, error)

// Question makes q fit a dialog: one line of at most MaxQuestion
// characters, with no character a terminal or a rich-text dialog would act
// on. Angle brackets become ‹ and ›, since kdialog reads text with a tag in
// it as HTML.
func Question(q string) string {
	q = strings.NewReplacer("<", "‹", ">", "›").Replace(text.OneLine(q))
	if r := []rune(q); len(r) > MaxQuestion {
		q = string(r[:MaxQuestion-1]) + "…"
	}
	return q
}

// appleScript shows the question it is given as its first argument.
var appleScript = []string{
	"-e", "on run argv",
	"-e", `display dialog (item 1 of argv) with title "andon" buttons {"Cancel", "Approve"} default button "Approve" cancel button "Cancel" with icon caution`,
	"-e", "end run",
}

// powerShell shows the question it is given in ANDON_CONFIRM_QUESTION.
const powerShell = `Add-Type -AssemblyName PresentationFramework; ` +
	`$r = [System.Windows.MessageBox]::Show($env:` + envQuestion + `, 'andon', 'OKCancel', 'Question'); ` +
	`if ($r -eq 'OK') { exit 0 } else { exit 1 }`

// Command is the dialog command that asks q on this system, or false when
// the system has no tool for it, or (on Linux) no display to show it on.
func Command(e Env, q string) (Cmd, bool) {
	q = Question(q)
	if strings.HasPrefix(q, "-") {
		q = " " + q // never read as an option
	}
	switch e.GOOS {
	case "darwin":
		if p, err := e.LookPath("osascript"); err == nil {
			return Cmd{Path: p, Args: append(append([]string{}, appleScript...), q)}, true
		}
	case "linux", "freebsd", "openbsd", "netbsd":
		if e.Getenv("DISPLAY") == "" && e.Getenv("WAYLAND_DISPLAY") == "" {
			return Cmd{}, false
		}
		if p, err := e.LookPath("zenity"); err == nil {
			return Cmd{Path: p, Args: []string{"--question", "--title=andon", "--no-markup", "--ok-label=Approve", "--cancel-label=Cancel", "--text=" + q}}, true
		}
		if p, err := e.LookPath("kdialog"); err == nil {
			return Cmd{Path: p, Args: []string{"--title", "andon", "--yes-label", "Approve", "--no-label", "Cancel", "--yesno", q}}, true
		}
	case "windows":
		if p, err := e.LookPath("powershell"); err == nil {
			return Cmd{Path: p, Args: []string{"-NoProfile", "-NonInteractive", "-Command", powerShell}, Env: []string{envQuestion + "=" + q}}, true
		}
	}
	return Cmd{}, false
}

// Ask shows q and waits for the person. Exit 0 is approval and 1 is a
// cancel, for every tool here; anything else, or a tool that cannot start,
// is Unavailable, so the caller asks another way. A ctx that ends first,
// such as a timeout, is Declined.
func Ask(ctx context.Context, e Env, q string, run Runner) Answer {
	c, ok := Command(e, q)
	if !ok {
		return Unavailable
	}
	code, err := run(ctx, c)
	switch {
	case ctx.Err() != nil:
		return Declined
	case err != nil:
		return Unavailable
	case code == 0:
		return Approved
	case code == 1:
		return Declined
	}
	return Unavailable
}

// System is the running system.
func System(goos string) Env {
	return Env{GOOS: goos, LookPath: exec.LookPath, Getenv: os.Getenv}
}

// Run runs c for real.
func Run(ctx context.Context, c Cmd) (int, error) {
	cmd := exec.CommandContext(ctx, c.Path, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case ctx.Err() != nil:
		return -1, ctx.Err()
	case errors.As(err, &exit):
		return exit.ExitCode(), nil
	}
	return -1, err
}
