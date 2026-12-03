package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

type skillFixture struct {
	configDir string
	home      string
}

func newSkillFixture(t *testing.T) skillFixture {
	t.Helper()
	f := skillFixture{configDir: t.TempDir(), home: t.TempDir()}
	writeSkillFile(t, filepath.Join(f.configDir, "skills", "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(f.home, ".agents", "skills", "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(f.home, ".agents", "skills", "common", "bar", "SKILL.md"))
	writeSkillFile(t, filepath.Join(f.home, ".agents", "skills", "any", "foo", "SKILL.md"))
	if err := saveManagedManifest(f.home, &managedManifest{Version: 1, Paths: []string{"common/foo", "common/bar"}}); err != nil {
		t.Fatal(err)
	}
	return f
}

func targetsHave(ts []skillTarget, rel string) bool {
	for _, target := range ts {
		if target.Rel == rel {
			return true
		}
	}
	return false
}

func TestBuildRemovalPlan(t *testing.T) {
	f := newSkillFixture(t)

	plan, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !targetsHave(plan.Config, "common/foo") || !targetsHave(plan.Install, "common/foo") {
		t.Errorf("plan = %+v, want config and managed install for common/foo", plan)
	}
	if !targetsHave(plan.Unmanaged, "any/foo") {
		t.Errorf("plan = %+v, want unmanaged any/foo", plan)
	}
	if targetsHave(plan.Install, "common/bar") {
		t.Errorf("plan = %+v, should not include common/bar", plan)
	}

	forced, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !targetsHave(forced.Install, "any/foo") || len(forced.Unmanaged) != 0 {
		t.Errorf("forced plan = %+v, want any/foo promoted to install", forced)
	}

	grouped, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "common", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(grouped.Unmanaged) != 0 || !targetsHave(grouped.Install, "common/foo") {
		t.Errorf("grouped plan = %+v, want only common/foo", grouped)
	}

	kept, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept.Install) != 0 || !targetsHave(kept.Config, "common/foo") {
		t.Errorf("keep-installed plan = %+v, want config only", kept)
	}
	if !targetsHave(kept.Unmanaged, "common/foo") {
		t.Errorf("keep-installed plan = %+v, want kept install reported as unmanaged", kept)
	}
	if !containsString(kept.DropManifest, "common/foo") {
		t.Errorf("keep-installed plan = %+v, want common/foo dropped from manifest", kept)
	}

	if _, err := buildRemovalPlan(f.configDir, f.home, []string{"../evil"}, "", false, false); err == nil {
		t.Error("buildRemovalPlan accepted invalid name")
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestExecuteRemoval(t *testing.T) {
	f := newSkillFixture(t)
	gitRun(t, f.configDir, "init", "-q")
	gitRun(t, f.configDir, "config", "user.email", "test@example.com")
	gitRun(t, f.configDir, "config", "user.name", "Test")
	gitRun(t, f.configDir, "add", ".")
	gitRun(t, f.configDir, "commit", "-qm", "init")

	plan, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeRemoval(f.configDir, f.home, plan, false); err != nil {
		t.Fatal(err)
	}

	configSkill := filepath.Join(f.configDir, "skills", "common", "foo")
	install := filepath.Join(f.home, ".agents", "skills", "common", "foo")
	if fileExists(filepath.Join(configSkill, "SKILL.md")) {
		t.Error("config skill still exists")
	}
	if fileExists(filepath.Join(install, "SKILL.md")) {
		t.Error("managed install still exists")
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "common", "bar", "SKILL.md")) {
		t.Error("common/bar was deleted")
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "any", "foo", "SKILL.md")) {
		t.Error("unmanaged any/foo was deleted")
	}
	manifest, err := loadManagedManifest(f.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Paths) != 1 || manifest.Paths[0] != "common/bar" {
		t.Errorf("manifest = %+v, want only common/bar", manifest)
	}
	status := gitRun(t, f.configDir, "status", "--porcelain")
	if !strings.Contains(status, "skills/common/foo") {
		t.Errorf("git status = %q, want staged deletion", status)
	}
}

