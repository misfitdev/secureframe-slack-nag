package nag

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/config"
	"github.com/misfitdev/secureframe-slack-nag/internal/notify"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
)

const (
	urgentThreshold  = 96 * time.Hour     // escalate to compliance channel
	warningThreshold = 7 * 24 * time.Hour // include in compliance report
)

type personIssues struct {
	user         secureframe.User
	tasksPending bool
}

type testWithOwner struct {
	test         secureframe.Test
	ownerName    string
	ownerSlackID string // "" if the owner could not be resolved in Slack
	timeLeft     time.Duration
	hasDue       bool
}

// Options configures a Run.
type Options struct {
	Config   *config.Config
	SF       Fetcher
	Notifier Sender
	DryRun   bool
	Verbose  bool
	Targets  map[string]bool // subset of {users, tests}
	Outputs  map[string]bool // subset of {dm, channel, admin}
}

// Run fetches Secureframe state and sends the configured Slack notifications.
func Run(opts Options) error {
	cfg := opts.Config

	if len(opts.Targets) == 0 {
		log.Println("--target none: nothing to do")
		return nil
	}

	if opts.DryRun {
		log.Println("[dry-run] no notifications will be made")
	}

	var failures int

	// --- Fetch data ---
	// Users are always fetched: they drive personnel reminders and resolve test
	// owners to Slack IDs.

	log.Println("fetching users from Secureframe...")
	allUsers, err := opts.SF.Users(cfg.EmployeeTypes, opts.Verbose)
	if err != nil {
		return fmt.Errorf("fetching users: %w", err)
	}
	log.Printf("found %d active in-scope user(s)", len(allUsers))

	var atRiskTests []secureframe.Test
	if opts.Targets["tests"] {
		log.Println("fetching at-risk tests from Secureframe...")
		atRiskTests, err = opts.SF.AtRiskTests(opts.Verbose)
		if err != nil {
			return fmt.Errorf("fetching tests: %w", err)
		}
		log.Printf("found %d at-risk/failing test(s)", len(atRiskTests))
	}

	notifier := opts.Notifier

	// adminAlerts collects all issues that need admin attention.
	// Sent as a single batched channel post + DM at the end of the run.
	var adminAlerts []string

	// nameToEmail maps a Secureframe user's full name to their email, so a test's
	// owner_name (a display string) can be resolved to a Slack ID for DMs.
	nameToEmail := make(map[string]string, len(allUsers))
	for _, u := range allUsers {
		a := u.Attributes
		nameToEmail[strings.ToLower(a.FirstName+" "+a.LastName)] = a.Email
	}

	// --- Aggregate personnel task issues ---

	issuesByEmail := make(map[string]*personIssues)
	if opts.Targets["users"] {
		for _, u := range allUsers {
			a := u.Attributes
			if a.PersonnelStatus != "all_tasks_completed" {
				issuesByEmail[a.Email] = &personIssues{user: u, tasksPending: true}
			}
		}
	}

	ignoredTests := make(map[string]bool, len(cfg.IgnoredTests))
	for _, id := range cfg.IgnoredTests {
		ignoredTests[id] = true
	}

	// --- Match at-risk tests to owners ---
	// Each actionable test carries its owner's Slack ID (resolved once per owner)
	// so the owner can be DMed. Unresolvable owners stay in the run (admin summary
	// and channel escalation) with an empty Slack ID and an admin alert.
	ownerSlackID := make(map[string]string) // lower(ownerName) -> Slack ID, "" if unresolved

	var actionableTests []testWithOwner
	if opts.Targets["tests"] {
		for _, t := range atRiskTests {
			if ignoredTests[t.ID] {
				continue
			}
			ownerName := strings.TrimSpace(t.Attributes.OwnerName)
			if ownerName == "" {
				continue
			}
			tl, hd := t.Urgency()
			if tl > warningThreshold {
				continue
			}

			// Resolve the owner only when DMs are an enabled output.
			key := strings.ToLower(ownerName)
			sid, seen := ownerSlackID[key]
			if !seen && opts.Outputs["dm"] {
				var err error
				sid, err = notify.ResolveOwner(notifier, nameToEmail, ownerName)
				if err != nil {
					log.Printf("[warn] could not resolve test owner %q in Slack: %v", ownerName, err)
					adminAlerts = append(adminAlerts, fmt.Sprintf("Test owner %q could not be resolved in Slack — no DM sent for their at-risk test(s).", ownerName))
				}
				ownerSlackID[key] = sid // cache the result (sid is "" on failure) to avoid re-resolving
			}

			actionableTests = append(actionableTests, testWithOwner{
				test:         t,
				ownerName:    ownerName,
				ownerSlackID: sid,
				timeLeft:     tl,
				hasDue:       hd,
			})
		}
	}

	// --- Dry-run summary ---

	if opts.DryRun {
		printSummary(issuesByEmail, actionableTests, adminAlerts, cfg.ComplianceChannel)
	}

	// --- Send notifications ---

	// Personnel with incomplete tasks: DM the person (when dm output is enabled)
	// and list them in the admin summary.
	var personnelLines []string
	for _, email := range sortedKeys(issuesByEmail) {
		p := issuesByEmail[email]
		a := p.user.Attributes
		name := a.FirstName + " " + a.LastName
		personnelLines = append(personnelLines, fmt.Sprintf("%s — incomplete tasks", name))

		if !opts.Outputs["dm"] {
			continue
		}
		slackID, err := notify.ResolvePerson(notifier, email, name)
		if err != nil {
			log.Printf("[warn] could not resolve %s (%s) in Slack: %v", name, email, err)
			adminAlerts = append(adminAlerts, fmt.Sprintf("Could not DM task reminder to %s: not found in Slack workspace.", name))
			failures++
			continue
		}
		if err := notifier.DM(slackID, email, buildTasksMessage(a.FirstName, cfg.HelpChannel)); err != nil {
			log.Printf("task DM failed for %s: %v", email, err)
			failures++
		}
	}

	// At-risk tests: group by owner, DM each owner, escalate urgent to compliance
	// channel, and summarize for admin.
	type ownerBatch struct {
		name    string
		slackID string
		tests   []testWithOwner
	}
	ownerOrder := make([]string, 0, len(actionableTests))
	byOwner := make(map[string]*ownerBatch)
	for _, item := range actionableTests {
		if _, exists := byOwner[item.ownerName]; !exists {
			ownerOrder = append(ownerOrder, item.ownerName)
			byOwner[item.ownerName] = &ownerBatch{name: item.ownerName, slackID: item.ownerSlackID}
		}
		byOwner[item.ownerName].tests = append(byOwner[item.ownerName].tests, item)
	}

	var testLines []string
	for _, ownerName := range ownerOrder {
		batch := byOwner[ownerName]

		var breached, urgent, warning []testWithOwner
		for _, item := range batch.tests {
			switch {
			case item.timeLeft <= 0:
				breached = append(breached, item)
			case item.timeLeft <= urgentThreshold:
				urgent = append(urgent, item)
			default:
				warning = append(warning, item)
			}
		}

		for _, item := range batch.tests {
			a := item.test.Attributes
			var tier string
			switch {
			case item.timeLeft <= 0:
				tier = "OVERDUE"
			case item.timeLeft <= urgentThreshold:
				tier = fmt.Sprintf("urgent, %s remaining", formatDuration(item.timeLeft))
			default:
				tier = fmt.Sprintf("at risk, %s remaining", formatDuration(item.timeLeft))
			}
			testLines = append(testLines, fmt.Sprintf("%s (owner: %s)%s — %s", a.Title, ownerName, formatFrameworks(a.FrameworkKeys), tier))
		}

		// DM the owner a single summary of all their at-risk tests.
		if opts.Outputs["dm"] && batch.slackID != "" {
			msg := buildOwnerTestSummary(strings.SplitN(batch.name, " ", 2)[0], breached, urgent, warning, cfg.HelpChannel)
			if err := notifier.DM(batch.slackID, batch.name, msg); err != nil {
				log.Printf("test DM failed for %s: %v", batch.name, err)
				failures++
			}
		}

		// Breach and urgent escalation: post to compliance channel.
		escalate := append(breached, urgent...)
		if opts.Outputs["channel"] && len(escalate) > 0 {
			if cfg.ComplianceChannel != "" {
				for _, item := range escalate {
					a := item.test.Attributes
					alert := buildComplianceChannelAlert(a.Title, batch.name, a.FrameworkKeys, item.timeLeft, item.hasDue)
					if err := notifier.PostChannel(cfg.ComplianceChannel, alert); err != nil {
						log.Printf("compliance channel post failed: %v", err)
						failures++
					}
				}
			} else {
				titles := make([]string, len(escalate))
				for i, item := range escalate {
					titles[i] = fmt.Sprintf("%q", item.test.Attributes.Title)
				}
				adminAlerts = append(adminAlerts, fmt.Sprintf("compliance_channel not set in config; escalation skipped for %s: %s", batch.name, strings.Join(titles, ", ")))
			}
		}
	}

	// Post compliance summary to admin channel + admin DMs.
	var reportSections []string
	if len(personnelLines) > 0 {
		lines := make([]string, len(personnelLines))
		for i, s := range personnelLines {
			lines[i] = "• " + s
		}
		reportSections = append(reportSections, fmt.Sprintf("*Personnel compliance issues (%d):*\n%s", len(personnelLines), strings.Join(lines, "\n")))
	}
	if len(testLines) > 0 {
		lines := make([]string, len(testLines))
		for i, s := range testLines {
			lines[i] = "• " + s
		}
		reportSections = append(reportSections, fmt.Sprintf("*At-risk tests (%d):*\n%s", len(testLines), strings.Join(lines, "\n")))
	}
	if opts.Outputs["admin"] && len(reportSections) > 0 {
		report := strings.Join(reportSections, "\n\n")
		if err := notifier.PostChannel(cfg.AdminChannel, report); err != nil {
			log.Printf("compliance summary channel post failed: %v", err)
			failures++
		}
		for _, sid := range cfg.AdminSlackIDs {
			if err := notifier.DM(sid, sid, report); err != nil {
				log.Printf("compliance summary admin DM failed for %s: %v", sid, err)
				failures++
			}
		}
	}

	// --- Send batched admin alerts ---
	if opts.Outputs["admin"] && len(adminAlerts) > 0 {
		adminMention := ""
		if len(cfg.AdminSlackIDs) > 0 {
			mentions := make([]string, len(cfg.AdminSlackIDs))
			for i, id := range cfg.AdminSlackIDs {
				mentions[i] = fmt.Sprintf("<@%s>", id)
			}
			adminMention = strings.Join(mentions, " ") + " "
		}

		lines := make([]string, len(adminAlerts))
		for i, a := range adminAlerts {
			lines[i] = "• " + a
		}
		body := strings.Join(lines, "\n\n")

		channelMsg := adminMention + "compliance bot run requires attention:\n\n" + body
		if err := notifier.PostChannel(cfg.AdminChannel, channelMsg); err != nil {
			log.Printf("admin channel post failed: %v", err)
			failures++
		}

		dmBody := "Compliance bot run requires attention:\n\n" + body
		for _, sid := range cfg.AdminSlackIDs {
			if err := notifier.DM(sid, sid, dmBody); err != nil {
				log.Printf("admin DM failed for %s: %v", sid, err)
				failures++
			}
		}
	}

	if failures > 0 {
		return fmt.Errorf("%d action(s) failed", failures)
	}
	return nil
}

