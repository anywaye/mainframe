package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeServiceFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "services"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "services", name+".yml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateService(t *testing.T) {
	good := Service{Name: "worker", Command: "worker service start"}
	if err := validateService(good); err != nil {
		t.Fatalf("valid service rejected: %v", err)
	}
	for _, name := range []string{"../escape", "Bad", "a b", "x/y", "", "-lead"} {
		s := good
		s.Name = name
		if err := validateService(s); err == nil {
			t.Errorf("validateService accepted bad name %q", name)
		}
	}
	s := good
	s.Type = "unknown"
	if err := validateService(s); err == nil {
		t.Error("unknown type accepted")
	}
	s = good
	s.EnvironmentFile = "relative/path"
	if err := validateService(s); err == nil {
		t.Error("relative environment_file accepted")
	}
}

func TestLoadServicesAndFleetSelection(t *testing.T) {
	dir := t.TempDir()
	writeServiceFile(t, dir, "alpha", "command: alpha start\n")
	writeServiceFile(t, dir, "beta", "command: beta start\nenabled: false\n")
	writeServiceFile(t, dir, "gamma", "name: gamma\ntype: simple\ncommand: gamma run\nos:\n  darwin:\n    command: gamma --mac\n")

	services, err := loadServices(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 3 {
		t.Fatalf("loaded %d services, want 3: %+v", len(services), services)
	}

	// Global: beta opted out.
	global := enabledServices(services, FleetMachine{})
	if strings.Join(global, ",") != "alpha,gamma" {
		t.Fatalf("global enabled = %v, want [alpha gamma]", global)
	}

	// Fleet allowlist overrides global flags.
	allow := enabledServices(services, FleetMachine{Services: ServiceSelection{Enabled: []string{"beta", "gamma"}}})
	if strings.Join(allow, ",") != "beta,gamma" {
		t.Fatalf("allowlist = %v, want [beta gamma]", allow)
	}

	// Fleet disabled subtracts from global.
	blocked := enabledServices(services, FleetMachine{Services: ServiceSelection{Disabled: []string{"alpha"}}})
	if strings.Join(blocked, ",") != "gamma" {
		t.Fatalf("disabled = %v, want [gamma]", blocked)
	}
}

func TestResolveServiceOSOverrideAndDefaults(t *testing.T) {
	s := Service{
		Name:    "demo",
		Command: "run-linux",
		OS: map[string]ServiceOS{
			"darwin": {Command: "run-mac"},
		},
	}
	linux, err := resolveService(s, false)
	if err != nil {
		t.Fatal(err)
	}
	if linux.Command != "run-linux" || linux.Type != "oneshot" || linux.Scope != "user" || linux.Restart != "on-failure" {
		t.Fatalf("linux defaults wrong: %+v", linux)
	}
	mac, err := resolveService(s, true)
	if err != nil {
		t.Fatal(err)
	}
	if mac.Command != "run-mac" {
		t.Fatalf("darwin override not applied: %+v", mac)
	}
	s.Command = ""
	if _, err := resolveService(s, false); err == nil {
		t.Error("missing linux command accepted")
	}
}

func TestRenderSystemdUnit(t *testing.T) {
	s := ResolvedService{
		Name:            "worker",
		Description:     "Example service",
		Command:         "bin/worker service start --flag 'x'",
		Type:            "simple",
		Restart:         "always",
		WorkingDir:      "~/code/app",
		EnvironmentFile: "~/.config/app/env",
	}
	unit := renderSystemdUnit(s)
	for _, want := range []string{
		"Description=Example service",
		"Type=simple",
		"Restart=always",
		"RestartSec=5",
		"WorkingDirectory=" + mustHome() + "/code/app",
		"EnvironmentFile=" + mustHome() + "/.config/app/env",
		"ExecStart=/bin/bash -lc 'bin/worker service start --flag '\\''x'\\'''",
		"WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q:\n%s", want, unit)
		}
	}
	oneshot := renderSystemdUnit(ResolvedService{Name: "x", Command: "start", Type: "oneshot"})
	if !strings.Contains(oneshot, "RemainAfterExit=yes") || strings.Contains(oneshot, "Restart=") {
		t.Errorf("oneshot unit wrong:\n%s", oneshot)
	}
}

func TestRenderLaunchdPlist(t *testing.T) {
	s := ResolvedService{Name: "demo", Command: "echo '<hi>'", Type: "simple", EnvironmentFile: "~/.config/app/env"}
	plist := renderLaunchdPlist(s)
	for _, want := range []string{
		"<key>Label</key>",
		"<string>com.mainframe.demo</string>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>",
		"echo &#39;&lt;hi&gt;&#39;",
		"set -a; . &#39;" + mustHome() + "/.config/app/env&#39;; set +a;",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q:\n%s", want, plist)
		}
	}
	oneshot := renderLaunchdPlist(ResolvedService{Name: "x", Command: "start", Type: "oneshot"})
	if strings.Contains(oneshot, "KeepAlive") {
		t.Errorf("oneshot plist must not keep alive:\n%s", oneshot)
	}
	name, label := serviceUnit(ResolvedService{Name: "demo"}, true)
	if name != "com.mainframe.demo.plist" || label != "com.mainframe.demo" {
		t.Fatalf("serviceUnit = %q, %q", name, label)
	}
}
