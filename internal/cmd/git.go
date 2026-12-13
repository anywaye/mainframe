package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const (
	sshBlockBegin = "# >>> mainframe git github.com >>>"
	sshBlockEnd   = "# <<< mainframe git github.com <<<"
)

var (
	gitSetupToken  string
	gitSetupDryRun bool
	gitSetupHost   string
	gitSetupUser   string
)

var gitCmd = &cobra.Command{
	Use:   "git",
	Short: "Manage Git and GitHub setup",
}

var gitSetupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set up per-machine GitHub SSH and HTTPS auth",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runGitSetup()
	},
}

func init() {
	gitSetupCmd.Flags().StringVar(&gitSetupToken, "token", "", "GitHub token with admin:public_key scope")
	gitSetupCmd.Flags().BoolVarP(&gitSetupDryRun, "dry-run", "n", false, "Print actions without executing them")
	gitSetupCmd.Flags().StringVar(&gitSetupHost, "host", "", "Hostname label for key filename and title")
	gitSetupCmd.Flags().StringVar(&gitSetupUser, "github-user", "", "GitHub username")
	gitCmd.AddCommand(gitSetupCmd)
	rootCmd.AddCommand(gitCmd)
}

func sanitizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	var b strings.Builder
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "machine"
	}
	return s
}

func mainframeConfigString(field string) string {
	data, err := os.ReadFile("mainframe.yml")
	if err != nil {
		return ""
	}
	var root map[string]any
	if yaml.Unmarshal(data, &root) != nil {
		return ""
	}
	authConfig, ok := root["auth"].(map[string]any)
	if !ok {
		return ""
	}
	value, _ := authConfig[field].(string)
	return value
}