func TestExecuteRemovalKeepsSymlinkTarget(t *testing.T) {
	f := newSkillFixture(t)
	target := t.TempDir()
	writeSkillFile(t, filepath.Join(target, "SKILL.md"))
	link := filepath.Join(f.home, ".agents", "skills", "common", "linked")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	manifest, err := loadManagedManifest(f.home)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Paths = append(manifest.Paths, "common/linked")
	if err := saveManagedManifest(f.home, manifest); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.configDir, "init", "-q")

	plan, err := buildRemovalPlan(f.configDir, f.home, []string{"linked"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeRemoval(f.configDir, f.home, plan, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Errorf("symlink still present: %v", err)
	}
	if !fileExists(filepath.Join(target, "SKILL.md")) {
		t.Error("symlink target was deleted")
	}
}

func TestExecuteRemovalGitFailureDoesNotDeleteInstall(t *testing.T) {
	f := newSkillFixture(t)
	gitRun(t, f.configDir, "init", "-q")
	gitRun(t, f.configDir, "config", "user.email", "test@example.com")
	gitRun(t, f.configDir, "config", "user.name", "Test")
	gitRun(t, f.configDir, "add", "skills/common/foo/SKILL.md")
	gitRun(t, f.configDir, "commit", "-qm", "init")
	if err := os.WriteFile(filepath.Join(f.configDir, "skills", "common", "foo", "SKILL.md"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.configDir, "add", "skills/common/foo/SKILL.md")

	plan, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeRemoval(f.configDir, f.home, plan, false); err == nil {
		t.Error("executeRemoval succeeded despite staged git changes")
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "common", "foo", "SKILL.md")) {
		t.Error("install was deleted before git failure")
	}
}

func TestExecuteRemovalCanCommit(t *testing.T) {
	f := newSkillFixture(t)
	gitRun(t, f.configDir, "init", "-q")
	gitRun(t, f.configDir, "config", "user.email", "test@example.com")
	gitRun(t, f.configDir, "config", "user.name", "Test")
	gitRun(t, f.configDir, "add", ".")
	gitRun(t, f.configDir, "commit", "-qm", "init")

	plan, err := buildRemovalPlan(f.configDir, f.home, []string{"foo"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeRemoval(f.configDir, f.home, plan, true); err != nil {
		t.Fatal(err)
	}
	subject := gitRun(t, f.configDir, "log", "-1", "--pretty=%s")
	if !strings.Contains(subject, "Remove skills: foo") {
		t.Errorf("commit subject = %q", subject)
	}
}
func TestPruneSkills(t *testing.T) {
	f := newSkillFixture(t)
	if err := pruneSkills(f.configDir, f.home, false); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(f.home, ".agents", "skills", "common", "bar", "SKILL.md")) {
		t.Error("stale common/bar was not removed")
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "common", "foo", "SKILL.md")) {
		t.Error("current common/foo was removed")
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "any", "foo", "SKILL.md")) {
		t.Error("local-only any/foo was removed")
	}
	manifest, err := loadManagedManifest(f.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Paths) != 1 || manifest.Paths[0] != "common/foo" {
		t.Errorf("manifest = %+v, want only common/foo", manifest)
	}
}

