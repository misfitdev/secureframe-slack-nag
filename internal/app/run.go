package app

import (
	"flag"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/report"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
	"github.com/misfitdev/secureframe-slack-nag/internal/slacknotify"
	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

const (
	urgentThreshold  = 96 * time.Hour     // deadline this close escalates to the compliance channel
	warningThreshold = 7 * 24 * time.Hour // deadline this close includes the test in DMs and the report
)

type personIssues struct {
	user  secureframe.User
	tasks []secureframe.Task
}

type testWithOwner struct {
	test         secureframe.Test
	ownerName    string
	ownerSlackID string // "" if the owner could not be resolved in Slack
	timeLeft     time.Duration
	hasDue       bool
}

// testEscalates reports whether a test warrants a compliance-channel post:
// failing outright, or within the urgent window of its deadline.
func testEscalates(item testWithOwner) bool {
	return item.test.Attributes.HealthStatus == "fail" || (item.hasDue && item.timeLeft <= urgentThreshold)
}

func Run() error {
	return run(flag.CommandLine, os.Args[1:], &http.Client{Timeout: 30 * time.Second}, &http.Client{Timeout: 30 * time.Second})
}

func run(flags *flag.FlagSet, args []string, httpClient, slackHTTPClient *http.Client) error {
	var (
		configPath          = flags.String("config", "config.yaml", "Path to config file")
		dryRun              = flags.Bool("dry-run", true, "Preview only: no notifications")
		verbose             = flags.Bool("verbose", false, "Log every record returned from Secureframe")
		target              = flags.String("target", "all", "Resources to process: all | none | comma list of users,tests")
		output              = flags.String("output", "all", "Notification paths: all | none | comma list of dm,channel,admin")
		htmlReport          = flags.String("html-report", "", "Write a standalone compliance report to this path")
		templateDir         = flags.String("template-dir", "", "Directory of optional output template overrides")
		skipPolicyReminders = flags.Bool("skip-policy-reminders", false, "Skip policy-signature evidence, reminders, and summary findings")
	)
	flags.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: secureframe-fixup [flags]\n\n")
		flags.VisitAll(func(f *flag.Flag) {
			fmt.Fprintf(os.Stderr, "  --%-20s %s\n", f.Name, f.Usage)
			if f.DefValue != "" && f.DefValue != "false" {
				fmt.Fprintf(os.Stderr, "  %-22s (default: %s)\n", "", f.DefValue)
			}
		})
	}
	if err := flags.Parse(args); err != nil {
		return err
	}

	accessKey := os.Getenv("SECUREFRAME_ACCESS_KEY")
	secretKey := os.Getenv("SECUREFRAME_SECRET_KEY")
	slackToken := os.Getenv("SLACK_BOT_TOKEN")

	targets, err := parseSet(*target, []string{"users", "tests"})
	if err != nil {
		return fmt.Errorf("--target: %w", err)
	}
	outputs, err := parseSet(*output, []string{"dm", "channel", "admin"})
	if err != nil {
		return fmt.Errorf("--output: %w", err)
	}
	if len(targets) == 0 {
		log.Println("--target none: nothing to do")
		return nil
	}
	needsSlackAccounts := outputs["admin"] || outputs["dm"]
	if (targets["users"] || targets["tests"] || needsSlackAccounts) && (accessKey == "" || secretKey == "") {
		return fmt.Errorf("SECUREFRAME_ACCESS_KEY and SECUREFRAME_SECRET_KEY must be set")
	}
	if !*dryRun && (needsSlackAccounts || (outputs["channel"] && targets["tests"])) && slackToken == "" {
		return fmt.Errorf("SLACK_BOT_TOKEN must be set")
	}

	// --- Load config ---

	cfg, err := loadConfig(*configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	outputTemplates, err := templates.Load(*templateDir)
	if err != nil {
		return err
	}
	digestContinuation, err := prepareDigestContinuation(outputTemplates.DigestContinuation)
	if err != nil {
		return err
	}
	log.Printf("loaded config from %s", *configPath)

	if *dryRun {
		log.Println("[dry-run] no notifications will be made")
	}

	secureframeClient := secureframe.NewClient(httpClient, accessKey, secretKey)

	var failures int

	var adminAlerts []string
	var scores report.Scores
	recordFailure := func(message string, err error) {
		log.Printf("%s: %v", message, err)
		adminAlerts = append(adminAlerts, message+". See job logs.")
		failures++
	}

	var allUsers []secureframe.User
	usersAvailable := true
	if targets["users"] || targets["tests"] {
		log.Println("fetching users from Secureframe...")
		allUsers, err = secureframeClient.ActiveUsers(*verbose)
		if err != nil {
			usersAvailable = false
			recordFailure("Secureframe personnel unavailable", err)
		} else {
			log.Printf("found %d active in-scope user(s)", len(allUsers))
		}
	}

	var incompleteTasks []secureframe.Task
	if targets["users"] && usersAvailable {
		log.Println("fetching incomplete tasks from Secureframe...")
		incompleteTasks, err = secureframeClient.IncompleteTasks(*verbose)
		if err != nil {
			recordFailure("Secureframe personnel tasks unavailable", err)
		} else {
			log.Printf("found %d incomplete task(s)", len(incompleteTasks))
		}
	}

	var slackAccounts []secureframe.UserAccount
	slackAccountsAvailable := true
	wantProfileLinks := *htmlReport != "" && cfg.SlackWorkspaceURL != "" && accessKey != "" && secretKey != ""
	if needsSlackAccounts || wantProfileLinks {
		log.Println("fetching Slack user accounts from Secureframe...")
		slackAccounts, err = secureframeClient.UserAccounts(*verbose)
		if err != nil {
			slackAccountsAvailable = false
			if needsSlackAccounts {
				recordFailure("Could not load Secureframe Slack accounts for personal reminders and admin mentions", err)
			} else {
				log.Printf("Slack profile links unavailable: %v", err)
			}
		} else {
			log.Printf("found %d Slack user account(s)", len(slackAccounts))
		}
	}
	canDM := outputs["dm"] && slackAccountsAvailable

	userIDToSlackID := make(map[string]string)
	for _, ua := range slackAccounts {
		if ua.Attributes.VendorName == "Slack" && slacknotify.ValidMemberID(ua.Attributes.ThirdPartyID) {
			if ua.Relationships.CompanyUser.Data.ID != "" {
				userIDToSlackID[ua.Relationships.CompanyUser.Data.ID] = ua.Attributes.ThirdPartyID
				if *verbose {
					log.Printf("[verbose] mapped user %s to Slack ID %s", ua.Relationships.CompanyUser.Data.ID, ua.Attributes.ThirdPartyID)
				}
			}
		}
	}
	nameToUserID := uniqueUserIDsByName(allUsers)

	emailToSlackID := make(map[string]string)
	for _, ua := range slackAccounts {
		if ua.Attributes.VendorName == "Slack" && slacknotify.ValidMemberID(ua.Attributes.ThirdPartyID) && ua.Attributes.Email != "" {
			emailToSlackID[slacknotify.NormalizeEmail(ua.Attributes.Email)] = ua.Attributes.ThirdPartyID
		}
	}
	userCountByEmail := make(map[string]int)
	for _, user := range allUsers {
		if email := slacknotify.NormalizeEmail(user.Attributes.Email); email != "" {
			userCountByEmail[email]++
		}
	}
	personEmailToSlackID := maps.Clone(emailToSlackID)
	ambiguousUserEmails := make(map[string]bool)
	for email, count := range userCountByEmail {
		if count > 1 {
			delete(personEmailToSlackID, email)
			ambiguousUserEmails[email] = true
		}
	}

	var adminSlackIDs []string
	if outputs["admin"] && slackAccountsAvailable {
		for _, email := range cfg.AdminEmails {
			sid, ok := emailToSlackID[slacknotify.NormalizeEmail(email)]
			if !ok {
				return fmt.Errorf("admin email %s not found in Slack accounts - cannot continue without admin Slack access", email)
			}
			adminSlackIDs = append(adminSlackIDs, sid)
		}
		log.Printf("resolved %d admin(s) to Slack IDs", len(adminSlackIDs))
	}

	userTasks := make(map[string][]secureframe.Task)
	pendingPolicyUsers := make(map[string]bool)
	policyReminders := make(map[string]secureframe.Task)
	inScopeUserIDs := make(map[string]bool)
	for _, user := range allUsers {
		inScopeUserIDs[user.ID] = true
	}
	now := time.Now()
	for _, t := range incompleteTasks {
		ownerID := t.Attributes.OwnerID
		if ownerID == "" {
			continue
		}
		if t.Attributes.TaskType == secureframe.PolicyAcknowledgementTask {
			if *skipPolicyReminders {
				continue
			}
			if inScopeUserIDs[ownerID] {
				pendingPolicyUsers[ownerID] = true
				if previous, exists := policyReminders[ownerID]; t.ReminderDue(now) &&
					(!exists || compareTaskDeadlines(t, previous, now) < 0) {
					policyReminders[ownerID] = t
				}
			}
		} else {
			userTasks[ownerID] = append(userTasks[ownerID], t)
		}
	}

	var atRiskTests []secureframe.Test
	if targets["tests"] {
		log.Println("fetching at-risk tests from Secureframe...")
		atRiskTests, err = secureframeClient.AtRiskTests(*verbose)
		if err != nil {
			recordFailure("Secureframe at-risk tests unavailable", err)
		} else {
			log.Printf("found %d at-risk/failing test(s)", len(atRiskTests))
		}
	}

	var namedPolicies map[string][]string
	scoreTests := *htmlReport != "" && targets["tests"]
	checkPolicySignatures := targets["users"] && usersAvailable && !*skipPolicyReminders
	var testScores secureframe.TestScores
	if scoreTests || checkPolicySignatures {
		testScores, err = secureframeClient.TestScores()
		if err != nil {
			recordFailure("Secureframe evaluated tests unavailable", err)
		}
		if checkPolicySignatures {
			testIDs := slices.Clone(testScores.PolicyAckTestIDs)
			for _, test := range atRiskTests {
				a := test.Attributes
				if test.ID != "" && secureframe.IsPolicyAcknowledgementTest(a.Title, a.Category, a.HealthStatus) && !slices.Contains(testIDs, test.ID) {
					testIDs = append(testIDs, test.ID)
				}
			}
			var unavailable int
			namedPolicies, unavailable = secureframeClient.FindUnsignedPolicies(testIDs, allUsers)
			if unavailable > 0 {
				noun := "tests"
				if unavailable == 1 {
					noun = "test"
				}
				message := fmt.Sprintf("Policy signature evidence unavailable for %d acknowledgement %s", unavailable, noun)
				recordFailure(message, fmt.Errorf("%d evidence export(s) could not be collected", unavailable))
			}
		}
	}
	if *htmlReport != "" && (targets["users"] || targets["tests"]) {
		area := report.Area{Name: "Secureframe compliance"}
		if targets["users"] {
			area.Checks = append(area.Checks, report.Check{
				Name: "Personnel tasks completed", Unit: "in-scope people with a recorded task status", Score: report.PersonnelScore(allUsers),
			})
		}
		if targets["tests"] {
			area.Checks = append(area.Checks, report.Check{
				Name: "Passing Secureframe tests", Unit: "evaluated, enabled tests", Score: testScores.Overall,
			})
			scores.AddSecureframeTestBreakdown(testScores)
		}
		scores.Areas = append(scores.Areas, area)
	}

	// --- Build Slack notifier ---

	notifier := slacknotify.New(slackHTTPClient, slackToken, *dryRun)

	issuesByUserID := make(map[string]*personIssues)
	if targets["users"] {
		for _, u := range allUsers {
			tasks := userTasks[u.ID]
			if _, hasPolicyReminder := policyReminders[u.ID]; len(tasks) > 0 || hasPolicyReminder {
				issuesByUserID[u.ID] = &personIssues{user: u, tasks: tasks}
			}
		}
	}

	// --- Match at-risk tests to owners ---

	var actionableTests []testWithOwner
	if targets["tests"] {
		for _, t := range atRiskTests {
			ownerName := strings.TrimSpace(t.Attributes.OwnerName)
			if ownerName == "" {
				continue
			}
			tl, hd := t.Urgency()
			if tl > warningThreshold {
				continue
			}

			sid := resolveOwnerSlackID(t, userIDToSlackID, nameToUserID)
			if sid == "" && canDM {
				log.Printf("[warn] could not resolve test owner %q to Slack ID", ownerName)
				adminAlerts = append(adminAlerts, fmt.Sprintf("Test owner %q could not be resolved to Slack — no DM sent for their at-risk test(s).", ownerName))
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
	testOrder := []string{"Failing", "Overdue", "At risk"}
	slices.SortStableFunc(actionableTests, func(a, b testWithOwner) int {
		priority := slices.Index(testOrder, testStatus(a)) - slices.Index(testOrder, testStatus(b))
		if priority != 0 {
			return priority
		}
		switch {
		case a.hasDue && !b.hasDue, a.hasDue && b.hasDue && a.timeLeft < b.timeLeft:
			return -1
		case !a.hasDue && b.hasDue, a.hasDue && b.hasDue && a.timeLeft > b.timeLeft:
			return 1
		default:
			return strings.Compare(a.test.Attributes.Title, b.test.Attributes.Title)
		}
	})

	// --- Send notifications ---

	people := buildReportPeople(cfg.SlackWorkspaceURL, personEmailToSlackID, userIDToSlackID, ambiguousUserEmails, allUsers, actionableTests)
	reminders := make(map[string]*personalComplianceReminder)
	personReminder := func(slackID, name string) *personalComplianceReminder {
		if reminders[slackID] == nil {
			reminders[slackID] = &personalComplianceReminder{name: name}
		}
		return reminders[slackID]
	}

	var personnelLines []string
	for _, userID := range sortedKeys(issuesByUserID) {
		p := issuesByUserID[userID]
		a := p.user.Attributes
		email := slacknotify.NormalizeEmail(a.Email)
		name := strings.TrimSpace(a.FirstName + " " + a.LastName)
		if name == "" {
			name = email
		}
		if len(p.tasks) > 0 {
			titles := make([]string, 0, len(p.tasks))
			for _, task := range p.tasks {
				title := slacknotify.Text(task.Attributes.Title)
				if taskIsOverdue(task, now) {
					title += " (overdue)"
				}
				titles = append(titles, title)
			}
			personnelLines = append(personnelLines, slacknotify.Text(name)+" — "+strings.Join(titles, ", "))
		}

		if !canDM {
			continue
		}
		sid := userIDToSlackID[p.user.ID]
		if sid == "" && !ambiguousUserEmails[email] {
			sid = people.MemberID(email)
		}
		if sid == "" {
			if userCountByEmail[email] > 1 {
				log.Printf("[warn] could not resolve %s: email %s belongs to multiple Secureframe users", name, email)
				adminAlerts = append(adminAlerts, fmt.Sprintf("Could not DM task reminder to %s: shared email %s is ambiguous.", name, email))
			} else {
				log.Printf("[warn] could not resolve %s (%s) to Slack ID", name, email)
				adminAlerts = append(adminAlerts, fmt.Sprintf("Could not DM task reminder to %s: no Slack user account found.", name))
			}
			continue
		}
		reminder := personReminder(sid, name)
		reminder.tasks = append(reminder.tasks, p.tasks...)
		if task, ok := policyReminders[p.user.ID]; ok {
			if reminder.signatures == nil {
				reminder.signatures = &policySignatureReminder{task: task, names: slices.Clone(namedPolicies[p.user.ID])}
			} else {
				if compareTaskDeadlines(task, reminder.signatures.task, now) < 0 {
					reminder.signatures.task = task
				}
				names := append(reminder.signatures.names, namedPolicies[p.user.ID]...)
				slices.Sort(names)
				reminder.signatures.names = slices.Compact(names)
			}
		}
	}

	var policyLines []string
	for _, user := range allUsers {
		if !pendingPolicyUsers[user.ID] && len(namedPolicies[user.ID]) == 0 {
			continue
		}
		a := user.Attributes
		name := strings.TrimSpace(a.FirstName + " " + a.LastName)
		if name == "" {
			name = a.Email
		}
		action := policySignatureAction(namedPolicies[user.ID])
		if len(namedPolicies[user.ID]) == 0 {
			action = "Assigned policies need signatures. <https://app.secureframe.com/personnel|Check Personnel for policy names>"
		}
		policyLines = append(policyLines, slacknotify.Text(name)+" — "+action)
	}
	sort.Strings(policyLines)

	var testLines []string
	for _, item := range actionableTests {
		a := item.test.Attributes
		line := fmt.Sprintf("%s (owner: %s)%s — %s · %s", testLink(item.test), slacknotify.Text(item.ownerName),
			formatFrameworks(a.FrameworkKeys), testStatus(item), testTiming(item, false))
		testLines = append(testLines, line)
		if canDM && item.ownerSlackID != "" {
			reminder := personReminder(item.ownerSlackID, item.ownerName)
			reminder.tests = append(reminder.tests, item)
		}
		if !cfg.complianceEscalationsEnabled() || !outputs["channel"] || !testEscalates(item) {
			continue
		}
		if cfg.ComplianceChannel == "" {
			adminAlerts = append(adminAlerts, fmt.Sprintf("Compliance channel is unset. Escalation skipped for %s’s test %q.", slacknotify.Text(item.ownerName), slacknotify.Text(a.Title)))
			continue
		}
		message, err := templates.Text(outputTemplates.ComplianceAlert, describeTest(item))
		if err == nil {
			err = notifier.PostChannel(cfg.ComplianceChannel, message)
		}
		if err != nil {
			recordFailure("Could not deliver the compliance escalation for "+testLink(item.test), err)
		}
	}

	if canDM {
		for _, sid := range slices.Sorted(maps.Keys(reminders)) {
			reminder := reminders[sid]
			message, err := buildPersonalComplianceMessage(outputTemplates.PersonalReminder, *reminder, cfg.HelpChannel, now)
			if err == nil {
				err = notifier.DM(sid, reminder.name, message)
			}
			if err != nil {
				recordFailure("Could not deliver the compliance DM for "+slacknotify.Text(reminder.name), err)
			}
		}
	}

	// Post the daily compliance report to the admin channel.
	bullets := func(items []string) string {
		lines := make([]string, len(items))
		for i, s := range items {
			lines[i] = "• " + s
		}
		return strings.Join(lines, "\n")
	}
	var adminSections []string
	if len(personnelLines) > 0 {
		adminSections = append(adminSections, fmt.Sprintf("*Personnel compliance issues (%d):*\n%s", len(personnelLines), bullets(personnelLines)))
	}
	if len(policyLines) > 0 {
		adminSections = append(adminSections, fmt.Sprintf("*Policy signatures needed (%d):*\n%s", len(policyLines), bullets(policyLines)))
	}
	if len(testLines) > 0 {
		adminSections = append(adminSections, fmt.Sprintf("*At-risk tests (%d):*\n%s", len(testLines), bullets(testLines)))
	}
	if len(adminAlerts) > 0 {
		adminSections = append(adminSections, "*Needs attention:*\n"+bullets(adminAlerts))
	}
	adminReport := strings.Join(adminSections, "\n\n")
	var reportArtifactURL string
	if *htmlReport != "" {
		if err := people.AddMissingSlackProfiles(slackHTTPClient, slackToken, adminReport); err != nil {
			log.Printf("Slack directory fallback unavailable: %v", err)
		}
		if err := report.WriteHTML(outputTemplates.Dashboard, *htmlReport, adminReport, "Secureframe", scores, people, time.Now()); err != nil {
			log.Printf("writing HTML compliance report: %v", err)
			failures++
		} else {
			log.Printf("HTML compliance report: %s", *htmlReport)
			reportArtifactURL = report.GitLabArtifactURL(os.Getenv("CI_JOB_URL"), os.Getenv("CI_PROJECT_DIR"), *htmlReport)
		}
	}
	var dailyReport string
	if outputs["admin"] || (*dryRun && len(outputs) == 0) {
		dailyReport, err = report.SlackDigest(outputTemplates.DailyDigest, adminReport, reportArtifactURL)
		if err != nil {
			log.Printf("daily compliance report failed: %v", err)
			failures++
		}
	}
	if outputs["admin"] && dailyReport != "" {
		reports := splitAdminReport(dailyReport, digestContinuation)
		var mentionsText string
		if len(adminAlerts) > 0 && len(adminSlackIDs) > 0 {
			mentions := make([]string, len(adminSlackIDs))
			for i, id := range adminSlackIDs {
				mentions[i] = fmt.Sprintf("<@%s>", id)
			}
			mentionsText = strings.Join(mentions, " ")
		}
		for i, report := range reports {
			var mentions string
			if i == 0 {
				mentions = mentionsText
			}
			if err := notifier.PostChannelWithMentions(cfg.AdminChannel, report, mentions); err != nil {
				log.Printf("admin channel post failed: %v", err)
				failures++
			}
		}
	}

	if *dryRun {
		if len(outputs) == 0 && dailyReport != "" {
			fmt.Println(dailyReport)
		} else {
			notifier.PrintPreview()
		}
	}

	if failures > 0 {
		return fmt.Errorf("%d action(s) failed", failures)
	}
	return nil
}

func uniqueUserIDsByName(users []secureframe.User) map[string]string {
	ids := make(map[string]string)
	for _, user := range users {
		name := strings.TrimSpace(user.Attributes.FirstName + " " + user.Attributes.LastName)
		if name == "" {
			continue
		}
		if previous, exists := ids[name]; !exists {
			ids[name] = user.ID
		} else if previous != user.ID {
			ids[name] = ""
		}
	}
	return ids
}

// Resolve a test's owner by relationship, then by an unambiguous full name.
func resolveOwnerSlackID(t secureframe.Test, userIDToSlackID, uniqueNameToUserID map[string]string) string {
	if ownerID := t.Relationships.Owner.Data.ID; ownerID != "" {
		if sid := userIDToSlackID[ownerID]; sid != "" {
			return sid
		}
	}
	return userIDToSlackID[uniqueNameToUserID[strings.TrimSpace(t.Attributes.OwnerName)]]
}

// parseSet parses an --target/--output value into a set of allowed keys.
// "all" (the default) selects every key, "none" selects nothing, and any other
// value is a comma list validated against valid.
func parseSet(value string, valid []string) (map[string]bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "all":
		m := make(map[string]bool, len(valid))
		for _, k := range valid {
			m[k] = true
		}
		return m, nil
	case "none":
		return map[string]bool{}, nil
	}
	allowed := make(map[string]bool, len(valid))
	for _, k := range valid {
		allowed[k] = true
	}
	m := map[string]bool{}
	for _, part := range strings.Split(value, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if !allowed[p] {
			return nil, fmt.Errorf("unknown value %q (valid: %s, or all|none)", part, strings.Join(valid, ", "))
		}
		m[p] = true
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("select at least one of %s, or use none", strings.Join(valid, ", "))
	}
	return m, nil
}

func sortedKeys(m map[string]*personIssues) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
