package cmd

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// secretCanary is a distinctive value used to detect any accidental echo of
// a secret in command output or error messages.
const secretCanary = "CANARY-SECRET-9f3a2b7c"

func writeSecretFile(t *testing.T, dir, name, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertNoValue(t *testing.T, output string) {
	t.Helper()
	if strings.Contains(output, secretCanary) {
		// Deliberately do not print the output: it may contain the secret.
		t.Fatal("secret value leaked into command output or error")
	}
}

func resetSetFlags(t *testing.T) {
	t.Helper()
	secretsSetFile = ""
	secretsSetStdin = false
	t.Cleanup(func() {
		secretsSetFile = ""
		secretsSetStdin = false
	})
}

func TestSecretValueFromFile(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name       string
		setup      func(t *testing.T) string
		want       string
		wantErrSub string
	}{
		{
			name:       "missing file",
			setup:      func(t *testing.T) string { return filepath.Join(dir, "missing.txt") },
			wantErrSub: "does not exist",
		},
		{
			name:       "directory",
			setup:      func(t *testing.T) string { return dir },
			wantErrSub: "is a directory",
		},
		{
			name: "unreadable file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "unreadable.txt", secretCanary, 0000)
			},
			wantErrSub: "not readable by its owner",
		},
		{
			name: "empty file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "empty.txt", "", 0600)
			},
			wantErrSub: "empty",
		},
		{
			name: "newline-only file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "newline.txt", "\n\n", 0600)
			},
			wantErrSub: "empty",
		},
		{
			name: "world-readable file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "wide.txt", secretCanary, 0644)
			},
			wantErrSub: "wider than 0600",
		},
		{
			name: "group-writable file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "wide2.txt", secretCanary, 0666)
			},
			wantErrSub: "wider than 0600",
		},
		{
			name: "owner-executable file",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "exec.txt", secretCanary, 0700)
			},
			wantErrSub: "wider than 0600",
		},
		{
			name: "mode 0600 with trailing newline",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "good.txt", secretCanary+"\n", 0600)
			},
			want: secretCanary,
		},
		{
			name: "mode 0400 (narrower than 0600)",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "ro.txt", secretCanary, 0400)
			},
			want: secretCanary,
		},
		{
			name: "trailing spaces preserved",
			setup: func(t *testing.T) string {
				return writeSecretFile(t, dir, "spaces.txt", secretCanary+"  \n", 0600)
			},
			want: secretCanary + "  ",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.setup(t)
			got, err := secretValueFromFile(path)
			if tc.wantErrSub != "" {
				if err == nil {
					t.Fatal("expected an error")
				}
				if !strings.Contains(err.Error(), tc.wantErrSub) {
					t.Fatalf("error does not mention %q", tc.wantErrSub)
				}
				assertNoValue(t, err.Error())
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSecretValueFromStdin(t *testing.T) {
	got, err := secretValueFromStdin(strings.NewReader(secretCanary + "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got != secretCanary {
		t.Fatalf("got %q, want %q", got, secretCanary)
	}

	_, err = secretValueFromStdin(strings.NewReader("\n"))
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty-value error, got %v", err)
	}
	assertNoValue(t, err.Error())

	_, err = secretValueFromStdin(iotest.ErrReader(errors.New("reader failed")))
	if err == nil || !strings.Contains(err.Error(), "cannot read secret from stdin") {
		t.Fatalf("expected read error, got %v", err)
	}
}

func TestSecretsSetArgsValidation(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		stdin   bool
		args    []string
		wantErr bool
	}{
		{"legacy one pair", "", false, []string{"A=1"}, false},
		{"legacy many pairs", "", false, []string{"A=1", "B=2"}, false},
		{"legacy no args", "", false, nil, true},
		{"file with key", "/tmp/secret", false, []string{"TOKEN"}, false},
		{"file without key", "/tmp/secret", false, nil, true},
		{"file with two keys", "/tmp/secret", false, []string{"A", "B"}, true},
		{"file with KEY=VALUE", "/tmp/secret", false, []string{"TOKEN=abc"}, true},
		{"stdin with key", "", true, []string{"TOKEN"}, false},
		{"stdin and file", "/tmp/secret", true, []string{"TOKEN"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resetSetFlags(t)
			secretsSetFile = tc.file
			secretsSetStdin = tc.stdin
			err := secretsSetCmd.Args(secretsSetCmd, tc.args)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Args error = %v, wantErr %v", err, tc.wantErr)
			}
			if err != nil {
				assertNoValue(t, err.Error())
			}
		})
	}
}

