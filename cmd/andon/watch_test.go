package main

import (
	"os"
	"strings"
	"testing"

	"github.com/dvhthomas/andon/internal/config"
)

// secretsSet records what andon watch stores with gh, and answers the
// token prompt with typed.
func secretsSet(t *testing.T, typed string, err error) *[]string {
	t.Helper()
	var set []string
	oldAsk, oldSet := askSecret, setSecret
	askSecret = func(string) (string, error) { return typed, err }
	setSecret = func(repo, name, value string) error {
		set = append(set, repo+" "+name+"="+value)
		return nil
	}
	t.Cleanup(func() { askSecret, setSecret = oldAsk, oldSet })
	return &set
}

// spec: B-WATCH-01
func TestWatchSetsUpAnAgentThatStartsOnThePersonsApproval(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	set := secretsSet(t, "sk-test-token", nil)
	out := captureStdout(t, func() error { return cmdWatch(nil) })
	wf, err := os.ReadFile(watchWorkflow)
	if err != nil {
		t.Fatalf("no workflow written: %v\n%s", err, out)
	}
	for _, want := range []string{"issue_comment", "'dvhthomas'", "/approve", "/revise", "andon issue brief", watchSecret} {
		if !strings.Contains(string(wf), want) {
			t.Errorf("the workflow lacks %q:\n%s", want, wf)
		}
	}
	if len(*set) != 1 || (*set)[0] != "lab/issues "+watchSecret+"=sk-test-token" {
		t.Fatalf("the token was not stored as the repo's secret: %q", *set)
	}

	// Run again: the person's own edits to the workflow are kept.
	mustWrite(t, watchWorkflow, "# mine\n")
	captureStdout(t, func() error { return cmdWatch(nil) })
	if b, _ := os.ReadFile(watchWorkflow); string(b) != "# mine\n" {
		t.Fatal("andon watch overwrote an existing workflow")
	}
}

// spec: B-WATCH-01
func TestWatchWithNoTerminalSaysHowToStoreTheToken(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	set := secretsSet(t, "", errNoTerminal)
	out := captureStdout(t, func() error { return cmdWatch(nil) })
	if len(*set) != 0 || !strings.Contains(out, "gh secret set "+watchSecret+" --repo lab/issues") {
		t.Fatalf("stored %q; printed:\n%s", *set, out)
	}
}

// spec: B-WATCH-01
func TestWatchNeedsThePersonsLoginAndAGitHubTracker(t *testing.T) {
	labRepo(t)
	secretsSet(t, "x", nil)
	if err := cmdWatch(nil); err == nil || !strings.Contains(err.Error(), "github:OWNER/REPO") {
		t.Fatalf("a repo with a local tracker: %v", err)
	}
	personConfirm(t, "agent\ntracker: \"github:lab/issues\"")
	if err := cmdWatch(nil); err == nil || !strings.Contains(err.Error(), "person_github") {
		t.Fatalf("a repo that names no person: %v", err)
	}
	if _, err := os.Stat(watchWorkflow); err == nil {
		t.Fatal("a refused watch wrote the workflow")
	}
}

// spec: B-WATCH-01
func TestInitOffersTheWatcherForAGitHubTracker(t *testing.T) {
	gh, local := config.Defaults(), config.Defaults()
	gh.Tracker = "github:lab/issues"
	if !strings.Contains(initNext(gh), "andon watch") || strings.Contains(initNext(local), "andon watch") {
		t.Fatalf("github:\n%s\nlocal:\n%s", initNext(gh), initNext(local))
	}
}

// spec: B-WATCH-01
func TestTheWatcherInstallsTheAndonThatWroteIt(t *testing.T) {
	cases := map[string]string{
		"v0.2.5":                               "v0.2.5",
		"v0.2.6-0.20261219004839-bb4838fa253e": "v0.2.6-0.20261219004839-bb4838fa253e",
		"(devel)":                              "main",
		"":                                     "main",
	}
	for build, want := range cases {
		if got := watchVersion(build); got != want {
			t.Errorf("watchVersion(%q) = %q, want %q", build, got, want)
		}
	}

	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	secretsSet(t, "", nil)
	captureStdout(t, func() error { return cmdWatch(nil) })
	wf, _ := os.ReadFile(watchWorkflow)
	want := "cmd/andon@" + watchVersion(buildVersion())
	if !strings.Contains(string(wf), want) || strings.Contains(string(wf), "@latest") {
		t.Fatalf("the workflow does not install %q:\n%s", want, wf)
	}
}

// spec: B-WATCH-01
func TestTheWatcherTakesAnAPIKeyAsWellAsASubscriptionToken(t *testing.T) {
	labRepo(t)
	personConfirm(t, "agent\nperson_github: dvhthomas\ntracker: \"github:lab/issues\"")
	set := secretsSet(t, "sk-ant-api03-test", nil)
	captureStdout(t, func() error { return cmdWatch(nil) })
	wf, _ := os.ReadFile(watchWorkflow)
	for _, want := range []string{"secrets." + watchSecret, "secrets." + watchAPIKeySecret} {
		if !strings.Contains(string(wf), want) {
			t.Errorf("the workflow does not read %q:\n%s", want, wf)
		}
	}
	if len(*set) != 1 || (*set)[0] != "lab/issues "+watchAPIKeySecret+"=sk-ant-api03-test" {
		t.Fatalf("an API key was not stored as the API key's secret: %q", *set)
	}

	// With no terminal, the person is told both ways.
	if err := os.Remove(watchWorkflow); err != nil {
		t.Fatal(err)
	}
	secretsSet(t, "", errNoTerminal)
	out := captureStdout(t, func() error { return cmdWatch(nil) })
	if !strings.Contains(out, watchAPIKeySecret) || !strings.Contains(out, "github.com/lab/issues/settings/secrets/actions") {
		t.Fatalf("the no-terminal advice does not offer an API key on the secrets page:\n%s", out)
	}
}
