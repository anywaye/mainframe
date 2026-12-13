package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeHost(t *testing.T) {
	cases := map[string]string{
		"Kakas-MacBook-Pro.local": "kakas-macbook-pro-local",
		"dev-mf":                  "dev-mf",
		"!!!":                     "machine",
	}
	for input, want := range cases {
		if got := sanitizeHost(input); got != want {
			t.Errorf("sanitizeHost(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSSHVerificationOK(t *testing.T) {
	output := "Hi kaka-ruto! You've successfully authenticated, but GitHub does not provide shell access.\n"
	if !sshVerificationOK(output, "kaka-ruto") {
		t.Fatal("expected successful verification despite nonzero ssh exit status")
	}
	if sshVerificationOK(output, "someone-else") {
		t.Fatal("expected verification to fail for a different user")
	}
}

func TestManageSSHConfigIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	initial := "Host other\n    HostName example.com\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := manageSSHConfig(path, "/home/u/.ssh/id_ed25519_test"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, initial) {
		t.Error("unrelated SSH config content was lost")
	}
	if strings.Count(text, sshBlockBegin) != 1 || strings.Count(text, sshBlockEnd) != 1 {
		t.Error("SSH config markers are not idempotent")
	}
	if !strings.Contains(text, "IdentityFile /home/u/.ssh/id_ed25519_test") {
		t.Error("managed block is missing IdentityFile")
	}
	if strings.Index(text, sshBlockBegin) > strings.Index(text, "Host other") {
		t.Error("managed block must precede existing Host stanzas")
	}
}
