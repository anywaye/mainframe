package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeParityRunner records canned read-only results. It never writes.
type fakeParityRunner struct {
	dir      string
	label    string
	files    map[string]string
	modes    map[string]string
	outputs  map[string]string
	errs     map[string]error
	outputFn func(name string, args []string) (string, error)
}

func fakeKey(name string, args ...string) string {
	return strings.Join(append([]string{name}, args...), "\x00")
}

func (f *fakeParityRunner) Output(name string, args ...string) (string, error) {
	if f.outputFn != nil {
		return f.outputFn(name, args)
	}
	key := fakeKey(name, args...)
	return f.outputs[key], f.errs[key]
}

func (f *fakeParityRunner) ReadFile(path string) (string, error) {
	if data, ok := f.files[path]; ok {
		return data, nil
	}
	return "", os.ErrNotExist
}

func (f *fakeParityRunner) Stat(path string) (string, error) {
	if mode, ok := f.modes[path]; ok {
		return mode, nil
	}
	return "missing", os.ErrNotExist
}

func (f *fakeParityRunner) ConfigDir() (string, error) { return f.dir, nil }
func (f *fakeParityRunner) Label() string              { return f.label }

func parityFixture(t *testing.T) (string, *fakeParityRunner) {
	t.Helper()
	dir := t.TempDir()
	const secretValue = "TOP-SECRET-DO-NOT-PRINT"
	files := map[string]string{
		filepath.Join(dir, "mcp", "registry.json"): `{"version":1,"servers":{` +
			`"executor":{"enabled":true,"config":"mcp/servers/executor/config.json"},` +
			`"browse":{"enabled":false,"config":"mcp/servers/browse/config.json"},` +
			`"cloudflare":{"enabled":true,"config":"mcp/servers/cloudflare/config.json"}}}`,
		filepath.Join(dir, "mcp", "servers", "executor", "config.json"): `{"name":"executor","type":"stdio",` +
			`"command":"executor","args":["mcp"],"env":{"TOKEN":"` + secretValue + `"},"secrets":["token"]}`,
		filepath.Join(dir, "mcp", "servers", "browse", "config.json"):     `{"type":"stdio","command":"/Users/kaka/.local/bin/browse"}`,
		filepath.Join(dir, "mcp", "servers", "cloudflare", "config.json"): `{"type":"http","url":"https://mcp.cloudflare.com/mcp"}`,
		filepath.Join(dir, "mainframe.yml"): "secrets:\n  items:\n" +
			"    - name: SSH_KEY_DEV_MF\n      type: ssh_key\n      path: ~/.ssh/dev-mf\n" +
			"    - name: INFISICAL_HOST\n      type: env\n      var: INFISICAL_HOST\n",
		filepath.Join(dir, "secret-refs", "machine.conf"): "# names only\n" + secretValue + "\nOPS_AGENT_TOKEN\n",
	}
	outputs := map[string]string{
		fakeKey("executor", "--version"):                                     "executor 1.2.3",
		fakeKey("mf", "--version"):                                           "mainframe v0.21.30",
		fakeKey("go", "version"):                                             "go version go1.26.11 darwin/arm64",
		fakeKey("node", "--version"):                                         "v22.1.0",
		fakeKey("uname", "-s"):                                               "Darwin",
		fakeKey("sh", "-c", "command -v -- 'executor'"):                      "/opt/homebrew/bin/executor",
		fakeKey("sh", "-c", "command -v -- '/Users/kaka/.local/bin/browse'"): "/Users/kaka/.local/bin/browse",
	}
	modes := map[string]string{
		"~/.ssh/dev-mf":                                       "0600",
		"~/.config/secrets/OPS_AGENT_TOKEN":                   "0640",
		"~/Library/LaunchAgents/com.mainframe.executor.plist": "0644",
		"~/Library/LaunchAgents/com.mainframe.missing.plist":  "missing",
	}
	f := &fakeParityRunner{
		dir:     dir,
		label:   "macbook",
		files:   files,
		modes:   modes,
		outputs: outputs,
	}
	f.outputFn = func(name string, args []string) (string, error) {
		if len(args) >= 2 && name == "sh" && args[0] == "-c" && strings.Contains(args[1], "launchctl print") {
			return "com.mainframe.executor = {\n\tstate = running\n}", nil
		}
		key := fakeKey(name, args...)
		return outputs[key], nil
	}
	return dir, f
}

