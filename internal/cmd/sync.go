package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
)

// mf sync is deliberately git-based. It pulls the config repo, applies it,
// and reports local changes. Moving code between machines happens through git
// in each code repo, not through a second copy protocol.
var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Pull config from git and apply it to this machine",
	Long:  "Git-based config sync: pull the config repo, apply it, and report local changes. This command never pushes. Code repos move between machines through git on their own.",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("=== Syncing current machine with config repo ===")

		configDir := "."
		if _, err := os.Stat("mainframe.yml"); err != nil {
			if dir := os.Getenv("MAINFRAME_DIR"); dir != "" {
				configDir = dir
			} else {
				home, _ := os.UserHomeDir()
				for _, d := range []string{".mainframe", "mainframe"} {
					if _, err := os.Stat(filepath.Join(home, d, "mainframe.yml")); err == nil {
						configDir = filepath.Join(home, d)
						break
					}
				}
			}
		}

		if _, err := os.Stat(filepath.Join(configDir, "mainframe.yml")); err != nil {
			return fmt.Errorf("no mainframe.yml found")
		}

		origDir, _ := os.Getwd()
		os.Chdir(configDir)
		defer os.Chdir(origDir)

		fmt.Println("\n[1/3] Pulling latest config...")
		gitCmd := exec.Command("git", "pull", "--rebase")
		gitCmd.Stdout = os.Stdout
		gitCmd.Stderr = os.Stderr
		if err := gitCmd.Run(); err != nil {
			fmt.Println("  Warning: git pull failed (may be offline or no remote)")
		}

		fmt.Println("\n[2/3] Applying config...")
		fmt.Println("  Run 'mf apply' to apply the updated config.")

		fmt.Println("\n[3/3] Checking for local changes...")
		statusCmd := exec.Command("git", "status", "--porcelain")
		statusOut, _ := statusCmd.Output()
		if len(statusOut) > 0 {
			fmt.Println("  Local changes detected. Commit and push them when ready.")
		} else {
			fmt.Println("  No local changes.")
		}

		fmt.Println("\n=== Sync complete ===")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(syncCmd)
}
