package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigSwapSize(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MAINFRAME_DIR", dir)

	if got := configSwapSize(); got != "" {
		t.Fatalf("missing config: got %q, want empty", got)
	}

	path := filepath.Join(dir, "mainframe.yml")
	if err := os.WriteFile(path, []byte("hardening:\n  swap: true\n  swap_size: 4G\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := configSwapSize(); got != "4G" {
		t.Fatalf("got %q, want 4G", got)
	}

	if err := os.WriteFile(path, []byte("hardening:\n  swap: true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := configSwapSize(); got != "" {
		t.Fatalf("no swap_size: got %q, want empty", got)
	}
}
