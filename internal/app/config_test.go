package app

import (
	"testing"
)

func validConfig() config {
	return config{
		HelpChannel:       "C0AL6F66DK3",
		ComplianceChannel: "C05MAE4JD5F",
		AdminChannel:      "C0AGS4XLG8K",
		AdminEmails:       []string{"admin@example.com"},
	}
}

func TestConfigValidate_Happy(t *testing.T) {
	c := validConfig()
	if err := c.validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	// compliance_channel is optional; an empty value still validates.
	c.ComplianceChannel = ""
	if err := c.validate(); err != nil {
		t.Fatalf("empty compliance_channel should be allowed: %v", err)
	}
}

func TestComplianceEscalationsDefaultEnabled(t *testing.T) {
	if !validConfig().complianceEscalationsEnabled() {
		t.Fatal("omitting compliance_escalations should preserve enabled behavior")
	}
	enabled := true
	c := validConfig()
	c.ComplianceEscalations = &enabled
	if !c.complianceEscalationsEnabled() {
		t.Fatal("compliance_escalations: true should enable escalation posts")
	}
	disabled := false
	c.ComplianceEscalations = &disabled
	if c.complianceEscalationsEnabled() {
		t.Fatal("compliance_escalations: false should disable escalation posts")
	}
}

func TestConfigValidate_Rejects(t *testing.T) {
	cases := map[string]func(*config){
		"missing help_channel":                func(c *config) { c.HelpChannel = "" },
		"help_channel not a channel ID":       func(c *config) { c.HelpChannel = "U123" },
		"missing admin_channel":               func(c *config) { c.AdminChannel = "" },
		"compliance_channel not a channel ID": func(c *config) { c.ComplianceChannel = "U123" },
		"no admin_emails":                     func(c *config) { c.AdminEmails = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := validConfig()
			mutate(&c)
			if err := c.validate(); err == nil {
				t.Errorf("expected validation failure")
			}
		})
	}
}

func TestIsChannelID(t *testing.T) {
	if !isChannelID("C123") || !isChannelID("G123") {
		t.Error("C/G prefixes should be channel IDs")
	}
	for _, id := range []string{"U123", "", "C 123", "C123>", "c123"} {
		if isChannelID(id) {
			t.Errorf("invalid channel ID accepted: %q", id)
		}
	}
}
