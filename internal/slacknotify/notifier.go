package slacknotify

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

const (
	maxSendAttempts = 4
	// chat.postMessage sustains roughly one message per second before 429s.
	minSendInterval = 1100 * time.Millisecond
)

type Notifier struct {
	api                 *slack.Client
	dryRun              bool
	lastSend            time.Time
	previewOrder        []string
	previewDestinations map[string][]string
}

func New(httpClient *http.Client, token string, dryRun bool) *Notifier {
	return &Notifier{
		api:                 slack.New(token, slack.OptionHTTPClient(httpClient)),
		dryRun:              dryRun,
		previewDestinations: make(map[string][]string),
	}
}

func (n *Notifier) queuePreview(destination, msg string) {
	if _, exists := n.previewDestinations[msg]; !exists {
		n.previewOrder = append(n.previewOrder, msg)
	}
	n.previewDestinations[msg] = append(n.previewDestinations[msg], destination)
}

func (n *Notifier) PrintPreview() {
	if len(n.previewOrder) == 0 {
		log.Println("[dry-run] no Slack messages for the selected outputs")
	}
	for _, msg := range n.previewOrder {
		log.Printf("[dry-run] %s\n%s", strings.Join(n.previewDestinations[msg], ", "), msg)
	}
}

// pace blocks until minSendInterval has elapsed since the previous send.
func (n *Notifier) pace() {
	if !n.lastSend.IsZero() {
		if elapsed := time.Since(n.lastSend); elapsed < minSendInterval {
			time.Sleep(minSendInterval - elapsed)
		}
	}
	n.lastSend = time.Now()
}

// post sends msg to channel, honouring Slack's Retry-After on 429. The retry
// policy is kept here so delivery attempts remain bounded and observable.
func (n *Notifier) post(channel, label, msg string) error {
	var err error
	for attempt := 1; attempt <= maxSendAttempts; attempt++ {
		n.pace()
		if _, _, err = n.api.PostMessage(channel, slack.MsgOptionText(msg, false),
			slack.MsgOptionDisableLinkUnfurl(), slack.MsgOptionDisableMediaUnfurl()); err == nil {
			return nil
		}
		var rl *slack.RateLimitedError
		if !errors.As(err, &rl) {
			return err
		}
		if attempt == maxSendAttempts {
			break
		}
		log.Printf("rate limited sending to %s; retrying in %s (attempt %d/%d)", label, rl.RetryAfter, attempt, maxSendAttempts)
		time.Sleep(rl.RetryAfter)
	}
	return fmt.Errorf("giving up after %d attempts: %w", maxSendAttempts, err)
}

func (n *Notifier) DM(slackID, label, msg string) error {
	if n.dryRun {
		destination := "DM " + label
		if label != slackID {
			destination += " (" + slackID + ")"
		}
		n.queuePreview(destination, msg)
		return nil
	}
	if err := n.post(slackID, label, msg); err != nil {
		return fmt.Errorf("DM to %s: %w", label, err)
	}
	log.Printf("sent DM to %s (%s)", label, slackID)
	return nil
}

func (n *Notifier) PostChannel(channel, msg string) error {
	return n.PostChannelWithMentions(channel, msg, "")
}

func (n *Notifier) PostChannelWithMentions(channel, msg, mentions string) error {
	if n.dryRun {
		destination := "channel " + channel
		if mentions != "" {
			destination += " (mentions " + mentions + ")"
		}
		n.queuePreview(destination, msg)
		return nil
	}
	if mentions != "" {
		msg = mentions + "\n" + msg
	}
	if err := n.post(channel, channel, msg); err != nil {
		return fmt.Errorf("post to %s: %w", channel, err)
	}
	log.Printf("posted to %s", channel)
	return nil
}
