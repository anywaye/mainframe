package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// ServiceSelection narrows the services declared in a config repo for one machine.
// It mirrors the MCP fleet selection: Enabled is an allowlist, Disabled subtracts
// from the global defaults.
type ServiceSelection struct {
	Enabled  []string `yaml:"enabled,omitempty"`
	Disabled []string `yaml:"disabled,omitempty"`
}

// ServiceOS holds per-OS overrides. Keys are "linux" and "darwin".
type ServiceOS struct {
	Command         string `yaml:"command,omitempty"`
	WorkingDir      string `yaml:"working_dir,omitempty"`
	EnvironmentFile string `yaml:"environment_file,omitempty"`
}

// Service is one autostart declaration from services/<name>.yml.
type Service struct {
	Name            string               `yaml:"name,omitempty"`
	Description     string               `yaml:"description,omitempty"`
	Command         string               `yaml:"command,omitempty"`
	Type            string               `yaml:"type,omitempty"`
	Restart         string               `yaml:"restart,omitempty"`
	Scope           string               `yaml:"scope,omitempty"`
	WorkingDir      string               `yaml:"working_dir,omitempty"`
	EnvironmentFile string               `yaml:"environment_file,omitempty"`
	Enabled         *bool                `yaml:"enabled,omitempty"`
	After           []string             `yaml:"after,omitempty"`
	Wants           []string             `yaml:"wants,omitempty"`
	OS              map[string]ServiceOS `yaml:"os,omitempty"`
	file            string
}

var serviceNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// validateService rejects names and values that cannot be rendered safely.
func validateService(s Service) error {
	if !serviceNameRE.MatchString(s.Name) {
		return fmt.Errorf("%s: name must match [a-z0-9][a-z0-9._-]*", s.file)
	}
	if s.Type != "" && s.Type != "oneshot" && s.Type != "simple" {
		return fmt.Errorf("%s: type must be oneshot or simple", s.file)
	}
	if s.Restart != "" && s.Restart != "on-failure" && s.Restart != "always" && s.Restart != "no" {
		return fmt.Errorf("%s: restart must be on-failure, always or no", s.file)
	}
	if s.Scope != "" && s.Scope != "user" && s.Scope != "system" {
		return fmt.Errorf("%s: scope must be user or system", s.file)
	}
	for label, path := range map[string]string{"working_dir": s.WorkingDir, "environment_file": s.EnvironmentFile} {
		if path != "" && path != "~" && !strings.HasPrefix(path, "~/") && !filepath.IsAbs(path) {
			return fmt.Errorf("%s: %s must be absolute or start with ~/", s.file, label)
		}
	}
	return nil
}

// loadServices reads every services/*.yml (or *.yaml) in a config repo. Missing
// directory is not an error: services are opt-in.
func loadServices(configDir string) ([]Service, error) {
	dir := filepath.Join(configDir, "services")
	matches := []string{}
	for _, pattern := range []string{"*.yml", "*.yaml"} {
		found, _ := filepath.Glob(filepath.Join(dir, pattern))
		matches = append(matches, found...)
	}
	sort.Strings(matches)

	seen := map[string]bool{}
	var services []Service
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var s Service
		if err := yaml.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if s.Name == "" {
			s.Name = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".yml"), ".yaml")
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("duplicate service name %q (%s)", s.Name, path)
		}
		seen[s.Name] = true
		s.file = path
		if err := validateService(s); err != nil {
			return nil, err
		}
		services = append(services, s)
	}
	sort.Slice(services, func(i, j int) bool { return services[i].Name < services[j].Name })
	return services, nil
}

// resolveService applies the OS override and fills in framework defaults.
func resolveService(s Service, darwin bool) (ResolvedService, error) {
	key := "linux"
	if darwin {
		key = "darwin"
	}
	r := ResolvedService{
		Name:            s.Name,
		Description:     s.Description,
		Command:         s.Command,
		Type:            s.Type,
		Restart:         s.Restart,
		Scope:           s.Scope,
		WorkingDir:      s.WorkingDir,
		EnvironmentFile: s.EnvironmentFile,
		After:           s.After,
		Wants:           s.Wants,
	}
	if override, ok := s.OS[key]; ok {
		if override.Command != "" {
			r.Command = override.Command
		}
		if override.WorkingDir != "" {
			r.WorkingDir = override.WorkingDir
		}
		if override.EnvironmentFile != "" {
			r.EnvironmentFile = override.EnvironmentFile
		}
	}
	if r.Command == "" {
		return r, fmt.Errorf("%s: no command for %s", s.file, key)
	}
	if r.Type == "" {
		r.Type = "oneshot"
	}
	if r.Restart == "" {
		r.Restart = "on-failure"
	}
	if r.Scope == "" {
		r.Scope = "user"
	}
	return r, nil
}

