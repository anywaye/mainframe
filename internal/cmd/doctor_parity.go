package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// parityRunner is the read-only execution surface used by the parity check.
// The local implementation runs commands directly; the SSH implementation runs
// the same read-only probes on a fleet peer. Tests provide a fake.
type parityRunner interface {
	Output(name string, args ...string) (string, error)
	ReadFile(path string) (string, error)
	Stat(path string) (string, error) // octal mode (e.g. "0600") or "missing"
	ConfigDir() (string, error)
	Label() string
}

// defaultParityCLIs are the versioned tools most likely to drift between a
// Mac and a dev VPS. Extra CLIs can be added with doctor --cli.
var defaultParityCLIs = []string{"executor", "mf", "go", "node"}

type mcpParity struct {
	Enabled  bool
	Present  bool
	Command  string
	Resolved string
}

func (m mcpParity) String() string {
	return fmt.Sprintf("enabled=%t present=%t command=%q resolved=%q", m.Enabled, m.Present, m.Command, m.Resolved)
}

type paritySnapshot struct {
	MCP         map[string]mcpParity
	CLI         map[string]string
	Services    map[string]string
	SecretFiles map[string]string
}

func newParitySnapshot() paritySnapshot {
	return paritySnapshot{
		MCP:         map[string]mcpParity{},
		CLI:         map[string]string{},
		Services:    map[string]string{},
		SecretFiles: map[string]string{},
	}
}

