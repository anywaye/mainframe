package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// applyOSSettings applies OS-specific settings from os.sh or os/ directory.
func applyOSSettings(dryRun bool, osFamily string) {
	fmt.Println("\n[12/18] Applying OS-specific settings...")
	osScript := ""
	if _, err := os.Stat("os.sh"); err == nil {
		osScript = "os.sh"
	} else if _, err := os.Stat("os"); err == nil {
		for _, name := range []string{osFamily + ".sh", "darwin.sh", "linux.sh"} {
			if _, err := os.Stat(filepath.Join("os", name)); err == nil {
				osScript = filepath.Join("os", name)
				break
			}
		}
	}
	if osScript != "" {
		if dryRun {
			fmt.Printf("  [dry-run] Would source %s\n", osScript)
		} else {
			runShellStep("os settings", fmt.Sprintf("source %s", osScript))
		}
	} else {
		fmt.Println("  No OS-specific settings found. Skipping.")
	}
}

// applyMacOSDefaults applies macOS-specific defaults.
func applyMacOSDefaults(dryRun bool, osFamily string) {
	if osFamily != "darwin" {
		return
	}
	fmt.Println("\n[13/18] Applying macOS defaults...")
	if _, err := os.Stat("macos/defaults.sh"); err == nil {
		if dryRun {
			fmt.Println("  [dry-run] Would apply macos/defaults.sh")
		} else {
			runShellStep("macos defaults", `source macos/defaults.sh`)
		}
	} else {
		fmt.Println("  No macos/defaults.sh found. Skipping.")
	}
}

type agentRegistry struct {
	Agents map[string]struct {
		Config      string            `json:"config"`
		Binary      string            `json:"binary"`
		Enabled     bool              `json:"enabled"`
		Install     map[string]string `json:"install"`
		Apply       []string          `json:"apply"`
		Verify      string            `json:"verify"`
		Description string            `json:"description"`
	} `json:"agents"`
}

func runAgentShell(label, command, dir string) error {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	fmt.Printf("    %s\n", label)
	return cmd.Run()
}

// applyAgentConfigs installs and configures declared agents, treating them as
// dependencies. Registry entries may declare install, apply and verify commands;
// entries without apply/verify keep the old config_sync reporting behaviour.
func applyAgentConfigs(dryRun bool) {
	fmt.Println("\n[14/18] Syncing agent configs...")
	data, err := os.ReadFile("agents/registry.json")
	if err != nil {
		fmt.Println("  No agents/registry.json found. Skipping.")
		return
	}
	var registry agentRegistry
	if err := json.Unmarshal(data, &registry); err != nil {
		fmt.Printf("  Invalid agents/registry.json: %v\n", err)
		return
	}
	osFamily := "linux"
	if out, _ := exec.Command("uname").Output(); string(out) == "Darwin\n" {
		osFamily = "darwin"
	}
	configDir, _ := os.Getwd()

	for name, agent := range registry.Agents {
		if !agent.Enabled {
			continue
		}
		binary := agent.Binary
		if binary == "" {
			binary = name
		}
		fmt.Printf("  Agent: %s\n", name)
		if _, err := exec.LookPath(binary); err != nil {
			command := agent.Install[osFamily]
			if command == "" {
				command = agent.Install["default"]
			}
			if command == "" {
				fmt.Printf("    %s not installed; no install command for %s\n", binary, osFamily)
				continue
			}
			if dryRun {
				fmt.Printf("    [dry-run] install: %s\n", command)
				continue
			}
			if err := runAgentShell("Installing "+binary, command, configDir); err != nil {
				fmt.Printf("    install failed: %v\n", err)
				continue
			}
		} else {
			fmt.Printf("    %s: installed\n", binary)
		}
		if len(agent.Apply) == 0 && agent.Verify == "" {
			if agent.Config != "" {
				if cfg, err := os.ReadFile(agent.Config); err == nil {
					var m map[string]interface{}
					if json.Unmarshal(cfg, &m) == nil {
						if syncMap, ok := m["config_sync"].(map[string]interface{}); ok {
							for key := range syncMap {
								fmt.Printf("    config_sync: %s\n", key)
							}
						}
					}
				}
			}
			continue
		}
		for _, command := range agent.Apply {
			if dryRun {
				fmt.Printf("    [dry-run] apply: %s\n", command)
				continue
			}
			if err := runAgentShell("Applying "+name, command, configDir); err != nil {
				fmt.Printf("    apply failed: %v\n", err)
			}
		}
		if agent.Verify != "" {
			if dryRun {
				fmt.Printf("    [dry-run] verify: %s\n", agent.Verify)
				continue
			}
			if err := runAgentShell("Verifying "+name, agent.Verify, configDir); err != nil {
				fmt.Printf("    verify failed: %v\n", err)
			}
		}
	}
}

// applyTailscale checks Tailscale connectivity and re-authenticates if needed.
func applyTailscale(dryRun bool) {
	fmt.Println("\n[1b/18] Checking Tailscale connectivity...")
	if _, err := exec.LookPath("tailscale"); err != nil {
		fmt.Println("  Tailscale not installed. Skipping.")
		return
	}
	if dryRun {
		fmt.Println("  [dry-run] Would check Tailscale connectivity")
		return
	}
	runShellStep("tailscale check", `
		if tailscale status >/dev/null 2>&1; then
			echo "  Tailscale: connected"
			ip=$(tailscale ip -4 2>/dev/null)
			echo "  Tailscale IP: $ip"
		else
			echo "  Tailscale: NOT connected. Attempting re-authentication..."
			AUTHKEY=""
			if [ -f /var/lib/mainframe/tailscale-authkey ]; then
				AUTHKEY=$(cat /var/lib/mainframe/tailscale-authkey)
			fi
			if [ -n "$AUTHKEY" ]; then
				tailscale up --authkey="$AUTHKEY" 2>&1 | tail -2
				sleep 3
				if tailscale status >/dev/null 2>&1; then
					echo "  Tailscale: reconnected successfully"
				else
					echo "  WARNING: Tailscale still not connected. Check authkey."
				fi
			else
				echo "  No authkey found. Run: tailscale up --authkey=<your-key>"
			fi
		fi
	`)
}
