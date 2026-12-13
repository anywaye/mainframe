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
