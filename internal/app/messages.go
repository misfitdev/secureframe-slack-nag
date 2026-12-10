package app

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
	"github.com/misfitdev/secureframe-slack-nag/internal/slacknotify"
	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

const (
	// Leave room for admin mentions on the first digest post.
	adminMessageLimit = 3800
	slackTextLimit    = 40_000
)

func prepareDigestContinuation(continuation string) (string, error) {
	if continuation != "" {
		continuation += "\n\n"
	}
	if utf8.RuneCountInString(continuation) >= adminMessageLimit {
		return "", fmt.Errorf("digest continuation header must be shorter than %d characters including the separator", adminMessageLimit)
	}
	return continuation, nil
}

func splitAdminReport(report, continuation string) []string {
	var parts []string
	var header string
	for utf8.RuneCountInString(report)+utf8.RuneCountInString(header) > adminMessageLimit {
		width := adminMessageLimit - utf8.RuneCountInString(header)
		prefix := string([]rune(report)[:width])
		if sectionBreak := strings.LastIndex(prefix, "\n\n"); sectionBreak > 0 && sectionBreak+len(header) > adminMessageLimit/3 {
			prefix = prefix[:sectionBreak]
		} else if lineBreak := strings.LastIndexByte(prefix, '\n'); lineBreak > 0 {
			prefix = prefix[:lineBreak]
		}
		parts = append(parts, header+prefix)
		report = strings.TrimLeft(report[len(prefix):], "\n")
		header = continuation
	}
	return append(parts, header+report)
}

type policySignatureReminder struct {
	task  secureframe.Task
	names []string
}

type personalComplianceReminder struct {
	name       string
	tasks      []secureframe.Task
	signatures *policySignatureReminder
	tests      []testWithOwner
}

type taskLine struct {
	Title  string
	Timing string
}

type signatureLines struct {
	Timing string
	Names  []string
}

type testLine struct {
	Link       string
	Frameworks string
	Owner      string
	Status     string
	Timing     string
	Action     string
}

func describeTest(item testWithOwner) testLine {
	return testLine{
		Link:       testLink(item.test),
		Frameworks: formatFrameworks(item.test.Attributes.FrameworkKeys),
		Owner:      item.ownerName,
		Status:     testStatus(item),
		Timing:     testTiming(item, true),
		Action:     testAction(item.test),
	}
}

func buildPersonalComplianceMessage(t *template.Template, reminder personalComplianceReminder, helpChannel string, now time.Time) (string, error) {
	data := struct {
		Recipient         string
		HelpChannel       string
		PersonalCount     int
		Tasks             []taskLine
		OmittedTasks      int
		Signatures        *signatureLines
		OmittedSignatures int
		OwnedTests        []testLine
		OwnedTestCount    int
		OmittedOwnedTests int
	}{
		Recipient:      reminder.name,
		HelpChannel:    helpChannel,
		PersonalCount:  len(reminder.tasks),
		OwnedTestCount: len(reminder.tests),
	}

	ordered := slices.Clone(reminder.tasks)
	slices.SortStableFunc(ordered, func(a, b secureframe.Task) int { return compareTaskDeadlines(a, b, now) })
	for _, task := range ordered {
		data.Tasks = append(data.Tasks, taskLine{Title: task.Attributes.Title, Timing: taskDeadlineLabel(task, now)})
	}
	if reminder.signatures != nil {
		data.Signatures = &signatureLines{
			Timing: taskDeadlineLabel(reminder.signatures.task, now),
			Names:  reminder.signatures.names,
		}
		data.PersonalCount += max(1, len(reminder.signatures.names))
	}
	for _, item := range reminder.tests {
		data.OwnedTests = append(data.OwnedTests, describeTest(item))
	}
	message, err := templates.Text(t, data)
	if err != nil || utf8.RuneCountInString(message) <= slackTextLimit {
		return message, err
	}

	// Preserve the highest-priority entries in each section. Tests are reduced
	// first, followed by policy names and personnel tasks, so every generated DM
	// remains deliverable even when any source collection is unusually large.
	fitPrefix := func(total int, setCount func(int)) (string, bool, error) {
		var best string
		for low, high := 0, total; low <= high; {
			count := low + (high-low)/2
			setCount(count)
			candidate, err := templates.Text(t, data)
			if err != nil {
				return "", false, err
			}
			if utf8.RuneCountInString(candidate) > slackTextLimit {
				high = count - 1
			} else {
				best = candidate
				low = count + 1
			}
		}
		if best != "" {
			return best, true, nil
		}
		setCount(0)
		return "", false, nil
	}

	ownedTests := slices.Clone(data.OwnedTests)
	if len(ownedTests) > 0 {
		if best, ok, err := fitPrefix(len(ownedTests), func(count int) {
			data.OwnedTests = ownedTests[:count]
			data.OmittedOwnedTests = len(ownedTests) - count
		}); err != nil || ok {
			return best, err
		}
	}

	if data.Signatures != nil && len(data.Signatures.Names) > 0 {
		names := slices.Clone(data.Signatures.Names)
		if best, ok, err := fitPrefix(len(names), func(count int) {
			data.Signatures.Names = names[:count]
			data.OmittedSignatures = len(names) - count
		}); err != nil || ok {
			return best, err
		}
	}

	tasks := slices.Clone(data.Tasks)
	if len(tasks) > 0 {
		if best, ok, err := fitPrefix(len(tasks), func(count int) {
			data.Tasks = tasks[:count]
			data.OmittedTasks = len(tasks) - count
		}); err != nil || ok {
			return best, err
		}
	}
	return "", fmt.Errorf("personal reminder exceeds Slack's %d-character limit without list entries", slackTextLimit)
}

