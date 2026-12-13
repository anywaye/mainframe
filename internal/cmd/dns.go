package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// DNSInterface is one resolver configuration. No values are built into the
// framework; every server, domain and interface name comes from dns.yml.
type DNSInterface struct {
	OS           string   `yaml:"os,omitempty"` // linux or darwin; empty means both
	Servers      []string `yaml:"servers,omitempty"`
	Domains      []string `yaml:"domains,omitempty"`
	DefaultRoute *bool    `yaml:"default_route,omitempty"`
}

// DNSConfig is read from dns.yml (or dns.yaml) in the config repo.
type DNSConfig struct {
	Interfaces map[string]DNSInterface `yaml:"interfaces,omitempty"`
}

func loadDNSConfig(configDir string) (DNSConfig, error) {
	var cfg DNSConfig
	for _, name := range []string{"dns.yml", "dns.yaml"} {
		path := filepath.Join(configDir, name)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return cfg, err
		}
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("parse %s: %w", path, err)
		}
		return cfg, nil
	}
	return cfg, nil
}

// dnsCommands renders the OS commands for one interface. sudo is used because
// resolver and network settings are machine-level.
func dnsCommands(iface string, entry DNSInterface, darwin bool) ([]string, error) {
	if len(entry.Servers) == 0 {
		return nil, fmt.Errorf("interface %s: no servers", iface)
	}
	for _, server := range entry.Servers {
		if server == "" || strings.ContainsAny(server, " \t\n'\"") {
			return nil, fmt.Errorf("interface %s: invalid server %q", iface, server)
		}
	}
	for _, domain := range entry.Domains {
		if domain == "" || strings.ContainsAny(domain, " \t\n'\"") {
			return nil, fmt.Errorf("interface %s: invalid domain %q", iface, domain)
		}
	}
	servers := strings.Join(entry.Servers, " ")
	if darwin {
		return []string{fmt.Sprintf("sudo networksetup -setdnsservers %s %s", iface, servers)}, nil
	}
	commands := []string{fmt.Sprintf("sudo resolvectl dns %s %s", iface, servers)}
	if len(entry.Domains) > 0 {
		commands = append(commands, fmt.Sprintf("sudo resolvectl domain %s %s", iface, strings.Join(entry.Domains, " ")))
	}
	if entry.DefaultRoute != nil {
		value := "false"
		if *entry.DefaultRoute {
			value = "true"
		}
		commands = append(commands, fmt.Sprintf("sudo resolvectl default-route %s %s", iface, value))
	}
	return commands, nil
}

// dnsBootUnit builds a unit that re-applies these settings after every boot.
func dnsBootUnit(commands []string) string {
	quoted := strings.ReplaceAll(strings.Join(commands, " && "), "'", "'\\''")
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=Mainframe DNS settings\nAfter=network.target\n\n[Service]\n")
	b.WriteString("Type=oneshot\nRemainAfterExit=yes\n")
	fmt.Fprintf(&b, "ExecStart=/bin/bash -lc '%s'\n", quoted)
	b.WriteString("\n[Install]\nWantedBy=multi-user.target\n")
	return b.String()
}

func shellCommand(command string) error {
	cmd := exec.Command("bash", "-lc", command)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s: %w", command, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// applyDNS is the mf apply step. It applies now and installs a boot unit on
// Linux so resolver settings survive a reboot.
func applyDNS(dry bool) {
	configDir := resolveConfigDir()
	cfg, err := loadDNSConfig(configDir)
	if err != nil {
		fmt.Printf("  Warning: dns config: %v\n", err)
		return
	}
	if len(cfg.Interfaces) == 0 {
		fmt.Println("  No dns.yml interfaces. Skipping.")
		return
	}
	darwin := detectOSFamily("") == "darwin"
	names := make([]string, 0, len(cfg.Interfaces))
	for name := range cfg.Interfaces {
		names = append(names, name)
	}
	sort.Strings(names)

	var all [][]string
	for _, iface := range names {
		entry := cfg.Interfaces[iface]
		if entry.OS != "" && entry.OS != "linux" && entry.OS != "darwin" {
			fmt.Printf("  Warning: dns interface %s: invalid os %q\n", iface, entry.OS)
			continue
		}
		if entry.OS != "" && (entry.OS == "darwin") != darwin {
			continue
		}
		commands, err := dnsCommands(iface, entry, darwin)
		if err != nil {
			fmt.Printf("  Warning: %v\n", err)
			continue
		}
		all = append(all, commands)
		for _, command := range commands {
			if dry {
				fmt.Printf("  would run %s\n", command)
				continue
			}
			if err := shellCommand(command); err != nil {
				fmt.Printf("  Warning: %v\n", err)
			}
		}
	}

	if len(all) == 0 || darwin {
		return
	}
	unit := dnsBootUnit(commandsFlat(all))
	path := "/etc/systemd/system/mainframe-dns.service"
	if dry {
		fmt.Printf("  would write %s\n  would enable mainframe-dns.service\n", path)
		return
	}
	tmp, err := os.CreateTemp("", "mainframe-dns-*")
	if err != nil {
		fmt.Printf("  Warning: temp unit: %v\n", err)
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(unit); err != nil {
		fmt.Printf("  Warning: write temp unit: %v\n", err)
		return
	}
	tmp.Close()
	for _, args := range [][]string{
		{"cp", tmp.Name(), path},
		{"chmod", "0644", path},
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "--now", "mainframe-dns.service"},
	} {
		out, err := exec.Command("sudo", args...).CombinedOutput()
		if err != nil {
			fmt.Printf("  Warning: sudo %s: %s: %v\n", args[0], strings.TrimSpace(string(out)), err)
			return
		}
	}
	fmt.Printf("  installed %s (enabled at boot)\n", path)
}

func commandsFlat(groups [][]string) []string {
	var out []string
	for _, group := range groups {
		out = append(out, group...)
	}
	return out
}

var dnsCmd = &cobra.Command{
	Use:   "dns",
	Short: "Inspect DNS settings declared in the config repo",
}

func init() {
	dnsCmd.AddCommand(dnsStatusCmd())
	dnsCmd.AddCommand(dnsApplyCmd())
	rootCmd.AddCommand(dnsCmd)
}

func dnsStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show current resolver settings for configured interfaces",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadDNSConfig(resolveConfigDir())
			if err != nil {
				return err
			}
			if len(cfg.Interfaces) == 0 {
				fmt.Println("No dns.yml interfaces configured.")
				return nil
			}
			names := make([]string, 0, len(cfg.Interfaces))
			for name := range cfg.Interfaces {
				names = append(names, name)
			}
			sort.Strings(names)
			darwin := detectOSFamily("") == "darwin"
			for _, iface := range names {
				entry := cfg.Interfaces[iface]
				if entry.OS != "" && (entry.OS == "darwin") != darwin {
					continue
				}
				var out []byte
				var err error
				if darwin {
					out, err = exec.Command("networksetup", "-getdnsservers", iface).Output()
				} else {
					out, err = exec.Command("resolvectl", "status", iface).Output()
				}
				if err != nil {
					fmt.Printf("%-12s unavailable: %v\n", iface, err)
					continue
				}
				fmt.Printf("%-12s %s", iface, strings.TrimSpace(string(out)))
				fmt.Println()
			}
			return nil
		},
	}
}

func dnsApplyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Apply dns.yml now and install the boot unit",
		RunE: func(cmd *cobra.Command, args []string) error {
			dry, _ := cmd.Flags().GetBool("dry-run")
			applyDNS(dry)
			return nil
		},
	}
	cmd.Flags().Bool("dry-run", false, "Preview changes")
	return cmd
}
