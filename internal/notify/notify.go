package notify

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

// Notifier sends Slack DMs and channel posts and resolves people to user IDs.
type Notifier struct {
	api      *slack.Client
	dryRun   bool
	nameToID map[string]string // Slack workspace directory, built lazily on first ResolveByName
}

func New(token string, dryRun bool) *Notifier {
	return &Notifier{
		api:    slack.New(token, slack.OptionHTTPClient(&http.Client{Timeout: 30 * time.Second})),
		dryRun: dryRun,
	}
}

// ResolveEmail returns the Slack user ID for an email (users.lookupByEmail).
func (n *Notifier) ResolveEmail(email string) (string, error) {
	u, err := n.api.GetUserByEmail(email)
	if err != nil {
		return "", err
	}
	return u.ID, nil
}

// ResolveByName returns the Slack user ID matching a real or display name. The
// workspace directory (users.list) is fetched once and cached for the run.
func (n *Notifier) ResolveByName(name string) (string, error) {
	if n.nameToID == nil {
		users, err := n.api.GetUsers()
		if err != nil {
			return "", fmt.Errorf("fetching Slack users: %w", err)
		}
		n.nameToID = make(map[string]string, len(users))
		for _, u := range users {
			if u.Deleted || u.IsBot {
				continue
			}
			if rn := strings.ToLower(strings.TrimSpace(u.RealName)); rn != "" {
				n.nameToID[rn] = u.ID
			}
			if dn := strings.ToLower(strings.TrimSpace(u.Profile.DisplayName)); dn != "" {
				n.nameToID[dn] = u.ID
			}
		}
	}
	id, ok := n.nameToID[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return "", fmt.Errorf("no Slack user found with name %q", name)
	}
	return id, nil
}

func (n *Notifier) DM(slackID, label, msg string) error {
	if n.dryRun {
		log.Printf("[dry-run] would DM %s (%s):\n---\n%s\n---", label, slackID, msg)
		return nil
	}
	_, _, err := n.api.PostMessage(slackID, slack.MsgOptionText(msg, false))
	if err != nil {
		return fmt.Errorf("DM to %s: %w", label, err)
	}
	log.Printf("sent DM to %s (%s)", label, slackID)
	return nil
}

func (n *Notifier) PostChannel(channel, msg string) error {
	if n.dryRun {
		log.Printf("[dry-run] would post to %s:\n---\n%s\n---", channel, msg)
		return nil
	}
	_, _, err := n.api.PostMessage(channel, slack.MsgOptionText(msg, false))
	if err != nil {
		return fmt.Errorf("post to %s: %w", channel, err)
	}
	log.Printf("posted to %s", channel)
	return nil
}