func TestSecretsSetHelpDocumentsSafeInput(t *testing.T) {
	for _, frag := range []string{"--file", "--stdin", "0600", "empty", "exist", "readable", "LESS SAFE"} {
		if !strings.Contains(secretsSetCmd.Long, frag) {
			t.Errorf("help text missing %q", frag)
		}
	}
	if !strings.Contains(secretsSetCmd.Short, "less safe") {
		t.Errorf("short help should mark KEY=VALUE as less safe: %q", secretsSetCmd.Short)
	}
}

func TestSecretsSetFromSafeSources(t *testing.T) {
	if _, err := exec.LookPath("age"); err != nil {
		t.Skip("age not installed")
	}
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("age-keygen not installed")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := secretsInitCmd.RunE(secretsInitCmd, nil); err != nil {
		t.Fatal(err)
	}

	t.Run("file value is stored and never echoed", func(t *testing.T) {
		resetSetFlags(t)
		path := writeSecretFile(t, t.TempDir(), "value.txt", secretCanary+"\n", 0600)
		secretsSetFile = path

		var buf bytes.Buffer
		secretsSetCmd.SetOut(&buf)
		defer secretsSetCmd.SetOut(nil)

		if err := secretsSetCmd.RunE(secretsSetCmd, []string{"TOKEN_FROM_FILE"}); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		assertNoValue(t, out)
		if !strings.Contains(out, "Set: TOKEN_FROM_FILE") {
			t.Fatal("output should name the key that was set")
		}
		got, err := getLocalSecret("TOKEN_FROM_FILE")
		if err != nil {
			t.Fatal(err)
		}
		if got != secretCanary {
			t.Fatal("stored value does not match file contents")
		}
	})

	t.Run("stdin value is stored and never echoed", func(t *testing.T) {
		resetSetFlags(t)
		secretsSetStdin = true

		var buf bytes.Buffer
		secretsSetCmd.SetOut(&buf)
		secretsSetCmd.SetIn(strings.NewReader(secretCanary + "\n"))
		defer func() {
			secretsSetCmd.SetOut(nil)
			secretsSetCmd.SetIn(nil)
		}()

		if err := secretsSetCmd.RunE(secretsSetCmd, []string{"TOKEN_FROM_STDIN"}); err != nil {
			t.Fatal(err)
		}
		assertNoValue(t, buf.String())
		got, err := getLocalSecret("TOKEN_FROM_STDIN")
		if err != nil {
			t.Fatal(err)
		}
		if got != secretCanary {
			t.Fatal("stored value does not match stdin contents")
		}
	})

	t.Run("wide mode is refused without echoing", func(t *testing.T) {
		resetSetFlags(t)
		path := writeSecretFile(t, t.TempDir(), "wide.txt", secretCanary, 0644)
		secretsSetFile = path

		var buf bytes.Buffer
		secretsSetCmd.SetOut(&buf)
		defer secretsSetCmd.SetOut(nil)

		err := secretsSetCmd.RunE(secretsSetCmd, []string{"TOKEN_WIDE"})
		if err == nil {
			t.Fatal("expected a refusal")
		}
		if !strings.Contains(err.Error(), "wider than 0600") {
			t.Fatalf("unexpected error: %v", err)
		}
		assertNoValue(t, err.Error())
		assertNoValue(t, buf.String())
		if _, err := getLocalSecret("TOKEN_WIDE"); err == nil {
			t.Fatal("secret was stored despite refusal")
		}
	})

	t.Run("empty file is refused", func(t *testing.T) {
		resetSetFlags(t)
		path := writeSecretFile(t, t.TempDir(), "empty.txt", "", 0600)
		secretsSetFile = path

		err := secretsSetCmd.RunE(secretsSetCmd, []string{"TOKEN_EMPTY"})
		if err == nil || !strings.Contains(err.Error(), "empty") {
			t.Fatalf("expected empty-value error, got %v", err)
		}
		assertNoValue(t, err.Error())
	})

	t.Run("missing file is refused", func(t *testing.T) {
		resetSetFlags(t)
		secretsSetFile = filepath.Join(t.TempDir(), "absent.txt")

		err := secretsSetCmd.RunE(secretsSetCmd, []string{"TOKEN_MISSING"})
		if err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("expected missing-file error, got %v", err)
		}
		assertNoValue(t, err.Error())
	})

	t.Run("malformed legacy arg does not echo the value", func(t *testing.T) {
		resetSetFlags(t)

		var buf bytes.Buffer
		secretsSetCmd.SetOut(&buf)
		defer secretsSetCmd.SetOut(nil)

		if err := secretsSetCmd.RunE(secretsSetCmd, []string{"=" + secretCanary}); err == nil {
			t.Fatal("expected an error for a malformed pair")
		}
		assertNoValue(t, buf.String())
	})
}
