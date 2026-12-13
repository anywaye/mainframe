package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type authFileConfig struct {
	Auth struct {
		GitHubUser        string   `yaml:"github_user"`
		SSHKeySecret      string   `yaml:"ssh_key_secret"`
		GitHubTokenSecret string   `yaml:"github_token_secret"`
		KnownHosts        []string `yaml:"known_hosts"`
		Git               struct {
			Name  string `yaml:"name"`
			Email string `yaml:"email"`
		} `yaml:"git"`
	} `yaml:"auth"`
}

func secretValue(name string) []byte {
	if name == "" {
		return nil
	}
	out, err := exec.Command("mf", "secrets", "get", name).Output()
	if err != nil {
		return nil
	}
	return bytes.TrimRight(out, "\r\n")
}

func perMachineSSHKeyExists(home string) bool {
	matches, err := filepath.Glob(filepath.Join(home, ".ssh", "id_ed25519_*"))
	return err == nil && len(matches) > 0
}

func verifyGitCredentialHelper() bool {
	cmd := exec.Command("git", "credential", "fill")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return false
	}
	return strings.Contains(out.String(), "username=") && strings.Contains(out.String(), "password=")
}

// applyAuth makes GitHub/SSH/git authentication a machine dependency, like any
// other tool. Secret values come from mf secrets (and Infisical); only names
// live in mainframe.yml.
func applyAuth(dryRun bool) {
	fmt.Println("\n[8d/18] Configuring git, SSH and GitHub CLI authentication...")
	data, err := os.ReadFile("mainframe.yml")
	if err != nil {
		fmt.Println("  No mainframe.yml found. Skipping.")
		return
	}
	var cfg authFileConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		fmt.Printf("  Invalid mainframe.yml: %v\n", err)
		return
	}
	if cfg.Auth.GitHubUser == "" && cfg.Auth.SSHKeySecret == "" && cfg.Auth.Git.Name == "" {
		fmt.Println("  No auth: section configured. Skipping.")
		return
	}
	home, _ := os.UserHomeDir()
	sshDir := filepath.Join(home, ".ssh")
	knownHosts := filepath.Join(sshDir, "known_hosts")

	if dryRun {
		fmt.Println("  [dry-run] would configure SSH key, known_hosts, git identity and gh auth")
	} else {
		if err := os.MkdirAll(sshDir, 0700); err != nil {
			fmt.Printf("  ssh dir: %v\n", err)
		}
		// Repair a symlink whose target is gone (common after config repo moves).
		if info, err := os.Lstat(knownHosts); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if _, err := os.Stat(knownHosts); err != nil {
				os.Remove(knownHosts)
				fmt.Println("  Removed dangling known_hosts symlink")
			}
		}
		if cfg.Auth.SSHKeySecret != "" && !perMachineSSHKeyExists(home) {
			keyPath := filepath.Join(sshDir, "id_ed25519")
			if _, err := os.Stat(keyPath); os.IsNotExist(err) {
				if value := secretValue(cfg.Auth.SSHKeySecret); len(value) > 0 {
					if err := os.WriteFile(keyPath, append(value, '\n'), 0600); err == nil {
						fmt.Printf("  Wrote ~/.ssh/id_ed25519 from %s (0600)\n", cfg.Auth.SSHKeySecret)
					}
				} else {
					fmt.Printf("  No value for %s\n", cfg.Auth.SSHKeySecret)
				}
			} else {
				fmt.Println("  ~/.ssh/id_ed25519 already exists")
			}
		} else if cfg.Auth.SSHKeySecret != "" {
			fmt.Println("  per-machine SSH key present; shared secret key left untouched")
		}
		if len(cfg.Auth.KnownHosts) > 0 {
			f, err := os.OpenFile(knownHosts, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
			if err == nil {
				for _, host := range cfg.Auth.KnownHosts {
					check := exec.Command("ssh-keygen", "-F", host, "-f", knownHosts)
					if check.Run() == nil {
						continue
					}
					out, err := exec.Command("ssh-keyscan", "-H", host).Output()
					if err == nil && len(out) > 0 {
						f.Write(out)
						fmt.Printf("  Added %s to known_hosts\n", host)
					}
				}
				f.Close()
			} else {
				fmt.Printf("  known_hosts: %v\n", err)
			}
		}
		if cfg.Auth.Git.Name != "" {
			exec.Command("git", "config", "--global", "user.name", cfg.Auth.Git.Name).Run()
			fmt.Printf("  git user.name: %s\n", cfg.Auth.Git.Name)
		}
		if cfg.Auth.Git.Email != "" {
			exec.Command("git", "config", "--global", "user.email", cfg.Auth.Git.Email).Run()
			fmt.Printf("  git user.email: %s\n", cfg.Auth.Git.Email)
		}
		if cfg.Auth.GitHubTokenSecret != "" {
			token := secretValue(cfg.Auth.GitHubTokenSecret)
			if len(token) > 0 {
				cmd := exec.Command("gh", "auth", "login", "--with-token")
				cmd.Stdin = bytes.NewReader(token)
				cmd.Stderr = os.Stderr
				if err := cmd.Run(); err != nil {
					fmt.Printf("  gh auth login: %v\n", err)
				} else {
					fmt.Println("  gh authenticated; portable git helper comes from shared dotfiles config")
				}
			} else {
				fmt.Printf("  No value for %s; gh needs interactive login\n", cfg.Auth.GitHubTokenSecret)
			}
		}
	}

	if !dryRun {
		authCmd := exec.Command("ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "git@github.com")
		out, _ := authCmd.CombinedOutput()
		fmt.Printf("  GitHub SSH: %s\n", bytes.TrimSpace(out))
		if _, err := exec.LookPath("gh"); err == nil {
			status, _ := exec.Command("gh", "auth", "status").CombinedOutput()
			fmt.Printf("  gh: %s\n", bytes.TrimSpace(status))
		}
		if verifyGitCredentialHelper() {
			fmt.Println("  git HTTPS helper: OK")
		} else {
			fmt.Println("  git HTTPS helper: FAIL (check portable helper in git/gitconfig)")
		}
	}
}
