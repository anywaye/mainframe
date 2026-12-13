package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The local secret store is a hidden implementation detail. No user-facing
// command may reveal the vendor that currently provides it.
func TestNoVendorNameInUserFacingCommands(t *testing.T) {
	var visit func(*cobra.Command, string)
	visit = func(cmd *cobra.Command, path string) {
		for _, field := range []string{cmd.Use, cmd.Short, cmd.Long, cmd.Example} {
			if strings.Contains(strings.ToLower(field), "infisical") {
				t.Errorf("user-facing command %s mentions vendor: %q", path, field)
			}
		}
		for _, sub := range cmd.Commands() {
			visit(sub, path+" "+sub.Name())
		}
	}
	visit(secretsCmd, "mf secrets")
	visit(rootCmd, "mf")
}
