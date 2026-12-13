package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentStoreEnabled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mainframe.yml"), []byte("mode: dev\nsecrets:\n  backend: local\n  agent_store: managed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !agentStoreEnabled(dir) {
		t.Fatal("managed agent store not detected")
	}
	if err := os.WriteFile(filepath.Join(dir, "mainframe.yml"), []byte("mode: dev\nsecrets:\n  backend: local\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if agentStoreEnabled(dir) {
		t.Fatal("agent store enabled without config")
	}
}

func TestMachineLocalSecretsNotSynced(t *testing.T) {
	if !machineLocalSecrets["INFISICAL_AGENT_TOKEN"] {
		t.Fatal("agent token must be machine-local and never published")
	}
	if machineLocalSecrets["SSH_KEY_GITHUB"] {
		t.Fatal("canonical secrets must remain publishable")
	}
}
