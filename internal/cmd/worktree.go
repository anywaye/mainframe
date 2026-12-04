package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// configuredWorktreesDir reads worktrees_dir from mainframe.yml. A value under
// dev: wins over the top-level one; ~ is expanded per machine.
func configuredWorktreesDir() string {
	configDir := resolveConfigDir()
	data, err := os.ReadFile(filepath.Join(configDir, "mainframe.yml"))
	if err == nil {
		var cfg struct {
			WorktreesDir string `yaml:"worktrees_dir"`
			Dev          struct {
				WorktreesDir string `yaml:"worktrees_dir"`
			} `yaml:"dev"`
		}
		if yaml.Unmarshal(data, &cfg) == nil {
			if cfg.Dev.WorktreesDir != "" {
				return expandHome(cfg.Dev.WorktreesDir)
			}
			if cfg.WorktreesDir != "" {
				return expandHome(cfg.WorktreesDir)
			}
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "code", "worktrees")
}

var worktreeCmd = &cobra.Command{
	Use:   "worktree",
	Short: "Create worktrees in the configured directory",
}

var worktreeDirCmd = &cobra.Command{
	Use:   "dir",
	Short: "Print the configured worktrees directory",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println(configuredWorktreesDir())
		return nil
	},
}

var worktreeAddCmd = &cobra.Command{
	Use:   "add <repo> <branch>",
	Short: "Add a worktree for <repo> on <branch> in the configured directory",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		repo, err := filepath.Abs(expandHome(args[0]))
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
			return fmt.Errorf("%s is not a git repo", repo)
		}
		branch := args[1]
		dir := configuredWorktreesDir()
		target := filepath.Join(dir, filepath.Base(repo)+"-"+branch)
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("worktree already exists: %s", target)
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}

		check := exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
		branchExists := check.Run() == nil
		gitArgs := []string{"-C", repo, "worktree", "add", target}
		if branchExists {
			gitArgs = append(gitArgs, branch)
		} else {
			gitArgs = append(gitArgs, "-b", branch)
		}
		gitCmd := exec.Command("git", gitArgs...)
		gitCmd.Stdout = os.Stdout
		gitCmd.Stderr = os.Stderr
		if err := gitCmd.Run(); err != nil {
			return err
		}
		fmt.Printf("Worktree: %s\n", target)
		return nil
	},
}

func init() {
	worktreeCmd.AddCommand(worktreeAddCmd)
	worktreeCmd.AddCommand(worktreeDirCmd)
	rootCmd.AddCommand(worktreeCmd)
}
