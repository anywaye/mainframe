package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSkillFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: test\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSkillNames(t *testing.T) {
	for _, name := range []string{"foo", "my-skill.v2", "a1", "37s"} {
		if err := validateSkillNames([]string{name}); err != nil {
			t.Errorf("validateSkillNames(%q) returned error: %v", name, err)
		}
	}
	for _, name := range []string{"../x", "a/b", "..", "/abs", "", "a b", "foo/../bar"} {
		if err := validateSkillNames([]string{name}); err == nil {
			t.Errorf("validateSkillNames(%q) accepted invalid name", name)
		}
	}
}

func TestConfigSkillPaths(t *testing.T) {
	configDir := t.TempDir()
	writeSkillFile(t, filepath.Join(configDir, "skills", "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(configDir, "skills", "common", "bar", "SKILL.md"))
	writeSkillFile(t, filepath.Join(configDir, "skills", "top", "SKILL.md"))
	writeSkillFile(t, filepath.Join(configDir, "skills", "common", "README.md"))

	got, err := configSkillPaths(configDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"common/foo", "common/bar", "top"} {
		if _, ok := got[rel]; !ok {
			t.Errorf("configSkillPaths() missing %q, got %v", rel, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("configSkillPaths() returned %d paths, want 3: %v", len(got), got)
	}
}

func TestInstalledSkillPaths(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".agents", "skills")
	writeSkillFile(t, filepath.Join(root, "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(root, "any", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(root, "top", "SKILL.md"))
	if err := os.WriteFile(filepath.Join(root, managedManifestName), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := installedSkillPaths(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"common/foo", "any/foo", "top"} {
		if _, ok := got[rel]; !ok {
			t.Errorf("installedSkillPaths() missing %q, got %v", rel, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("installedSkillPaths() returned %d paths, want 3: %v", len(got), got)
	}
}

func TestManagedManifestMissingAndRoundTrip(t *testing.T) {
	home := t.TempDir()
	got, err := loadManagedManifest(home)
	if err != nil {
		t.Fatalf("missing manifest should be OK: %v", err)
	}
	if got.Version != 1 || len(got.Paths) != 0 {
		t.Fatalf("missing manifest = %+v, want version 1 empty", got)
	}

	want := &managedManifest{Version: 1, Paths: []string{"common/foo", "any/bar"}}
	if err := saveManagedManifest(home, want); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadManagedManifest(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Paths) != 2 || loaded.Paths[0] != "common/foo" || loaded.Paths[1] != "any/bar" {
		t.Errorf("round-trip = %+v, want %+v", loaded, want)
	}
}

func TestManagedManifestRejectsCorruptAndUnsupportedVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"malformed", "not json"},
		{"unknown version", `{"version":2,"paths":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			root := filepath.Join(home, ".agents", "skills")
			if err := os.MkdirAll(root, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, managedManifestName), []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := loadManagedManifest(home); err == nil {
				t.Error("loadManagedManifest() accepted invalid manifest")
			}
		})
	}
}