func resolveGitSetupToken() (string, string) {
	if gitSetupToken != "" {
		return gitSetupToken, "--token"
	}
	if env := os.Getenv("GITHUB_TOKEN"); env != "" {
		return env, "GITHUB_TOKEN"
	}
	if name := mainframeConfigString("github_token_secret"); name != "" {
		out, err := exec.Command("mf", "secrets", "get", name).Output()
		if err == nil {
			token := strings.TrimSpace(string(out))
			if token != "" {
				return token, "mainframe.yml auth.github_token_secret"
			}
		}
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if err == nil {
		token := strings.TrimSpace(string(out))
		if token != "" {
			return token, "gh auth token"
		}
	}
	return "", ""
}

func tokenHasPublicKeyScope(token string) bool {
	cmd := exec.Command("gh", "api", "user", "-i")
	cmd.Env = append(os.Environ(), "GH_TOKEN="+token)
	out, err := cmd.Output()
	return err == nil && strings.Contains(string(out), "admin:public_key")
}

func manageSSHConfig(path, keyPath string) error {
	data, _ := os.ReadFile(path)
	text := string(data)
	block := sshBlockBegin + "\nHost github.com\n    User git\n    IdentityFile " + keyPath + "\n    IdentitiesOnly yes\n" + sshBlockEnd + "\n"
	// SSH uses the first obtained value for each parameter, so the managed
	// block must come before any existing Host github.com stanza.
	start := strings.Index(text, sshBlockBegin)
	if start >= 0 {
		endRel := strings.Index(text[start:], sshBlockEnd)
		if endRel >= 0 {
			end := start + endRel + len(sshBlockEnd)
			for end < len(text) && (text[end] == '\n' || text[end] == '\r') {
				end++
			}
			text = text[:start] + text[end:]
		} else {
			text = text[:start]
		}
	}
	text = block + text
	return os.WriteFile(path, []byte(text), 0600)
}

func ensureKnownHosts(path string) error {
	if err := exec.Command("ssh-keygen", "-F", "github.com", "-f", path).Run(); err == nil {
		return nil
	}
	out, err := exec.Command("ssh-keyscan", "-H", "github.com").Output()
	if err != nil {
		return fmt.Errorf("ssh-keyscan github.com: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(out)
	return err
}

func ensureGitHubKey(pubPath, token, title string) error {
	pub, err := os.ReadFile(pubPath)
	if err != nil {
		return fmt.Errorf("read public key: %w", err)
	}
	fields := strings.Fields(string(pub))
	if len(fields) < 2 {
		return fmt.Errorf("invalid public key file %s", pubPath)
	}
	keyID := fields[1]
	env := append(os.Environ(), "GH_TOKEN="+token)
	listCmd := exec.Command("gh", "ssh-key", "list")
	listCmd.Env = env
	list, err := listCmd.Output()
	if err != nil {
		return fmt.Errorf("gh ssh-key list: %w", err)
	}
	if strings.Contains(string(list), keyID) {
		fmt.Println("GitHub public key already registered")
		return nil
	}
	addCmd := exec.Command("gh", "ssh-key", "add", pubPath, "--title", title)
	addCmd.Env = env
	addCmd.Stdout = os.Stdout
	addCmd.Stderr = os.Stderr
	return addCmd.Run()
}

func sshVerificationOK(output, githubUser string) bool {
	return strings.Contains(output, "Hi "+githubUser+"!")
}

func verifyGitSetup(githubUser string) error {
	// GitHub returns exit status 1 for a successful -T probe (no shell access),
	// so the greeting in the output is the authoritative success signal.
	out, _ := exec.Command("ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "git@github.com").CombinedOutput()
	if !sshVerificationOK(string(out), githubUser) {
		return fmt.Errorf("GitHub SSH verification failed: %s", strings.TrimSpace(string(out)))
	}
	fmt.Println("GitHub SSH: OK")
	cred := exec.Command("git", "credential", "fill")
	cred.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	cred.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var buf bytes.Buffer
	cred.Stdout = &buf
	cred.Stderr = &buf
	if err := cred.Run(); err != nil || !strings.Contains(buf.String(), "username=") {
		return fmt.Errorf("HTTPS credential helper verification failed")
	}
	fmt.Println("HTTPS credential helper: OK")
	helper, _ := exec.Command("git", "config", "--get-urlmatch", "credential.helper", "https://github.com/").Output()
	fmt.Printf("HTTPS helper: %s\n", strings.TrimSpace(string(helper)))
	return nil
}

func runGitSetup() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return fmt.Errorf("gh not found on PATH; install gh first")
	}
	hostLabel := gitSetupHost
	if hostLabel == "" {
		hostLabel, _ = os.Hostname()
	}
	githubUser := gitSetupUser
	if githubUser == "" {
		githubUser = mainframeConfigString("github_user")
	}
	if githubUser == "" {
		out, _ := exec.Command("gh", "api", "user", "--jq", ".login").Output()
		githubUser = strings.TrimSpace(string(out))
	}
	if githubUser == "" {
		return fmt.Errorf("could not determine GitHub user; pass --github-user")
	}
	sshDir := filepath.Join(home, ".ssh")
	keyPath := filepath.Join(sshDir, "id_ed25519_"+sanitizeHost(hostLabel))
	pubPath := keyPath + ".pub"
	title := hostLabel + " (" + runtime.GOOS + ")"
	if gitSetupDryRun {
		fmt.Println("[dry-run] token scope check and upload skipped")
		fmt.Printf("[dry-run] ssh-keygen -t ed25519 -f %s -C %s@%s -N ''\n", keyPath, githubUser, hostLabel)
		fmt.Printf("[dry-run] derive %s\n", pubPath)
		fmt.Printf("[dry-run] manage Host github.com block in %s with IdentityFile %s\n", filepath.Join(sshDir, "config"), keyPath)
		fmt.Println("[dry-run] ssh-keyscan -H github.com >> ~/.ssh/known_hosts")
		fmt.Printf("[dry-run] gh ssh-key add %s --title %q (if not registered)\n", pubPath, title)
		fmt.Println("[dry-run] ssh -T git@github.com; masked git credential fill")
		return nil
	}

	token, source := resolveGitSetupToken()
	if token == "" {
		return fmt.Errorf("no GitHub token found; pass --token or set GITHUB_TOKEN")
	}
	fmt.Printf("GitHub token source: %s\n", source)
	if !tokenHasPublicKeyScope(token) {
		return fmt.Errorf("token lacks admin:public_key scope. Run: gh auth refresh -h github.com -s admin:public_key")
	}

	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return err
	}
	if _, err := os.Stat(keyPath); os.IsNotExist(err) {
		cmd := exec.Command("ssh-keygen", "-t", "ed25519", "-f", keyPath, "-C", githubUser+"@"+hostLabel, "-N", "")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("ssh-keygen: %w", err)
		}
		if err := os.Chmod(keyPath, 0600); err != nil {
			return err
		}
		fmt.Printf("Generated %s\n", keyPath)
	} else {
		fmt.Printf("Using existing key: %s\n", keyPath)
	}
	if _, err := os.Stat(pubPath); os.IsNotExist(err) {
		out, err := exec.Command("ssh-keygen", "-y", "-f", keyPath).Output()
		if err != nil {
			return fmt.Errorf("derive public key: %w", err)
		}
		if err := os.WriteFile(pubPath, append(bytes.TrimSpace(out), '\n'), 0644); err != nil {
			return err
		}
		fmt.Printf("Derived %s\n", pubPath)
	}

	configPath := filepath.Join(sshDir, "config")
	target := configPath
	if info, err := os.Lstat(configPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target = filepath.Join(sshDir, "config.mainframe")
		data, _ := os.ReadFile(configPath)
		if !strings.Contains(string(data), "Include config.mainframe") {
			fmt.Printf("WARNING: %s is a symlink into dotfiles; writing managed block to %s instead\n", configPath, target)
			fmt.Printf("Add 'Include config.mainframe' to %s to use the per-machine key.\n", configPath)
		}
	}
	if err := manageSSHConfig(target, keyPath); err != nil {
		return err
	}
	fmt.Printf("Updated %s\n", target)
	if err := ensureKnownHosts(filepath.Join(sshDir, "known_hosts")); err != nil {
		return err
	}
	fmt.Printf("Ensured github.com in %s\n", filepath.Join(sshDir, "known_hosts"))
	if err := ensureGitHubKey(pubPath, token, title); err != nil {
		return err
	}
	if err := verifyGitSetup(githubUser); err != nil {
		return err
	}
	fmt.Printf("Setup complete for %s as %s\n", hostLabel, githubUser)
	return nil
}
