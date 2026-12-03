package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

var (
	skillsAddGroup          string
	skillsAddName           string
	skillsRemoveGroup       string
	skillsRemoveDryRun      bool
	skillsRemoveYes         bool
	skillsRemoveKeepInstall bool
	skillsRemoveForce       bool
	skillsRemoveCommit      bool
)

var skillsCmd = &cobra.Command{
	Use:   "skills",
	Short: "Manage AI agent skills",
	Long:  "List, add, remove and sync agent skills declared in the Mainframe config repo.",
}

func init() {
	skillsCmd.AddCommand(skillsListCmd())
	skillsCmd.AddCommand(skillsAddCmd())
	skillsCmd.AddCommand(skillsRemoveCmd())
	skillsCmd.AddCommand(skillsSyncCmd())
	rootCmd.AddCommand(skillsCmd)
}

func sortedPaths(paths map[string]string) []string {
	keys := make([]string, 0, len(paths))
	for key := range paths {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func printTargets(label string, targets []skillTarget) {
	if len(targets) == 0 {
		return
	}
	fmt.Printf("  %s:\n", label)
	for _, target := range targets {
		fmt.Printf("    %s\n", target.Abs)
	}
}

func skillsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured and installed skills",
		RunE: func(cmd *cobra.Command, args []string) error {
			configDir, err := skillsConfigDir()
			if err != nil {
				return err
			}
			home, err := os.UserHomeDir()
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
			manifest, err := loadManagedManifest(home)
			if err != nil {
				return err
			}
			managed := make(map[string]bool, len(manifest.Paths))
			for _, path := range manifest.Paths {
				managed[path] = true
			}

			fmt.Println("Configured:")
			for _, rel := range sortedPaths(configPaths) {
				marker := "untracked"
				if managed[rel] {
					marker = "managed"
				}
				fmt.Printf("  %s [%s]\n", rel, marker)
			}
			fmt.Println("Installed:")
			for _, rel := range sortedPaths(installedPaths) {
				marker := "local-only"
				if managed[rel] {
					marker = "managed"
				}
				if _, ok := configPaths[rel]; !ok && managed[rel] {
					marker = "stale"
				}
				fmt.Printf("  %s [%s]\n", rel, marker)
			}
			return nil
		},
	}
}

func skillsAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <path>",
		Short: "Copy a skill directory into the config repo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			configDir, err := skillsConfigDir()
			if err != nil {
				return err
			}
			name := skillsAddName
			if name == "" {
				name = filepath.Base(args[0])
			}
			if err := addSkillToConfig(configDir, args[0], skillsAddGroup, name); err != nil {
				return err
			}
			fmt.Printf("  Added %s/%s (staged in git)\n", skillsAddGroup, name)
			return nil
		},
	}
	cmd.Flags().StringVar(&skillsAddGroup, "group", "common", "Group directory in skills/")
	cmd.Flags().StringVar(&skillsAddName, "name", "", "Skill name (default: source directory name)")
	return cmd
}

func skillsRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <name...>",
		Short: "Remove skills from config and managed installs",
		Long:  "Removes the config copy and managed installations of each named skill. Unmanaged same-name installs are left alone unless --force is given.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			configDir, err := skillsConfigDir()
			if err != nil {
				return err
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			plan, err := buildRemovalPlan(configDir, home, args, skillsRemoveGroup, skillsRemoveForce, skillsRemoveKeepInstall)
			if err != nil {
				return err
			}
			if len(plan.Config) == 0 && len(plan.Install) == 0 {
				return fmt.Errorf("no skills named %s found in config or managed installs", strings.Join(args, ", "))
			}
			fmt.Println("Removal plan:")
			printTargets("config", plan.Config)
			printTargets("installed", plan.Install)
			printTargets("left in place", plan.Unmanaged)
			if skillsRemoveDryRun {
				fmt.Println("  [dry-run] No changes made.")
				return nil
			}
			if !skillsRemoveYes {
				info, statErr := os.Stdin.Stat()
				if statErr != nil || info.Mode()&os.ModeCharDevice == 0 {
					return fmt.Errorf("remove requires --yes in non-interactive sessions")
				}
				fmt.Print("Remove these skills? [y/N] ")
				answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				answer = strings.ToLower(strings.TrimSpace(answer))
				if answer != "y" && answer != "yes" {
					fmt.Println("  Aborted.")
					return nil
				}
			}
			if err := executeRemoval(configDir, home, plan, skillsRemoveCommit); err != nil {
				return err
			}
			fmt.Println("  Skills removed.")
			return nil
		},
	}
	cmd.Flags().StringVar(&skillsRemoveGroup, "group", "", "Restrict to one group (default: all)")
	cmd.Flags().BoolVar(&skillsRemoveDryRun, "dry-run", false, "Show the plan without changing anything")
	cmd.Flags().BoolVar(&skillsRemoveYes, "yes", false, "Skip confirmation")
	cmd.Flags().BoolVar(&skillsRemoveKeepInstall, "keep-installed", false, "Remove only from config; leave existing installs in place")
	cmd.Flags().BoolVar(&skillsRemoveForce, "force", false, "Also remove unmanaged same-name installs")
	cmd.Flags().BoolVar(&skillsRemoveCommit, "commit", false, "Commit the config deletion locally")
	return cmd
}

func skillsSyncCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Sync skills from config and prune stale managed skills",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := skillsConfigDir(); err != nil {
				return err
			}
			applySkills(false)
			return nil
		},
	}
}