// --- command quoting helpers (shared by SSH probes and tests) ---

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// remoteShell builds a shell-safe command line for an SSH peer.
func remoteShell(name string, args ...string) string {
	parts := []string{shellQuote(name)}
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// remotePath renders a path for the remote shell, expanding a leading ~/ via
// $HOME without interpolating the rest of the user-controlled path.
func remotePath(p string) string {
	if p == "~" {
		return `"$HOME"`
	}
	if strings.HasPrefix(p, "~/") {
		return `"$HOME/"` + shellQuote(strings.TrimPrefix(p, "~/"))
	}
	return shellQuote(p)
}

// --- runners ---

type localParityRunner struct{}

func (localParityRunner) Label() string {
	host, err := os.Hostname()
	if err != nil {
		return "local"
	}
	return host
}

func (localParityRunner) Output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func (localParityRunner) ReadFile(path string) (string, error) {
	data, err := os.ReadFile(expandHome(path))
	return string(data), err
}

func (localParityRunner) Stat(path string) (string, error) {
	info, err := os.Stat(expandHome(path))
	if err != nil {
		return "missing", err
	}
	return fmt.Sprintf("%04o", info.Mode().Perm()), nil
}

func (localParityRunner) ConfigDir() (string, error) {
	return resolveConfigDir(), nil
}

type sshParityRunner struct{ host string }

func (s sshParityRunner) Label() string { return s.host }

func runSSH(host, remoteCmd string) (string, error) {
	if host == "" || strings.HasPrefix(host, "-") {
		return "", fmt.Errorf("invalid SSH host %q", host)
	}
	out, err := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", host, remoteCmd).CombinedOutput()
	return string(out), err
}

func (s sshParityRunner) Output(name string, args ...string) (string, error) {
	return runSSH(s.host, remoteShell(name, args...))
}

func (s sshParityRunner) ReadFile(path string) (string, error) {
	return runSSH(s.host, "cat -- "+remotePath(path))
}

func (s sshParityRunner) Stat(path string) (string, error) {
	p := remotePath(path)
	// GNU stat (-c) on Ubuntu, BSD stat (-f) on macOS/BSD peers.
	cmd := "stat -c %a -- " + p + " 2>/dev/null || stat -f %Lp -- " + p
	out, err := runSSH(s.host, cmd)
	mode := strings.TrimSpace(firstLine(out))
	if err != nil || mode == "" {
		return "missing", err
	}
	if len(mode) == 3 {
		mode = "0" + mode
	}
	return mode, nil
}

func (s sshParityRunner) ConfigDir() (string, error) {
	script := `if [ -f mainframe.yml ]; then pwd; elif [ -n "$MAINFRAME_DIR" ] && [ -f "$MAINFRAME_DIR/mainframe.yml" ]; then printf '%s' "$MAINFRAME_DIR"; else for d in "$HOME/.mainframe/mainframe" "$HOME/.mainframe" "$HOME/mainframe"; do if [ -f "$d/mainframe.yml" ]; then printf '%s' "$d"; break; fi; done; fi`
	out, err := runSSH(s.host, script)
	dir := strings.TrimSpace(out)
	if err != nil || dir == "" {
		return "", fmt.Errorf("cannot resolve config dir on %s: %v", s.host, err)
	}
	return dir, nil
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// --- snapshot collection ---

// collectParity gathers machine-observed state only. Config files are read
// through the runner so a locally-modified config on the peer is visible.
func collectParity(r parityRunner, serviceNames, clis []string) (paritySnapshot, error) {
	snap := newParitySnapshot()
	dir, err := r.ConfigDir()
	if err != nil {
		return snap, err
	}

	// MCP: registry set + enabled flags, config presence, command paths.
	regRaw, err := r.ReadFile(filepath.Join(dir, "mcp", "registry.json"))
	if err != nil {
		return snap, fmt.Errorf("read MCP registry: %w", err)
	}
	var reg struct {
		Servers map[string]struct {
			Enabled bool   `json:"enabled"`
			Config  string `json:"config"`
		} `json:"servers"`
	}
	if err := json.Unmarshal([]byte(regRaw), &reg); err != nil {
		return snap, fmt.Errorf("parse MCP registry: %w", err)
	}
	for name, info := range reg.Servers {
		entry := mcpParity{Enabled: info.Enabled}
		if cfgRaw, err := r.ReadFile(filepath.Join(dir, info.Config)); err == nil {
			entry.Present = true
			var cfg struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(cfgRaw), &cfg) == nil && cfg.Type == "stdio" && cfg.Command != "" {
				entry.Command = cfg.Command
				// command -v resolves absolute paths and bare names alike.
				resolved, _ := r.Output("sh", "-c", "command -v -- "+shellQuote(entry.Command))
				entry.Resolved = firstLine(resolved)
				if entry.Resolved == "" {
					entry.Resolved = "missing"
				}
			}
		}
		snap.MCP[name] = entry
	}

	// Relevant CLI versions (combined stdout/stderr, first line only).
	// Tools differ: go uses a version subcommand, most others accept --version.
	for _, cli := range clis {
		if cli == "" {
			continue
		}
		version := "missing"
		for _, probe := range []string{"--version", "version", "-version"} {
			out, err := r.Output(cli, probe)
			if err == nil {
				if v := firstLine(out); v != "" {
					version = v
					break
				}
			}
		}
		if len(version) > 120 {
			version = version[:120] + "..."
		}
		snap.CLI[cli] = version
	}

	// Service unit states. Normalize systemd/launchd into a shared vocabulary
	// so a Mac and a Linux peer can be compared directly.
	uname, _ := r.Output("uname", "-s")
	darwin := strings.Contains(strings.ToLower(uname), "darwin")
	for _, name := range serviceNames {
		snap.Services[name] = parityServiceState(r, name, darwin)
	}

	// Secret-file refs: existence and mode only, never file contents.
	var mf struct {
		Secrets struct {
			Items []struct {
				Name string `yaml:"name"`
				Path string `yaml:"path"`
			} `yaml:"items"`
		} `yaml:"secrets"`
	}
	if raw, err := r.ReadFile(filepath.Join(dir, "mainframe.yml")); err == nil {
		if yaml.Unmarshal([]byte(raw), &mf) == nil {
			for _, item := range mf.Secrets.Items {
				if item.Name == "" || item.Path == "" {
					continue
				}
				snap.SecretFiles["ref:"+item.Name], _ = r.Stat(item.Path)
			}
		}
	}
	if raw, err := r.ReadFile(filepath.Join(dir, "secret-refs", "machine.conf")); err == nil {
		for _, line := range strings.Split(raw, "\n") {
			name := strings.TrimSpace(line)
			if name == "" || strings.HasPrefix(name, "#") {
				continue
			}
			snap.SecretFiles["agent:"+name], _ = r.Stat(filepath.Join("~", ".config", "secrets", name))
		}
	}
	return snap, nil
}

func parityServiceState(r parityRunner, name string, darwin bool) string {
	if darwin {
		label := "com.mainframe." + name
		plist := filepath.Join("~", "Library", "LaunchAgents", label+".plist")
		mode, _ := r.Stat(plist)
		if mode == "missing" {
			return "absent"
		}
		out, err := r.Output("sh", "-c", "launchctl print gui/$(id -u)/"+shellQuote(label)+" 2>/dev/null")
		if err != nil || strings.TrimSpace(out) == "" {
			return "disabled"
		}
		if strings.Contains(out, "state = running") || strings.Contains(out, `"state" = "running"`) {
			return "enabled-active"
		}
		return "enabled-inactive"
	}

	unit := name + ".service"
	enabledRaw, err := r.Output("sh", "-c", "XDG_RUNTIME_DIR=/run/user/$(id -u) systemctl --user is-enabled -- "+shellQuote(unit)+" 2>/dev/null")
	if err != nil {
		// Distinguish an uninstalled unit from a disabled one.
		present, _ := r.Output("sh", "-c", "systemctl --user --no-legend --no-pager list-unit-files -- "+shellQuote(unit)+" 2>/dev/null | grep -q . && echo present")
		if firstLine(present) != "present" {
			return "absent"
		}
	}
	if firstLine(enabledRaw) != "enabled" {
		return "disabled"
	}
	activeRaw, _ := r.Output("sh", "-c", "XDG_RUNTIME_DIR=/run/user/$(id -u) systemctl --user is-active -- "+shellQuote(unit)+" 2>/dev/null")
	if firstLine(activeRaw) == "active" {
		return "enabled-active"
	}
	return "enabled-inactive"
}

// --- peer resolution and reporting ---

func parityFleetFiles(configDir string) []string {
	files, _ := filepath.Glob(filepath.Join(configDir, "fleet", "*.yml"))
	sort.Strings(files)
	return files
}

func resolveParityPeer(configDir, peer string) (name, host string, err error) {
	if peer == "" {
		for _, file := range parityFleetFiles(configDir) {
			fleet, e := loadFleet(configDir, strings.TrimSuffix(filepath.Base(file), ".yml"))
			if e != nil {
				continue
			}
			for _, m := range fleet.Machines {
				if m.Host != "" && m.Host != "local" {
					return m.Name, m.Host, nil
				}
			}
		}
		return "", "", fmt.Errorf("no remote fleet machine found; use --peer <name|host>")
	}
	for _, file := range parityFleetFiles(configDir) {
		fleet, e := loadFleet(configDir, strings.TrimSuffix(filepath.Base(file), ".yml"))
		if e != nil {
			continue
		}
		for _, m := range fleet.Machines {
			if m.Name == peer || m.Host == peer {
				if m.Host == "" || m.Host == "local" {
					return "", "", fmt.Errorf("peer %q is the local machine", peer)
				}
				return m.Name, m.Host, nil
			}
		}
	}
	if !strings.ContainsAny(peer, " \t") && !strings.HasPrefix(peer, "-") {
		return peer, peer, nil
	}
	return "", "", fmt.Errorf("unknown peer %q", peer)
}

func parityPeerReachable(host string) bool {
	if host == "" || strings.HasPrefix(host, "-") {
		return false
	}
	_, err := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", host, "true").CombinedOutput()
	return err == nil
}

func parityDescribe[T any](v T, ok bool) string {
	if !ok {
		return "absent"
	}
	return fmt.Sprint(v)
}

func sortedParityKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// reportParity prints only differences and returns their count.
func reportParity(local, remote paritySnapshot, localLabel, remoteLabel string, w io.Writer) int {
	fmt.Fprintf(w, "=== Mainframe Parity: %s (local) vs %s ===\n", localLabel, remoteLabel)
	diffs := 0

	for _, name := range sortedParityKeys(local.MCP) {
		v, ok := remote.MCP[name]
		if ok && v == local.MCP[name] {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] MCP %q: local=%s remote=%s\n", name,
			parityDescribe(local.MCP[name], true), parityDescribe(remote.MCP[name], ok))
	}
	for _, name := range sortedParityKeys(remote.MCP) {
		if _, ok := local.MCP[name]; ok {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] MCP %q: local=%s remote=%s\n", name,
			parityDescribe(mcpParity{}, false), parityDescribe(remote.MCP[name], true))
	}

	for _, name := range sortedParityKeys(local.CLI) {
		v, ok := remote.CLI[name]
		if ok && v == local.CLI[name] {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] CLI %q: local=%s remote=%s\n", name,
			parityDescribe(local.CLI[name], true), parityDescribe(remote.CLI[name], ok))
	}
	for _, name := range sortedParityKeys(remote.CLI) {
		if _, ok := local.CLI[name]; ok {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] CLI %q: local=%s remote=%s\n", name,
			parityDescribe("", false), parityDescribe(remote.CLI[name], true))
	}

	for _, name := range sortedParityKeys(local.Services) {
		v, ok := remote.Services[name]
		if ok && v == local.Services[name] {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] service %q: local=%s remote=%s\n", name,
			parityDescribe(local.Services[name], true), parityDescribe(remote.Services[name], ok))
	}
	for _, name := range sortedParityKeys(remote.Services) {
		if _, ok := local.Services[name]; ok {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] service %q: local=%s remote=%s\n", name,
			parityDescribe("", false), parityDescribe(remote.Services[name], true))
	}

	for _, name := range sortedParityKeys(local.SecretFiles) {
		v, ok := remote.SecretFiles[name]
		if ok && v == local.SecretFiles[name] {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] secret file %q: local=%s remote=%s\n", name,
			parityDescribe(local.SecretFiles[name], true), parityDescribe(remote.SecretFiles[name], ok))
	}
	for _, name := range sortedParityKeys(remote.SecretFiles) {
		if _, ok := local.SecretFiles[name]; ok {
			continue
		}
		diffs++
		fmt.Fprintf(w, "  [DIFF] secret file %q: local=%s remote=%s\n", name,
			parityDescribe("", false), parityDescribe(remote.SecretFiles[name], true))
	}

	if diffs == 0 {
		fmt.Fprintln(w, "  No parity differences found.")
	} else {
		fmt.Fprintf(w, "%d difference(s) found.\n", diffs)
	}
	return diffs
}

