package cmd

import (
	"fmt"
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

func TestAgentStorePortIsUsedConsistently(t *testing.T) {
	if want := fmt.Sprintf("http://localhost:%d", agentStorePort); agentStoreURL() != want {
		t.Fatalf("agentStoreURL() = %q, want %q", agentStoreURL(), want)
	}
	if want := fmt.Sprintf("127.0.0.1:%d:8080", agentStorePort); agentStorePortMapping() != want {
		t.Fatalf("agentStorePortMapping() = %q, want %q", agentStorePortMapping(), want)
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
