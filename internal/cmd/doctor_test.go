package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCredentialHelpersArePortable(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gitconfig")
	bad := "[credential \"https://github.com\"]\n\thelper = !/opt/homebrew/bin/gh auth git-credential\n"
	if err := os.WriteFile(cfg, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	if ok, badList := credentialHelpersArePortable(); ok || len(badList) == 0 {
		t.Fatalf("expected non-portable helper, got ok=%v bad=%v", ok, badList)
	}
	good := "[credential \"https://github.com\"]\n\thelper = !gh auth git-credential\n"
	if err := os.WriteFile(cfg, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	if ok, badList := credentialHelpersArePortable(); !ok || len(badList) != 0 {
		t.Fatalf("expected portable helper, got ok=%v bad=%v", ok, badList)
	}
}