func TestCollectParityReadsStateWithoutSecretValues(t *testing.T) {
	_, f := parityFixture(t)
	snap, err := collectParity(f, []string{"executor"}, []string{"executor", "mf", "go", "node"})
	if err != nil {
		t.Fatal(err)
	}

	if got := snap.MCP["executor"]; !got.Enabled || !got.Present || got.Command != "executor" || got.Resolved != "/opt/homebrew/bin/executor" {
		t.Errorf("executor MCP parity = %+v", got)
	}
	if got := snap.MCP["browse"]; got.Enabled || !got.Present || got.Command != "/Users/kaka/.local/bin/browse" {
		t.Errorf("browse MCP parity = %+v", got)
	}
	if got := snap.MCP["cloudflare"]; got.Command != "" {
		t.Errorf("http server command should be empty, got %+v", got)
	}
	if got := snap.CLI["go"]; got != "go version go1.26.11 darwin/arm64" {
		t.Errorf("go version = %q", got)
	}
	if got := snap.Services["executor"]; got != "enabled-active" {
		t.Errorf("service state = %q, want enabled-active", got)
	}
	if got := snap.SecretFiles["ref:SSH_KEY_DEV_MF"]; got != "0600" {
		t.Errorf("secret ref mode = %q", got)
	}
	if got := snap.SecretFiles["agent:OPS_AGENT_TOKEN"]; got != "0640" {
		t.Errorf("agent secret mode = %q", got)
	}
	if _, ok := snap.SecretFiles["ref:INFISICAL_HOST"]; ok {
		t.Error("env-only secret item should not be treated as a file ref")
	}

	serialized := ""
	for _, v := range snap.MCP {
		serialized += v.String() + "\n"
	}
	for _, m := range []map[string]string{snap.CLI, snap.Services, snap.SecretFiles} {
		for _, v := range m {
			serialized += v + "\n"
		}
	}
	if strings.Contains(serialized, "TOP-SECRET-DO-NOT-PRINT") {
		t.Fatal("snapshot leaked a secret value")
	}
}

func TestParityServiceStateDarwinAndLinux(t *testing.T) {
	t.Run("darwin", func(t *testing.T) {
		_, f := parityFixture(t)
		if got := parityServiceState(f, "executor", true); got != "enabled-active" {
			t.Fatalf("darwin state = %q", got)
		}
		f.modes[filepath.Join("~", "Library", "LaunchAgents", "com.mainframe.missing.plist")] = "missing"
		if got := parityServiceState(f, "missing", true); got != "absent" {
			t.Fatalf("darwin missing state = %q", got)
		}
	})

	t.Run("linux", func(t *testing.T) {
		f := &fakeParityRunner{outputs: map[string]string{}, errs: map[string]error{}}
		f.outputFn = func(name string, args []string) (string, error) {
			script := args[len(args)-1]
			switch {
			case strings.Contains(script, "is-enabled"):
				return "enabled\n", nil
			case strings.Contains(script, "is-active"):
				return "active\n", nil
			default:
				return "", nil
			}
		}
		if got := parityServiceState(f, "executor", false); got != "enabled-active" {
			t.Fatalf("linux state = %q", got)
		}
	})
}