func printSummary(issuesByEmail map[string]*personIssues, tests []testWithOwner, adminAlerts []string, complianceChannel string) {
	log.Println("=== DRY RUN SUMMARY ===")

	if len(issuesByEmail) == 0 {
		log.Println("PERSONNEL: none with issues")
	} else {
		log.Println("PERSONNEL:")
		for _, email := range sortedKeys(issuesByEmail) {
			p := issuesByEmail[email]
			a := p.user.Attributes
			name := a.FirstName + " " + a.LastName
			log.Printf("  %-30s  tasks=pending", name)
		}
	}

	if len(tests) == 0 {
		log.Println("AT-RISK TESTS: none")
	} else {
		log.Println("AT-RISK TESTS:")
		for _, item := range tests {
			a := item.test.Attributes
			var tier string
			switch {
			case a.HealthStatus == "fail":
				tier = "FAIL → compliance channel"
			default:
				age := ""
				if a.FirstFailedAt != nil {
					age = fmt.Sprintf(", %s old", formatDuration(time.Since(*a.FirstFailedAt)))
				}
				tier = fmt.Sprintf("at risk%s", age)
			}
			log.Printf("  %-35q  owner=%-25s  %s", a.Title, item.ownerName, tier)
		}
	}

	if len(adminAlerts) == 0 {
		log.Println("ADMIN ALERTS: none")
	} else {
		log.Println("ADMIN ALERTS (will batch to channel + DM):")
		for _, a := range adminAlerts {
			log.Printf("  • %s", a)
		}
	}

	log.Println("=== END SUMMARY ===")
}

func sortedKeys(m map[string]*personIssues) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
