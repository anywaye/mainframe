package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type codeLayoutConfig struct {
	CodeRoot string `yaml:"code_root"`
	Refs     struct {
		Dir     string `yaml:"dir"`
		Shallow bool   `yaml:"shallow"`
		Repos   []struct {
			Name string `yaml:"name"`
			URL  string `yaml:"url"`
		} `yaml:"repos"`
	} `yaml:"refs"`
	Worktrees []struct {
		Repo   string `yaml:"repo"`
		Name   string `yaml:"name"`
		Branch string `yaml:"branch"`
	} `yaml:"worktrees"`
	Dev struct {
		WorktreesDir string `yaml:"worktrees_dir"`
	} `yaml:"dev"`
}

func loadCodeLayout() (codeLayoutConfig, error) {
	var cfg codeLayoutConfig
	data, err := os.ReadFile("mainframe.yml")
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.CodeRoot == "" {
		home, _ := os.UserHomeDir()
		cfg.CodeRoot = filepath.Join(home, "code")
	} else {
		cfg.CodeRoot = expandHome(cfg.CodeRoot)
	}
	return cfg, nil
}

// applyRefs clones configured third-party repos shallowly under the code root.
// These are references, not owned repos: mf never pushes to them.
func applyRefs(dryRun bool) {
	fmt.Println("\n[19/20] Syncing third-party refs...")
	cfg, err := loadCodeLayout()
	if err != nil {
		fmt.Println("  No mainframe.yml found. Skipping.")
		return
	}
	if len(cfg.Refs.Repos) == 0 {
		fmt.Println("  No refs configured. Skipping.")
		return
	}
	dir := cfg.Refs.Dir
	if dir == "" {
		dir = "refs"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cfg.CodeRoot, dir)
	}
	for _, ref := range cfg.Refs.Repos {
		if ref.Name == "" || ref.URL == "" {
			continue
		}
		target := filepath.Join(dir, ref.Name)
		if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
			fmt.Printf("  %s: present\n", ref.Name)
			continue
		}
		args := []string{"clone", "-q"}
		if cfg.Refs.Shallow {
			args = append(args, "--depth", "1")
		}
		args = append(args, ref.URL, target)
		if dryRun {
			fmt.Printf("  [dry-run] clone %s -> %s\n", ref.URL, target)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			fmt.Printf("  %s: %v\n", ref.Name, err)
			continue
		}
		cmd := exec.Command("git", args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Printf("  %s: clone failed: %v\n", ref.Name, err)
		} else {
			fmt.Printf("  %s: cloned\n", ref.Name)
		}
	}
}

// applyWorktrees recreates configured worktrees from their pushed branches.
func applyWorktrees(dryRun bool) {
	fmt.Println("\n[20/20] Syncing configured worktrees...")
	cfg, err := loadCodeLayout()
	if err != nil {
		fmt.Println("  No mainframe.yml found. Skipping.")
		return
	}
	if len(cfg.Worktrees) == 0 {
		fmt.Println("  No worktrees configured. Skipping.")
		return
	}
	base := cfg.Dev.WorktreesDir
	if base == "" {
		base = filepath.Join(cfg.CodeRoot, "worktrees")
	} else {
		base = expandHome(base)
	}
	for _, wt := range cfg.Worktrees {
		if wt.Repo == "" || wt.Name == "" || wt.Branch == "" {
			continue
		}
		canonical := filepath.Join(cfg.CodeRoot, wt.Repo)
		target := filepath.Join(base, wt.Repo, wt.Name)
		if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
			fmt.Printf("  %s/%s: present\n", wt.Repo, wt.Name)
			continue
		}
		if _, err := os.Stat(filepath.Join(canonical, ".git")); err != nil {
			fmt.Printf("  %s: repo not found at %s\n", wt.Repo, canonical)
			continue
		}
		if dryRun {
			fmt.Printf("  [dry-run] worktree %s/%s (%s) -> %s\n", wt.Repo, wt.Name, wt.Branch, target)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			fmt.Printf("  %s/%s: %v\n", wt.Repo, wt.Name, err)
			continue
		}
		// A fresh clone may not have the worktree branch fetched yet.
		remoteRef := exec.Command("git", "-C", canonical, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+wt.Branch)
		if remoteRef.Run() != nil {
			fetch := exec.Command("git", "-C", canonical, "fetch", "-q", "origin", wt.Branch)
			fetch.Stderr = os.Stderr
			if err := fetch.Run(); err != nil {
				fmt.Printf("  %s/%s: fetch %s failed: %v\n", wt.Repo, wt.Name, wt.Branch, err)
				continue
			}
		}
		check := exec.Command("git", "-C", canonical, "show-ref", "--verify", "--quiet", "refs/heads/"+wt.Branch)
		gitArgs := []string{"-C", canonical, "worktree", "add", target}
		localBranch := check.Run() == nil
		if localBranch {
			gitArgs = append(gitArgs, wt.Branch)
		} else {
			gitArgs = append(gitArgs, "-b", wt.Branch, "origin/"+wt.Branch)
		}
		cmd := exec.Command("git", gitArgs...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Printf("  %s/%s: worktree failed: %v\n", wt.Repo, wt.Name, err)
		} else {
			fmt.Printf("  %s/%s: worktree created\n", wt.Repo, wt.Name)
		}
	}
}
