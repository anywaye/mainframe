package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAssetCacheDirPerUser(t *testing.T) {
	if assetCacheDir(0) == assetCacheDir(1000) {
		t.Fatal("asset cache must be isolated per uid")
	}
}

func TestAssetCacheRequiresCompleteMarker(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".version"), []byte(version), 0600); err != nil {
		t.Fatal(err)
	}
	if assetCacheValid(dir) {
		t.Fatal("cache with only a version stamp must be rejected")
	}
	if err := os.WriteFile(filepath.Join(dir, ".complete"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if !assetCacheValid(dir) {
		t.Fatal("completed cache must be accepted")
	}
}

func TestExtractAssetsToIsComplete(t *testing.T) {
	dir := t.TempDir()
	if err := extractAssetsTo(dir); err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, rel := range []string{"lib/harden.sh", "lib/crash-prevention.sh", "audit/audit.sh"} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Errorf("missing %s: %v", rel, err)
			continue
		}
		if len(data) == 0 {
			t.Errorf("empty %s", rel)
		}
	}
}
