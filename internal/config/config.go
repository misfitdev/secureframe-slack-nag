package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the parsed structure of config.yaml.
type Config struct {
	Company           string   `yaml:"company"`
	EmployeeTypes     []string `yaml:"employee_types"`
	HelpChannel       string   `yaml:"help_channel"`
	ComplianceChannel string   `yaml:"compliance_channel"`
	AdminChannel      string   `yaml:"admin_channel"`
	AdminSlackIDs     []string `yaml:"admin_slack_ids"`
	IgnoredTests      []string `yaml:"ignored_tests"`
}

func isUserID(id string) bool    { return len(id) > 0 && (id[0] == 'U' || id[0] == 'W') }
func isChannelID(id string) bool { return len(id) > 0 && (id[0] == 'C' || id[0] == 'G') }

func (c *Config) Validate() error {
	var errs []string

	if c.Company == "" {
		errs = append(errs, "company: required")
	}
	if len(c.EmployeeTypes) == 0 {
		errs = append(errs, "employee_types: required (e.g. [employee, contractor])")
	}

	if c.HelpChannel == "" {
		errs = append(errs, "help_channel: required")
	} else if !isChannelID(c.HelpChannel) {
		errs = append(errs, fmt.Sprintf("help_channel: %q must be a Slack channel ID (starts with C or G)", c.HelpChannel))
	}
	if c.AdminChannel == "" {
		errs = append(errs, "admin_channel: required")
	} else if !isChannelID(c.AdminChannel) {
		errs = append(errs, fmt.Sprintf("admin_channel: %q must be a Slack channel ID (starts with C or G)", c.AdminChannel))
	}
	if c.ComplianceChannel != "" && !isChannelID(c.ComplianceChannel) {
		errs = append(errs, fmt.Sprintf("compliance_channel: %q must be a Slack channel ID (starts with C or G)", c.ComplianceChannel))
	}

	if len(c.AdminSlackIDs) == 0 {
		errs = append(errs, "admin_slack_ids: required (at least one user ID)")
	}
	for i, id := range c.AdminSlackIDs {
		if !isUserID(id) {
			errs = append(errs, fmt.Sprintf("admin_slack_ids[%d]: %q must be a Slack user ID (starts with U or W)", i, id))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("config validation failed:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

// Load reads and parses a config.yaml file.
func Load(path string) (*Config, error) {
	f, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(f, &cfg); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return &cfg, nil
}