func runDoctorParity(peer string, extraCLIs []string) error {
	fmt.Println("=== Mainframe Parity (read-only) ===")
	fmt.Println()

	local := localParityRunner{}
	configDir, err := local.ConfigDir()
	if err != nil {
		return err
	}
	name, host, err := resolveParityPeer(configDir, peer)
	if err != nil {
		return err
	}
	if !parityPeerReachable(host) {
		fmt.Printf("  [SKIP] peer %s (%s) unreachable; no remote comparison performed.\n", name, host)
		return nil
	}
	fmt.Printf("  Comparing this machine with %s (%s)...\n", name, host)

	services, err := loadServices(configDir)
	if err != nil {
		services = nil
	}
	serviceNames := make([]string, 0, len(services))
	for _, s := range services {
		serviceNames = append(serviceNames, s.Name)
	}

	seen := map[string]bool{}
	clis := []string{}
	for _, cli := range append(append([]string{}, defaultParityCLIs...), extraCLIs...) {
		if cli != "" && !seen[cli] {
			seen[cli] = true
			clis = append(clis, cli)
		}
	}

	remote := sshParityRunner{host: host}
	localSnap, err := collectParity(local, serviceNames, clis)
	if err != nil {
		return fmt.Errorf("collect local snapshot: %w", err)
	}
	remoteSnap, err := collectParity(remote, serviceNames, clis)
	if err != nil {
		return fmt.Errorf("collect snapshot from %s: %w", name, err)
	}
	reportParity(localSnap, remoteSnap, local.Label(), remote.Label(), os.Stdout)
	return nil
}
