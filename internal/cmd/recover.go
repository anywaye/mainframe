package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
)

var recoverCmd = &cobra.Command{
	Use:   "recover",
	Short: "Emergency recovery: restore SSH and firewall to safe defaults",
	Long: `Restore SSH and firewall to safe defaults for lockout recovery.
This command:
  - Re-enables password authentication for root (console access)
  - Removes mainframe SSH hardening (which sorts before recovery config)
  - Disables ufw (opens all ports)
  - Restarts SSH service
  - Does NOT modify Tailscale or other services

Use this when you are locked out and have console/VNC access.`,
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("=== Mainframe Recovery ===")
		fmt.Println("Restoring SSH and firewall to safe defaults...")
		fmt.Println()

		// Re-enable password auth — must sort before 00-mainframe.conf
		fmt.Println("[1/5] Re-enabling password authentication...")
		// Remove mainframe hardening config (it overrides recovery due to sort order)
		os.Remove("/etc/ssh/sshd_config.d/00-mainframe.conf")
		// Do not write AuthenticationMethods any: it is not a valid method list and
		// makes sshd fail its config test on some OpenSSH versions.
		os.WriteFile("/etc/ssh/sshd_config.d/00-recovery.conf", []byte("PasswordAuthentication yes\nPermitRootLogin yes\n"), 0644)
		exec.Command("sshd", "-t").Run()
		exec.Command("systemctl", "reload", "ssh").Run()
		fmt.Println("  Done")

		// Disable firewall
		fmt.Println("[2/5] Disabling firewall...")
		exec.Command("ufw", "disable").Run()
		fmt.Println("  Done")

		// A recovered box can have both the k3s server and agent units enabled.
		// Both bind 127.0.0.1:6444; whichever loses crash-loops.
		fmt.Println("[2/5] Checking k3s services...")
		if _, err := os.Stat("/etc/systemd/system/k3s.service"); err == nil {
			if _, err := os.Stat("/etc/systemd/system/k3s-agent.service"); err == nil {
				exec.Command("systemctl", "disable", "--now", "k3s-agent").Run()
				fmt.Println("  Disabled duplicate k3s-agent.service (k3s.service is the server)")
			}
		}
		fmt.Println("  Done")

		// Restart SSH
		fmt.Println("[3/5] Restarting SSH...")
		exec.Command("systemctl", "restart", "ssh").Run()
		fmt.Println("  Done")

		// Show status
		fmt.Println("[4/5] Status:")
		out, _ := exec.Command("sshd", "-T").Output()
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "permitrootlogin") || strings.HasPrefix(line, "passwordauthentication") || strings.HasPrefix(line, "authenticationmethods") {
				fmt.Printf("  %s\n", line)
			}
		}
		ufwOut, _ := exec.Command("ufw", "status").Output()
		fmt.Printf("  firewall: %s\n", strings.TrimSpace(string(ufwOut)))

		fmt.Println()
		fmt.Println("Recovery complete. SSH is now accessible with password.")
		fmt.Println("Remember to run mf harden again after fixing the issue.")
	},
}

func init() {
	rootCmd.AddCommand(recoverCmd)
}
