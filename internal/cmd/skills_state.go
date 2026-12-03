package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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