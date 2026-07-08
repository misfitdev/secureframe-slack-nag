package config

import "testing"

func validConfig() Config {
	return Config{
		Company:           "Acme Inc",
		EmployeeTypes:     []string{"employee", "contractor"},
		HelpChannel:       "C0000000000",
		ComplianceChannel: "C0000000001",
		AdminChannel:      "C0000000002",
		AdminSlackIDs:     []string{"U0000000000"},
	}
}

func TestConfigValidate_Happy(t *testing.T) {
	c := validConfig()
	if err := c.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	// compliance_channel is optional; an empty value still validates.
	c.ComplianceChannel = ""
	if err := c.Validate(); err != nil {
		t.Fatalf("empty compliance_channel should be allowed: %v", err)
	}
}

func TestIDHelpers(t *testing.T) {
	if !isUserID("U123") || !isUserID("W123") {
		t.Error("U/W prefixes should be user IDs")
	}
	if isUserID("C123") || isUserID("") {
		t.Error("channel/empty should not be user IDs")
	}
	if !isChannelID("C123") || !isChannelID("G123") {
		t.Error("C/G prefixes should be channel IDs")
	}
	if isChannelID("U123") || isChannelID("") {
		t.Error("user/empty should not be channel IDs")
	}
}
