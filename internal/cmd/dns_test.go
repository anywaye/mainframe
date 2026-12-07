package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDNSConfig(t *testing.T) {
	dir := t.TempDir()
	content := `interfaces:
  eth0:
    os: linux
    servers: [1.1.1.1, 8.8.8.8]
    domains: ["~."]
    default_route: true
  Wi-Fi:
    os: darwin
    servers: [9.9.9.9]
`
	if err := os.WriteFile(filepath.Join(dir, "dns.yml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadDNSConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Interfaces) != 2 {
		t.Fatalf("got %d interfaces, want 2", len(cfg.Interfaces))
	}
	eth := cfg.Interfaces["eth0"]
	if eth.DefaultRoute == nil || !*eth.DefaultRoute {
		t.Fatalf("default_route not parsed: %+v", eth)
	}
	commands, err := dnsCommands("eth0", eth, false)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(commands, " ; ")
	for _, want := range []string{
		"sudo resolvectl dns eth0 1.1.1.1 8.8.8.8",
		"sudo resolvectl domain eth0 ~.",
		"sudo resolvectl default-route eth0 true",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("commands missing %q: %s", want, joined)
		}
	}
	mac, err := dnsCommands("Wi-Fi", cfg.Interfaces["Wi-Fi"], true)
	if err != nil || len(mac) != 1 || !strings.Contains(mac[0], "networksetup -setdnsservers Wi-Fi 9.9.9.9") {
		t.Fatalf("darwin commands = %v, err = %v", mac, err)
	}
	if _, err := dnsCommands("bad", DNSInterface{Servers: []string{"1.1 1.1"}}, false); err == nil {
		t.Error("invalid server accepted")
	}
}

func TestDNSBootUnit(t *testing.T) {
	unit := dnsBootUnit([]string{"sudo resolvectl dns eth0 1.1.1.1", "sudo resolvectl default-route eth0 true"})
	for _, want := range []string{
		"Description=Mainframe DNS settings",
		"After=network.target",
		"Type=oneshot",
		"RemainAfterExit=yes",
		"ExecStart=/bin/bash -lc 'sudo resolvectl dns eth0 1.1.1.1 && sudo resolvectl default-route eth0 true'",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q:\n%s", want, unit)
		}
	}
}