func TestReportParityOnlyDifferences(t *testing.T) {
	local := newParitySnapshot()
	remote := newParitySnapshot()
	local.MCP["executor"] = mcpParity{Enabled: true, Present: true, Command: "executor", Resolved: "/opt/homebrew/bin/executor"}
	remote.MCP["executor"] = mcpParity{Enabled: true, Present: true, Command: "executor", Resolved: "/usr/local/bin/executor"}
	local.MCP["browse"] = mcpParity{Enabled: true, Present: true}
	remote.MCP["browse"] = mcpParity{Enabled: true, Present: true}
	local.CLI["executor"] = "executor 1.2.3"
	remote.CLI["executor"] = "executor 0.9.0"
	local.Services["executor"] = "enabled-active"
	remote.Services["executor"] = "disabled"
	local.SecretFiles["ref:SSH_KEY_DEV_MF"] = "0600"
	remote.SecretFiles["ref:SSH_KEY_DEV_MF"] = "missing"

	var buf bytes.Buffer
	n := reportParity(local, remote, "macbook", "dev-mf", &buf)
	out := buf.String()
	if n != 4 {
		t.Fatalf("got %d diffs, want 4:\n%s", n, out)
	}
	for _, want := range []string{
		"[DIFF] MCP \"executor\"",
		"[DIFF] CLI \"executor\"",
		"[DIFF] service \"executor\"",
		"[DIFF] secret file \"ref:SSH_KEY_DEV_MF\"",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "browse") {
		t.Errorf("unchanged MCP server should not be reported:\n%s", out)
	}
	if strings.Contains(out, "TOP-SECRET") {
		t.Errorf("secret value leaked:\n%s", out)
	}

	var equal bytes.Buffer
	if got := reportParity(local, local, "macbook", "dev-mf", &equal); got != 0 {
		t.Fatalf("identical snapshots produced %d diffs", got)
	}
	if !strings.Contains(equal.String(), "No parity differences found.") {
		t.Errorf("missing clean report: %s", equal.String())
	}
}

func TestResolveParityPeer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "fleet"), 0755); err != nil {
		t.Fatal(err)
	}
	fleet := "name: dev\nmachines:\n" +
		"  - name: macbook\n    host: local\n    os: macos\n" +
		"  - name: dev-mf\n    host: dev-mf\n    os: ubuntu-24.04\n"
	if err := os.WriteFile(filepath.Join(dir, "fleet", "dev.yml"), []byte(fleet), 0644); err != nil {
		t.Fatal(err)
	}

	for _, peer := range []string{"", "dev-mf", "raw-host.example"} {
		name, host, err := resolveParityPeer(dir, peer)
		if err != nil {
			t.Fatalf("peer %q: %v", peer, err)
		}
		if host == "" || host == "local" {
			t.Errorf("peer %q resolved to host %q", peer, host)
		}
		if peer == "" && name != "dev-mf" {
			t.Errorf("auto peer name = %q", name)
		}
	}
	if _, _, err := resolveParityPeer(dir, "macbook"); err == nil {
		t.Error("local machine accepted as a peer")
	}
}

func TestParityQuoting(t *testing.T) {
	if got, want := shellQuote("a'b"), `'a'\''b'`; got != want {
		t.Errorf("shellQuote = %q, want %q", got, want)
	}
	if got, want := remotePath("~/.ssh/dev-mf"), `"$HOME/"'.ssh/dev-mf'`; got != want {
		t.Errorf("remotePath = %q, want %q", got, want)
	}
	if got, want := remotePath("/etc/hosts"), "'/etc/hosts'"; got != want {
		t.Errorf("remotePath absolute = %q, want %q", got, want)
	}
	cmd := remoteShell("sh", "-c", "command -v -- 'executor'")
	if !strings.Contains(cmd, "command -v --") {
		t.Errorf("remoteShell = %q", cmd)
	}
}

func TestDoctorParityFlagsRegistered(t *testing.T) {
	for _, name := range []string{"parity", "peer", "cli"} {
		if doctorCmd.Flags().Lookup(name) == nil {
			t.Errorf("doctor --%s flag not registered", name)
		}
	}
}
