package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// The agent-facing secret store is an implementation detail. Users configure
// `secrets.agent_store: managed`; mainframe decides which driver provides it.
const agentStorePort = 8090

// agentStoreURL is the base URL of the local agent secret store.
func agentStoreURL() string {
	return fmt.Sprintf("http://localhost:%d", agentStorePort)
}

// agentStorePortMapping is the host-to-container port mapping used by the
// local store's compose file.
func agentStorePortMapping() string {
	return fmt.Sprintf("127.0.0.1:%d:8080", agentStorePort)
}

type agentStoreConfig struct {
	Secrets struct {
		AgentStore string `yaml:"agent_store"`
	} `yaml:"secrets"`
}

func agentStoreEnabled(configDir string) bool {
	data, err := os.ReadFile(filepath.Join(configDir, "mainframe.yml"))
	if err != nil {
		return false
	}
	var cfg agentStoreConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return false
	}
	return strings.EqualFold(cfg.Secrets.AgentStore, "managed")
}

func provisionAgentStore() error {
	return secretsSetupInfisicalCmd.RunE(secretsSetupInfisicalCmd, nil)
}

func publishAgentStore() error {
	return secretsPushInfisicalCmd.RunE(secretsPushInfisicalCmd, nil)
}

var secretsProvisionCmd = &cobra.Command{
	Use:   "provision",
	Short: "Provision the local agent secret store declared in config",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := provisionAgentStore(); err != nil {
			return err
		}
		return publishAgentStore()
	},
}

var secretsPublishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Publish mainframe secrets to the local agent secret store",
	RunE: func(cmd *cobra.Command, args []string) error {
		return publishAgentStore()
	},
}

func init() {
	secretsCmd.AddCommand(secretsProvisionCmd)
	secretsCmd.AddCommand(secretsPublishCmd)
}
