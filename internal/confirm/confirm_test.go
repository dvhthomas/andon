package confirm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// system is a machine with the given tools on its PATH and variables set.
func system(goos string, tools []string, vars map[string]string) Env {
	return Env{
		GOOS: goos,
		LookPath: func(name string) (string, error) {
			if slices.Contains(tools, name) {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		Getenv: func(k string) string { return vars[k] },
	}
}

// A title an agent wrote, trying to break out of each tool's quoting.
const hostile = `Fix it" & do shell script "touch /tmp/pwned" & "'; Start-Process calc; '$(id)<b>x</b>`

// spec: I-PERSON-01
func TestEachSystemAsksWithItsOwnTool(t *testing.T) {
	cases := []struct {
		name  string
		env   Env
		tool  string
		found bool
	}{
		{"macOS", system("darwin", []string{"osascript"}, nil), "osascript", true},
		{"Linux with zenity", system("linux", []string{"zenity", "kdialog"}, map[string]string{"DISPLAY": ":0"}), "zenity", true},
		{"Linux with kdialog only", system("linux", []string{"kdialog"}, map[string]string{"WAYLAND_DISPLAY": "wayland-0"}), "kdialog", true},
		{"Linux with no display", system("linux", []string{"zenity"}, nil), "", false},
		{"Linux with no tool", system("linux", nil, map[string]string{"DISPLAY": ":0"}), "", false},
		{"Windows", system("windows", []string{"powershell"}, nil), "powershell", true},
		{"another system", system("plan9", []string{"osascript", "zenity", "powershell"}, map[string]string{"DISPLAY": ":0"}), "", false},
	}
	for _, c := range cases {
		cmd, ok := Command(c.env, "Approve #7?")
		if ok != c.found || (ok && !strings.HasSuffix(cmd.Path, "/"+c.tool)) {
			t.Errorf("%s: got %v %+v, want %q", c.name, ok, cmd, c.tool)
		}
	}
}

// spec: I-INPUT-02
func TestTheQuestionIsHandedOverAsDataNotScript(t *testing.T) {
	for _, env := range []Env{
		system("darwin", []string{"osascript"}, nil),
		system("linux", []string{"zenity"}, map[string]string{"DISPLAY": ":0"}),
		system("linux", []string{"kdialog"}, map[string]string{"DISPLAY": ":0"}),
		system("windows", []string{"powershell"}, nil),
	} {
		cmd, ok := Command(env, hostile)
		if !ok {
			t.Fatalf("%s: no dialog", env.GOOS)
		}
		q := Question(hostile)
		if strings.ContainsAny(q, "<>") {
			t.Fatalf("a tag could be read as rich text: %q", q)
		}
		var carriers int
		for _, a := range append(slices.Clone(cmd.Args), cmd.Env...) {
			switch {
			case a == q, a == "--text="+q, a == envQuestion+"="+q:
				carriers++
			case strings.Contains(a, "pwned"):
				t.Errorf("%s: the question is inside a script argument: %q", cmd.Path, a)
			}
		}
		if carriers != 1 {
			t.Errorf("%s: the question should be exactly one argument or variable of its own: %+v", cmd.Path, cmd)
		}
		if strings.HasSuffix(cmd.Path, "zenity") && !slices.Contains(cmd.Args, "--no-markup") {
			t.Errorf("zenity would read the question as markup: %v", cmd.Args)
		}
	}
}

// spec: I-PERSON-01
func TestAnAnswerIsReadFromHowTheToolExits(t *testing.T) {
	env := system("darwin", []string{"osascript"}, nil)
	exits := func(code int, err error) Runner {
		return func(context.Context, Cmd) (int, error) { return code, err }
	}
	cases := []struct {
		run  Runner
		want Answer
	}{
		{exits(0, nil), Approved},
		{exits(1, nil), Declined},
		{exits(-1, errors.New("cannot start")), Unavailable},
		{exits(2, nil), Unavailable},
	}
	for i, c := range cases {
		if got := Ask(context.Background(), env, "Approve #7?", c.run); got != c.want {
			t.Errorf("case %d: got %v, want %v", i, got, c.want)
		}
	}
	if got := Ask(context.Background(), system("linux", nil, nil), "Approve #7?", exits(0, nil)); got != Unavailable {
		t.Errorf("no tool: got %v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Ask(ctx, env, "Approve #7?", exits(-1, context.Canceled)); got != Declined {
		t.Errorf("a dialog nobody answered in time: got %v, want Declined", got)
	}
}

// spec: I-INPUT-02
func TestTheQuestionIsOneShortLine(t *testing.T) {
	q := Question("Approve #7 \"" + strings.Repeat("long title ", 60) + "\"\nsecond line\x1b[2J?")
	if strings.ContainsAny(q, "\n\x1b") || len([]rune(q)) > MaxQuestion || !strings.HasSuffix(q, "…") {
		t.Fatalf("%q", q)
	}
	if q := Question("Approve #7?"); q != "Approve #7?" {
		t.Fatalf("a short question was changed: %q", q)
	}
}
