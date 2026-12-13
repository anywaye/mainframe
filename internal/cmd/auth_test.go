package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPerMachineSSHKeyExists(t *testing.T) {
	home := t.TempDir()
	if perMachineSSHKeyExists(home) {
		t.Fatal("expected no per-machine key")
	}
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519_test"), []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	if !perMachineSSHKeyExists(home) {
		t.Fatal("expected per-machine key")
	}
}