func taskIsOverdue(task secureframe.Task, now time.Time) bool {
	if due := task.Attributes.DueAt; due != nil {
		return !due.After(now)
	}
	return task.Attributes.Overdue
}

// The explicit deadline takes precedence when Secureframe's overdue flag
// disagrees with the date it supplies.
func taskDeadlineLabel(task secureframe.Task, now time.Time) string {
	if task.Attributes.DueAt == nil {
		if taskIsOverdue(task, now) {
			return "Overdue"
		}
		return ""
	}
	label := "Due"
	if taskIsOverdue(task, now) {
		label = "Was due"
	}
	return label + " " + slackDate(*task.Attributes.DueAt)
}

func compareTaskDeadlines(a, b secureframe.Task, now time.Time) int {
	aLate, bLate := taskIsOverdue(a, now), taskIsOverdue(b, now)
	if aLate != bLate {
		if aLate {
			return -1
		}
		return 1
	}
	left, right := a.Attributes.DueAt, b.Attributes.DueAt
	switch {
	case left != nil && right != nil:
		if order := left.Compare(*right); order != 0 {
			return order
		}
	case left == nil && right != nil:
		return 1
	case right == nil && left != nil:
		return -1
	}
	return strings.Compare(a.Attributes.Title, b.Attributes.Title)
}

func slackDate(date time.Time) string {
	return fmt.Sprintf("<!date^%d^{date_short_pretty} at {time}|%s>", date.Unix(), date.UTC().Format("Jan 2, 2006 at 15:04 UTC"))
}

func testStatus(item testWithOwner) string {
	if item.test.Attributes.HealthStatus == "fail" {
		return "Failing"
	}
	if item.hasDue && item.timeLeft <= 0 {
		return "Overdue"
	}
	return "At risk"
}

func testTiming(item testWithOwner, localize bool) string {
	if !item.hasDue {
		return "No deadline listed"
	}
	label := "Due"
	if item.timeLeft <= 0 {
		label = "Deadline passed"
	}
	deadline, ok := item.test.Deadline()
	if !ok {
		return label
	}
	if localize {
		timing := label + " " + slackDate(deadline)
		if item.timeLeft > 0 {
			timing += " · " + formatDuration(item.timeLeft) + " remaining"
		}
		return timing
	}
	return label + " " + deadline.UTC().Format("Jan 2, 2006 at 15:04 UTC")
}

func testLink(test secureframe.Test) string {
	return fmt.Sprintf("<%s|%s>", testURL(test.ID), slacknotify.Text(test.Attributes.Title))
}

func testURL(testID string) string {
	return fmt.Sprintf("https://app.secureframe.com/tests/%s/remediation", url.PathEscape(testID))
}

func testAction(test secureframe.Test) string {
	action := strings.Join(strings.Fields(test.Attributes.RecommendedAction), " ")
	if len(action) > 240 || strings.ContainsAny(action, "<>") {
		return ""
	}
	return slacknotify.Text(action)
}

// frameworkNames maps Secureframe internal keys to human-readable display names.
var frameworkNames = map[string]string{
	"soc2_alpha": "SOC 2",
	"soc2":       "SOC 2",
	"hipaa":      "HIPAA",
	"gdpr":       "GDPR",
	"iso27001":   "ISO 27001",
	"pci_dss":    "PCI DSS",
}

// formatFrameworks converts a slice of Secureframe framework keys to a
// deduplicated, human-readable bracketed string, e.g. "[SOC 2, HIPAA]".
// Returns an empty string when keys is empty.
func formatFrameworks(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	seen := make(map[string]bool, len(keys))
	var names []string
	for _, k := range keys {
		display := k
		if d, ok := frameworkNames[k]; ok {
			display = d
		}
		if !seen[display] {
			names = append(names, display)
			seen[display] = true
		}
	}
	return " [" + strings.Join(names, ", ") + "]"
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "OVERDUE"
	}
	if d < time.Hour {
		return "under 1 hour"
	}
	hours := int(d.Hours())
	if hours < 24 {
		return fmt.Sprintf("%dh", hours)
	}
	days := hours / 24
	remaining := hours % 24
	if remaining == 0 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dd %dh", days, remaining)
}

func policySignatureAction(policies []string) string {
	if len(policies) == 0 {
		return "Sign the policies assigned to you in Secureframe"
	}
	return "Sign " + slacknotify.Text(strings.Join(policies, ", "))
}