// enabledServices applies fleet selection to the configured services. A fleet
// allowlist wins; otherwise fleet Disabled subtracts from each service's own
// enabled flag (which defaults to true).
func enabledServices(services []Service, machine FleetMachine) []string {
	names := make([]string, 0, len(services))
	allow := map[string]bool{}
	for _, name := range machine.Services.Enabled {
		allow[name] = true
	}
	blocked := map[string]bool{}
	for _, name := range machine.Services.Disabled {
		blocked[name] = true
	}
	for _, s := range services {
		globallyEnabled := s.Enabled == nil || *s.Enabled
		if len(allow) > 0 {
			if allow[s.Name] && !blocked[s.Name] {
				names = append(names, s.Name)
			}
			continue
		}
		if globallyEnabled && !blocked[s.Name] {
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	return names
}

func serviceUnitPath(s ResolvedService, darwin bool, home string) string {
	if darwin {
		return filepath.Join(home, "Library", "LaunchAgents", "com.mainframe."+s.Name+".plist")
	}
	if s.Scope == "system" {
		return filepath.Join("/etc/systemd/system", s.Name+".service")
	}
	return filepath.Join(home, ".config", "systemd", "user", s.Name+".service")
}

// writeServiceUnit writes only when content changed. Returns what happened.
func writeServiceUnit(path, content string, dry bool, system bool) (string, error) {
	if dry {
		return "would write", nil
	}
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return "unchanged", nil
	}
	if system {
		tmp, err := os.CreateTemp("", "mainframe-service-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.WriteString(content); err != nil {
			tmp.Close()
			return "", err
		}
		if err := tmp.Close(); err != nil {
			return "", err
		}
		if out, err := exec.Command("sudo", "mkdir", "-p", filepath.Dir(path)).CombinedOutput(); err != nil {
			return "", fmt.Errorf("mkdir %s: %s: %w", filepath.Dir(path), strings.TrimSpace(string(out)), err)
		}
		if out, err := exec.Command("sudo", "cp", tmp.Name(), path).CombinedOutput(); err != nil {
			return "", fmt.Errorf("install %s: %s: %w", path, strings.TrimSpace(string(out)), err)
		}
		if out, err := exec.Command("sudo", "chmod", "0644", path).CombinedOutput(); err != nil {
			return "", fmt.Errorf("chmod %s: %s: %w", path, strings.TrimSpace(string(out)), err)
		}
		return "installed", nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", err
	}
	return "installed", nil
}

// applyServices is the mf apply step. It never defines services itself: every
// name, command, path and enable flag comes from the user's config repo.
func applyServices(dry bool) {
	configDir := resolveConfigDir()
	services, err := loadServices(configDir)
	if err != nil {
		fmt.Printf("  Warning: services config: %v\n", err)
		return
	}
	if len(services) == 0 {
		fmt.Println("  No services declared in services/. Skipping.")
		return
	}

	machine, fleetName, err := currentFleetMachine(configDir)
	if err != nil {
		fmt.Println("  No fleet machine matches this host; using global service selection.")
		machine = FleetMachine{}
		fleetName = ""
	} else {
		fmt.Printf("  Fleet: %s, machine: %s\n", fleetName, machine.Name)
	}

	enabled := map[string]bool{}
	for _, name := range enabledServices(services, machine) {
		enabled[name] = true
	}
	darwin := detectOSFamily("") == "darwin"
	home, _ := os.UserHomeDir()

	for _, s := range services {
		if !enabled[s.Name] {
			fmt.Printf("  skip    %s (disabled for this machine)\n", s.Name)
			continue
		}
		resolved, err := resolveService(s, darwin)
		if err != nil {
			fmt.Printf("  Warning: %s\n", err)
			continue
		}
		content := renderSystemdUnit(resolved)
		unit, label := serviceUnit(resolved, darwin)
		path := serviceUnitPath(resolved, darwin, home)
		if darwin {
			content = renderLaunchdPlist(resolved)
		}
		status, err := writeServiceUnit(path, content, dry, resolved.Scope == "system")
		if err != nil {
			fmt.Printf("  Warning: write %s: %v\n", path, err)
			continue
		}
		fmt.Printf("  %-10s %s -> %s\n", status, s.Name, path)
		if dry {
			fmt.Printf("  would activate %s\n", label)
			continue
		}
		if err := activateService(resolved, unit, label, darwin); err != nil {
			fmt.Printf("  Warning: activate %s: %v\n", s.Name, err)
		}
	}
}

// activateService reloads the manager and enables/starts the unit idempotently.
func activateService(s ResolvedService, unit, label string, darwin bool) error {
	if darwin {
		uid, err := exec.Command("id", "-u").Output()
		if err != nil {
			return fmt.Errorf("id -u: %w", err)
		}
		domain := "gui/" + strings.TrimSpace(string(uid))
		if out, err := exec.Command("launchctl", "print", domain+"/"+label).CombinedOutput(); err == nil && len(out) > 0 {
			return nil // already loaded
		}
		return exec.Command("launchctl", "bootstrap", domain, serviceUnitPath(s, true, mustHome())).Run()
	}
	prefix := []string{}
	systemctl := "systemctl"
	if s.Scope == "system" {
		prefix = []string{"sudo"}
	} else {
		systemctl = "systemctl --user"
	}
	args := strings.Fields(systemctl)
	reload := append(append([]string{}, prefix...), args...)
	reload = append(reload, "daemon-reload")
	if out, err := exec.Command(reload[0], reload[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("daemon-reload: %s: %w", strings.TrimSpace(string(out)), err)
	}
	enable := append(append([]string{}, prefix...), args...)
	enable = append(enable, "enable", "--now", unit)
	out, err := exec.Command(enable[0], enable[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("enable %s: %s: %w", unit, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func mustHome() string {
	home, _ := os.UserHomeDir()
	return home
}

var servicesCmd = &cobra.Command{
	Use:   "services",
	Short: "Inspect services declared in the config repo",
	Long:  "Services are declared in services/<name>.yml and activated by 'mf apply services'. Framework code only renders native units; all values come from the config repo.",
}

func init() {
	servicesCmd.AddCommand(servicesListCmd())
	servicesCmd.AddCommand(servicesEnabledCmd())
	servicesCmd.AddCommand(servicesStatusCmd())
	rootCmd.AddCommand(servicesCmd)
}

func servicesListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured services and whether they apply to this machine",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := resolveConfigDir()
			services, err := loadServices(dir)
			if err != nil {
				return err
			}
			machine, _, err := currentFleetMachine(dir)
			if err != nil {
				machine = FleetMachine{}
			}
			enabled := map[string]bool{}
			for _, name := range enabledServices(services, machine) {
				enabled[name] = true
			}
			fmt.Printf("%-20s %-10s %-8s %-8s %s\n", "NAME", "TYPE", "SCOPE", "ENABLED", "DESCRIPTION")
			for _, s := range services {
				scope, typ := s.Scope, s.Type
				if scope == "" {
					scope = "user"
				}
				if typ == "" {
					typ = "oneshot"
				}
				state := "no"
				if enabled[s.Name] {
					state = "yes"
				}
				fmt.Printf("%-20s %-10s %-8s %-8s %s\n", s.Name, typ, scope, state, s.Description)
			}
			return nil
		},
	}
}

func servicesEnabledCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "enabled",
		Short: "Print services enabled on this machine as JSON",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := resolveConfigDir()
			services, err := loadServices(dir)
			if err != nil {
				return err
			}
			machine, _, err := currentFleetMachine(dir)
			if err != nil {
				machine = FleetMachine{}
			}
			return json.NewEncoder(os.Stdout).Encode(enabledServices(services, machine))
		},
	}
}

func servicesStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show native unit status for enabled services",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := resolveConfigDir()
			services, err := loadServices(dir)
			if err != nil {
				return err
			}
			machine, _, err := currentFleetMachine(dir)
			if err != nil {
				machine = FleetMachine{}
			}
			names := enabledServices(services, machine)
			if len(names) == 0 {
				fmt.Println("No services enabled on this machine.")
				return nil
			}
			darwin := detectOSFamily("") == "darwin"
			home, _ := os.UserHomeDir()
			byName := map[string]Service{}
			for _, s := range services {
				byName[s.Name] = s
			}
			for _, name := range names {
				s, err := resolveService(byName[name], darwin)
				if err != nil {
					fmt.Printf("%-20s error: %v\n", name, err)
					continue
				}
				unit, label := serviceUnit(s, darwin)
				path := serviceUnitPath(s, darwin, home)
				if _, err := os.Stat(path); err != nil {
					fmt.Printf("%-20s not installed (run mf apply services)\n", name)
					continue
				}
				if darwin {
					fmt.Printf("%-20s installed: %s\n", name, label)
					continue
				}
				args := []string{"--user", "is-active", unit}
				if s.Scope == "system" {
					args = []string{"is-active", unit}
				}
				out, err := exec.Command("systemctl", args...).Output()
				state := strings.TrimSpace(string(out))
				if err != nil && state == "" {
					state = "inactive"
				}
				fmt.Printf("%-20s %s\n", name, state)
			}
			return nil
		},
	}
}