func TestPruneSkillsSeedsManifest(t *testing.T) {
	configDir := t.TempDir()
	home := t.TempDir()
	writeSkillFile(t, filepath.Join(configDir, "skills", "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(home, ".agents", "skills", "common", "foo", "SKILL.md"))
	if err := pruneSkills(configDir, home, false); err != nil {
		t.Fatal(err)
	}
	manifest, err := loadManagedManifest(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Paths) != 1 || manifest.Paths[0] != "common/foo" {
		t.Errorf("manifest = %+v, want seeded common/foo", manifest)
	}
}

func TestPruneSkillsDryRun(t *testing.T) {
	f := newSkillFixture(t)
	if err := pruneSkills(f.configDir, f.home, true); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(f.home, ".agents", "skills", "common", "bar", "SKILL.md")) {
		t.Error("dry-run removed common/bar")
	}
	manifest, err := loadManagedManifest(f.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Paths) != 2 {
		t.Errorf("dry-run rewrote manifest: %+v", manifest)
	}
}

func TestCopyDirSkipsManagedManifest(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeSkillFile(t, filepath.Join(src, "foo", "SKILL.md"))
	if err := os.WriteFile(filepath.Join(src, managedManifestName), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	copyDirWithSkip(src, dst, managedManifestName)
	if fileExists(filepath.Join(dst, managedManifestName)) {
		t.Error("managed manifest was copied into config")
	}
	if !fileExists(filepath.Join(dst, "foo", "SKILL.md")) {
		t.Error("skill file was not copied")
	}
}

func TestSkillsLifecycleAcrossHomes(t *testing.T) {
	configDir := t.TempDir()
	homeA := t.TempDir()
	homeB := t.TempDir()
	writeSkillFile(t, filepath.Join(configDir, "skills", "common", "foo", "SKILL.md"))
	writeSkillFile(t, filepath.Join(homeA, ".agents", "skills", "common", "foo", "SKILL.md"))
	if err := pruneSkills(configDir, homeA, false); err != nil {
		t.Fatal(err)
	}
	manifestA, _ := loadManagedManifest(homeA)
	if !containsString(manifestA.Paths, "common/foo") {
		t.Fatalf("apply did not register new skill: %+v", manifestA)
	}

	gitRun(t, configDir, "init", "-q")
	gitRun(t, configDir, "config", "user.email", "test@example.com")
	gitRun(t, configDir, "config", "user.name", "Test")
	gitRun(t, configDir, "add", ".")
	gitRun(t, configDir, "commit", "-qm", "init")
	plan, err := buildRemovalPlan(configDir, homeA, []string{"foo"}, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeRemoval(configDir, homeA, plan, false); err != nil {
		t.Fatal(err)
	}

	// Second machine still has the old install and manifest entry, then pulls config and applies.
	writeSkillFile(t, filepath.Join(homeB, ".agents", "skills", "common", "foo", "SKILL.md"))
	if err := saveManagedManifest(homeB, &managedManifest{Version: 1, Paths: []string{"common/foo"}}); err != nil {
		t.Fatal(err)
	}
	if err := pruneSkills(configDir, homeB, false); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(homeB, ".agents", "skills", "common", "foo", "SKILL.md")) {
		t.Error("removal did not converge on second home")
	}
	manifestB, _ := loadManagedManifest(homeB)
	if len(manifestB.Paths) != 0 {
		t.Errorf("second home manifest = %+v, want empty", manifestB)
	}
}

func TestAddSkillToConfig(t *testing.T) {
	configDir := t.TempDir()
	gitRun(t, configDir, "init", "-q")
	gitRun(t, configDir, "config", "user.email", "test@example.com")
	gitRun(t, configDir, "config", "user.name", "Test")
	src := t.TempDir()
	writeSkillFile(t, filepath.Join(src, "SKILL.md"))
	if err := os.WriteFile(filepath.Join(src, "extra.txt"), []byte("extra"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, managedManifestName), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := addSkillToConfig(configDir, src, "common", "new-skill"); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(configDir, "skills", "common", "new-skill")
	if !fileExists(filepath.Join(dst, "SKILL.md")) || !fileExists(filepath.Join(dst, "extra.txt")) {
		t.Error("skill files were not copied")
	}
	if fileExists(filepath.Join(dst, managedManifestName)) {
		t.Error("manifest was copied with the skill")
	}
	if out := gitRun(t, configDir, "status", "--porcelain"); !strings.Contains(out, "skills/common/new-skill/SKILL.md") {
		t.Errorf("git status = %q, want staged skill", out)
	}
	if err := addSkillToConfig(configDir, src, "common", "new-skill"); err == nil {
		t.Error("addSkillToConfig overwrote an existing skill")
	}
}

func TestAddSkillToConfigRejectsInvalidInput(t *testing.T) {
	configDir := t.TempDir()
	srcWithoutSkill := t.TempDir()
	if err := addSkillToConfig(configDir, srcWithoutSkill, "common", "foo"); err == nil {
		t.Error("addSkillToConfig accepted source without SKILL.md")
	}
	src := t.TempDir()
	writeSkillFile(t, filepath.Join(src, "SKILL.md"))
	for _, name := range []string{"../evil", "a/b"} {
		if err := addSkillToConfig(configDir, src, "common", name); err == nil {
			t.Errorf("addSkillToConfig accepted invalid name %q", name)
		}
	}
	if err := addSkillToConfig(configDir, src, "../evil", "foo"); err == nil {
		t.Error("addSkillToConfig accepted invalid group")
	}
}
