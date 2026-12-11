package app

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/misfitdev/secureframe-slack-nag/internal/report"
)

var slackChannelID = regexp.MustCompile(`^[CG][A-Z0-9]+$`)

// config is the parsed structure of config.yaml.
type config struct {
	HelpChannel           string   `yaml:"help_channel"`
	ComplianceChannel     string   `yaml:"compliance_channel"`
	ComplianceEscalations *bool    `yaml:"compliance_escalations"`
	AdminChannel          string   `yaml:"admin_channel"`
	AdminEmails           []string `yaml:"admin_emails"`
	SlackWorkspaceURL     string   `yaml:"slack_workspace_url"`
}

func isChannelID(id string) bool { return slackChannelID.MatchString(id) }

func (c config) complianceEscalationsEnabled() bool {
	return c.ComplianceEscalations == nil || *c.ComplianceEscalations
}

func (c *config) validate() error {
	var errs []string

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

	if len(c.AdminEmails) == 0 {
		errs = append(errs, "admin_emails: required (at least one email)")
	}
	if c.SlackWorkspaceURL != "" && !report.ValidSlackWorkspace(c.SlackWorkspaceURL) {
		errs = append(errs, "slack_workspace_url: must be an HTTPS Slack workspace origin")
	}
	if len(errs) > 0 {
		return fmt.Errorf("config validation failed:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

func loadConfig(path string) (*config, error) {
	f, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var cfg config
	if err := yaml.Unmarshal(f, &cfg); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return &cfg, nil
}
