package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const managedManifestName = ".mainframe-managed.json"

var skillNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// validateSkillNames rejects names that could escape the skills directory.
func validateSkillNames(names []string) error {
	for _, name := range names {
		if !skillNameRE.MatchString(name) {
			return fmt.Errorf("invalid skill name %q: use letters, digits, dot, dash or underscore", name)
		}
	}
	return nil
}

// skillsConfigDir reuses the fleet resolver and verifies it points at a config repo.
func skillsConfigDir() (string, error) {
	dir := resolveConfigDir()
	if _, err := os.Stat(filepath.Join(dir, "mainframe.yml")); err != nil {
		return "", fmt.Errorf("no config repo found: cd into a directory with mainframe.yml, set MAINFRAME_DIR, or run mf init")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return abs, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// skillPathsInRoot maps group/name to absolute path for all skills under root.
// A directory containing SKILL.md is itself a skill; other directories are groups.
func skillPathsInRoot(root string) (map[string]string, error) {
	result := make(map[string]string)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "README.md" {
			continue
		}
		path := filepath.Join(root, name)
		if entry.IsDir() {
			if fileExists(filepath.Join(path, "SKILL.md")) {
				result[name] = path
				continue
			}
			children, err := os.ReadDir(path)
			if err != nil {
				continue
			}
			for _, child := range children {
				childName := child.Name()
				if strings.HasPrefix(childName, ".") || childName == "README.md" {
					continue
				}
				childPath := filepath.Join(path, childName)
				if child.IsDir() && !fileExists(filepath.Join(childPath, "SKILL.md")) {
					continue
				}
				if child.IsDir() || child.Type()&os.ModeSymlink != 0 {
					result[name+"/"+childName] = childPath
				}
			}
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			result[name] = path
		}
	}
	return result, nil
}

func configSkillPaths(configDir string) (map[string]string, error) {
	return skillPathsInRoot(filepath.Join(configDir, "skills"))
}

func installedSkillPaths(home string) (map[string]string, error) {
	return skillPathsInRoot(filepath.Join(home, ".agents", "skills"))
}

type managedManifest struct {
	Version int      `json:"version"`
	Paths   []string `json:"paths"`
}

func manifestPath(home string) string {
	return filepath.Join(home, ".agents", "skills", managedManifestName)
}

func loadManagedManifest(home string) (*managedManifest, error) {
	path := manifestPath(home)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &managedManifest{Version: 1, Paths: []string{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read managed skills manifest %s: %w", path, err)
	}
	var manifest managedManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("invalid managed skills manifest %s: %w", path, err)
	}
	if manifest.Version != 1 {
		return nil, fmt.Errorf("unsupported managed skills manifest version %d in %s", manifest.Version, path)
	}
	if manifest.Paths == nil {
		manifest.Paths = []string{}
	}
	return &manifest, nil
}

func saveManagedManifest(home string, manifest *managedManifest) error {
	path := manifestPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

type skillTarget struct {
	Rel string
	Abs string
}

type removalPlan struct {
	Config       []skillTarget
	Install      []skillTarget
	Unmanaged    []skillTarget
	DropManifest []string
	Names        []string
}

func matchSkillGroup(rel, group string) bool {
	if group == "" {
		return true
	}
	parts := strings.SplitN(rel, "/", 2)
	return parts[0] == group
}

// buildRemovalPlan lists config and managed install paths for the given skill names.
func buildRemovalPlan(configDir, home string, names []string, group string, force, keepInstalled bool) (*removalPlan, error) {
	if err := validateSkillNames(names); err != nil {
		return nil, err
	}
	configPaths, err := configSkillPaths(configDir)
	if err != nil {
		return nil, err
	}
	installedPaths, err := installedSkillPaths(home)
	if err != nil {
		return nil, err
	}
	manifest, err := loadManagedManifest(home)
	if err != nil {
		return nil, err
	}
	managed := make(map[string]bool, len(manifest.Paths))
	for _, path := range manifest.Paths {
		managed[path] = true
	}

	plan := &removalPlan{Names: names}
	for _, name := range names {
		for rel, abs := range configPaths {
			if filepath.Base(rel) == name && matchSkillGroup(rel, group) {
				plan.Config = append(plan.Config, skillTarget{Rel: rel, Abs: abs})
			}
		}
		for rel, abs := range installedPaths {
			if filepath.Base(rel) != name || !matchSkillGroup(rel, group) {
				continue
			}
			if managed[rel] {
				plan.DropManifest = append(plan.DropManifest, rel)
				if !keepInstalled {
					plan.Install = append(plan.Install, skillTarget{Rel: rel, Abs: abs})
				} else {
					plan.Unmanaged = append(plan.Unmanaged, skillTarget{Rel: rel, Abs: abs})
				}
				continue
			}
			if force && !keepInstalled {
				plan.Install = append(plan.Install, skillTarget{Rel: rel, Abs: abs})
			} else {
				plan.Unmanaged = append(plan.Unmanaged, skillTarget{Rel: rel, Abs: abs})
			}
		}
	}

	dedupeTargets := func(targets []skillTarget) []skillTarget {
		seen := make(map[string]bool, len(targets))
		result := make([]skillTarget, 0, len(targets))
		for _, target := range targets {
			if !seen[target.Rel] {
				seen[target.Rel] = true
				result = append(result, target)
			}
		}
		sort.Slice(result, func(i, j int) bool { return result[i].Rel < result[j].Rel })
		return result
	}
	plan.Config = dedupeTargets(plan.Config)
	plan.Install = dedupeTargets(plan.Install)
	plan.Unmanaged = dedupeTargets(plan.Unmanaged)

	seenDrop := make(map[string]bool, len(plan.DropManifest))
	drops := make([]string, 0, len(plan.DropManifest))
	for _, path := range plan.DropManifest {
		if !seenDrop[path] {
			seenDrop[path] = true
			drops = append(drops, path)
		}
	}
	sort.Strings(drops)
	plan.DropManifest = drops
	return plan, nil
}

// executeRemoval stages config deletions, deletes managed installs, and updates the manifest.
func executeRemoval(configDir, home string, plan *removalPlan, doCommit bool) error {
	relPaths := make([]string, 0, len(plan.Config))
	for _, target := range plan.Config {
		rel, err := filepath.Rel(configDir, target.Abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("skill %s is outside config repo %s", target.Rel, configDir)
		}
		relPaths = append(relPaths, filepath.ToSlash(rel))
	}
	if len(relPaths) > 0 {
		inGit := exec.Command("git", "-C", configDir, "rev-parse", "--is-inside-work-tree").Run() == nil
		if inGit {
			args := append([]string{"-C", configDir, "rm", "-r", "--quiet", "--ignore-unmatch", "--"}, relPaths...)
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				return fmt.Errorf("git rm failed: %s: %w", strings.TrimSpace(string(out)), err)
			}
		} else {
			for _, target := range plan.Config {
				if err := os.RemoveAll(target.Abs); err != nil {
					return fmt.Errorf("remove config skill %s: %w", target.Rel, err)
				}
			}
		}
	}

	for _, target := range plan.Install {
		if err := os.RemoveAll(target.Abs); err != nil {
			return fmt.Errorf("remove installed skill %s: %w", target.Rel, err)
		}
	}

	manifest, err := loadManagedManifest(home)
	if err != nil {
		return err
	}
	drop := make(map[string]bool, len(plan.DropManifest))
	for _, path := range plan.DropManifest {
		drop[path] = true
	}
	kept := make([]string, 0, len(manifest.Paths))
	for _, path := range manifest.Paths {
		if !drop[path] {
			kept = append(kept, path)
		}
	}
	if err := saveManagedManifest(home, &managedManifest{Version: 1, Paths: kept}); err != nil {
		return err
	}

	if doCommit {
		message := "Remove skills: " + strings.Join(plan.Names, ", ")
		if out, err := exec.Command("git", "-C", configDir, "commit", "-m", message).CombinedOutput(); err != nil {
			return fmt.Errorf("git commit failed: %s: %w", strings.TrimSpace(string(out)), err)
		}
	}
	return nil
}

// pruneSkills syncs the managed manifest to the full config skill set.
func pruneSkills(configDir, home string, dryRun bool) error {
	manifest, err := loadManagedManifest(home)
	if err != nil {
		return err
	}
	configPaths, err := configSkillPaths(configDir)
	if err != nil {
		return err
	}
	installedPaths, err := installedSkillPaths(home)
	if err != nil {
		return err
	}

	stale := make([]string, 0)
	for _, path := range manifest.Paths {
		if _, ok := configPaths[path]; !ok {
			stale = append(stale, path)
		}
	}
	sort.Strings(stale)
	if dryRun {
		for _, path := range stale {
			fmt.Printf("  [dry-run] Would remove stale managed skill %s\n", path)
		}
		return nil
	}
	for _, path := range stale {
		abs, ok := installedPaths[path]
		if !ok {
			continue
		}
		if err := os.RemoveAll(abs); err != nil {
			return fmt.Errorf("remove stale managed skill %s: %w", path, err)
		}
		fmt.Printf("  Removed stale managed skill %s\n", path)
	}

	managed := make([]string, 0, len(configPaths))
	for path := range configPaths {
		managed = append(managed, path)
	}
	sort.Strings(managed)
	return saveManagedManifest(home, &managedManifest{Version: 1, Paths: managed})
}

// addSkillToConfig copies an external skill into the config repo and stages it.
func addSkillToConfig(configDir, src, group, name string) error {
	if err := validateSkillNames([]string{group, name}); err != nil {
		return err
	}
	if !fileExists(filepath.Join(src, "SKILL.md")) {
		return fmt.Errorf("source %s has no SKILL.md", src)
	}
	dst := filepath.Join(configDir, "skills", group, name)
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("skill %s/%s already exists", group, name)
	}
	copyDirWithSkip(src, dst, managedManifestName)
	if !fileExists(filepath.Join(dst, "SKILL.md")) {
		return fmt.Errorf("failed to copy skill %s into %s", src, dst)
	}
	if exec.Command("git", "-C", configDir, "rev-parse", "--is-inside-work-tree").Run() == nil {
		rel := filepath.ToSlash(filepath.Join("skills", group, name))
		if out, err := exec.Command("git", "-C", configDir, "add", "--", rel).CombinedOutput(); err != nil {
			return fmt.Errorf("git add failed: %s: %w", strings.TrimSpace(string(out)), err)
		}
	}
	return nil
}
