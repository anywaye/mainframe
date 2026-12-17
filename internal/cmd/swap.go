package cmd

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// configSwapSize reads hardening.swap_size from the active mainframe config.
// It mirrors the config directory discovery used by `mf apply`.
func configSwapSize() string {
	dir := "."
	if _, err := os.Stat("mainframe.yml"); err != nil {
		if configured := os.Getenv("MAINFRAME_DIR"); configured != "" {
			dir = configured
		} else if home, err := os.UserHomeDir(); err == nil {
			for _, d := range []string{".mainframe", "mainframe"} {
				if _, err := os.Stat(filepath.Join(home, d, "mainframe.yml")); err == nil {
					dir = filepath.Join(home, d)
					break
				}
			}
		}
	}

	data, err := os.ReadFile(filepath.Join(dir, "mainframe.yml"))
	if err != nil {
		return ""
	}

	var cfg struct {
		Hardening struct {
			SwapSize string `yaml:"swap_size"`
		} `yaml:"hardening"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Hardening.SwapSize)
}
