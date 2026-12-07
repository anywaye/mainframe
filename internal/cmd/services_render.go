package cmd

import (
	"fmt"
	"html"
	"strings"
)

// ResolvedService is a service definition with OS overrides and ~ paths applied.
type ResolvedService struct {
	Name            string
	Description     string
	Command         string
	Type            string // oneshot or simple
	Restart         string
	Scope           string // user or system
	WorkingDir      string
	EnvironmentFile string
	After           []string
	Wants           []string
}

// systemdEscape quotes a shell command for use inside ExecStart's single quotes.
func systemdEscape(command string) string {
	return strings.ReplaceAll(command, "'", "'\\''")
}

// renderSystemdUnit renders a user or system systemd unit. Framework code never
// chooses a command; it only gives the configured one a safe place to live.
func renderSystemdUnit(s ResolvedService) string {
	description := s.Description
	if description == "" {
		description = s.Name + " service"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\nAfter=network.target", description)
	for _, unit := range s.After {
		fmt.Fprintf(&b, " %s", unit)
	}
	b.WriteString("\n")
	for _, unit := range s.Wants {
		fmt.Fprintf(&b, "Wants=%s\n", unit)
	}
	b.WriteString("\n[Service]\n")
	if s.Type == "simple" {
		b.WriteString("Type=simple\n")
		restart := s.Restart
		if restart == "" {
			restart = "on-failure"
		}
		if restart == "no" {
			restart = "no"
		}
		fmt.Fprintf(&b, "Restart=%s\nRestartSec=5\n", restart)
	} else {
		b.WriteString("Type=oneshot\nRemainAfterExit=yes\n")
	}
	if s.WorkingDir != "" {
		fmt.Fprintf(&b, "WorkingDirectory=%s\n", expandHome(s.WorkingDir))
	}
	if s.EnvironmentFile != "" {
		fmt.Fprintf(&b, "EnvironmentFile=%s\n", expandHome(s.EnvironmentFile))
	}
	fmt.Fprintf(&b, "ExecStart=/bin/bash -lc '%s'\n", systemdEscape(s.Command))
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return b.String()
}

// renderLaunchdPlist renders a LaunchAgent. Environment files are sourced by the
// shell because launchd has no EnvironmentFile directive.
func renderLaunchdPlist(s ResolvedService) string {
	command := s.Command
	if s.EnvironmentFile != "" {
		command = fmt.Sprintf("set -a; . '%s'; set +a; %s",
			strings.ReplaceAll(expandHome(s.EnvironmentFile), "'", "'\\''"), command)
	}
	label := "com.mainframe." + s.Name
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	fmt.Fprintf(&b, "  <key>Label</key>\n  <string>%s</string>\n", html.EscapeString(label))
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n    <string>/bin/bash</string>\n    <string>-lc</string>\n")
	fmt.Fprintf(&b, "    <string>%s</string>\n", html.EscapeString(command))
	b.WriteString("  </array>\n")
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	if s.Type == "simple" {
		b.WriteString("  <key>KeepAlive</key>\n  <true/>\n")
	}
	if s.WorkingDir != "" {
		fmt.Fprintf(&b, "  <key>WorkingDirectory</key>\n  <string>%s</string>\n", html.EscapeString(expandHome(s.WorkingDir)))
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// serviceUnit returns the unit filename and the manager label for this OS.
func serviceUnit(s ResolvedService, darwin bool) (string, string) {
	if darwin {
		return "com.mainframe." + s.Name + ".plist", "com.mainframe." + s.Name
	}
	return s.Name + ".service", s.Name + ".service"
}
