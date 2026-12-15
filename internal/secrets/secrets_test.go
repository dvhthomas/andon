package secrets

import (
	"strings"
	"testing"
)

// spec: B-SEC-01
func TestCommittedCredentialsAreFound(t *testing.T) {
	// Built at run time so this file never holds a matching literal itself.
	key := "AKIA" + strings.Repeat("Q", 16)
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----"
	gh := "ghp_" + strings.Repeat("a", 36)
	src := "x := 1\naws = \"" + key + "\"\n" + pem + "\ntoken: " + gh + "\n"

	got := Scan("conf.txt", src)
	if len(got) != 3 {
		t.Fatalf("want 3 findings, got %d: %v", len(got), got)
	}
	if got[0].Line != 2 || got[1].Line != 3 || got[2].Line != 4 {
		t.Errorf("findings name the wrong lines: %v", got)
	}
	for _, f := range got {
		if strings.Contains(f.String(), key) || strings.Contains(f.String(), gh) {
			t.Errorf("a finding must not repeat the secret: %s", f)
		}
	}
}

// spec: B-SEC-01
func TestReferencesToASecretAreNotSecrets(t *testing.T) {
	src := "token = op://Lab/github/token\nkey = ${API_KEY}\nAKIA is the AWS prefix\n"
	if got := Scan("env.op", src); len(got) != 0 {
		t.Errorf("references are not secrets, got %v", got)
	}
}
