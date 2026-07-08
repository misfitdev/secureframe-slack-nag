package nag

import "github.com/misfitdev/secureframe-slack-nag/internal/secureframe"

// Fetcher retrieves Secureframe state. Satisfied by *secureframe.Client.
type Fetcher interface {
	Users(employeeTypes []string, verbose bool) ([]secureframe.User, error)
	AtRiskTests(verbose bool) ([]secureframe.Test, error)
}

// Sender delivers Slack notifications and resolves people to user IDs.
// Satisfied by *notify.Notifier.
type Sender interface {
	ResolveEmail(email string) (string, error)
	ResolveByName(name string) (string, error)
	DM(slackID, label, msg string) error
	PostChannel(channel, msg string) error
}
