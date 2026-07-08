package nag

import (
	"fmt"
	"strings"
	"time"
)

func fmtChannel(ch string) string {
	return "<#" + ch + ">"
}

// buildTasksMessage is the DM to a person with incomplete Secureframe tasks
// (e.g. annual security training).
func buildTasksMessage(firstName, helpChannel string) string {
	return fmt.Sprintf(`Hi %s — you have incomplete compliance tasks in Secureframe. Please take a few minutes to complete them.

https://app.secureframe.com/onboard/employee

Questions? Ask in %s.`, firstName, fmtChannel(helpChannel))
}

// buildOwnerTestSummary produces a single DM covering all at-risk tests for one owner.
func buildOwnerTestSummary(firstName string, breached, urgent, warning []testWithOwner, helpChannel string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Hi %s,\n\nYou have compliance tests that need your attention:\n", firstName)

	writeGroup := func(label string, items []testWithOwner) {
		if len(items) == 0 {
			return
		}
		sb.WriteString("\n*" + label + "*\n")
		for _, item := range items {
			a := item.test.Attributes
			sb.WriteString(fmt.Sprintf("• <https://app.secureframe.com/tests/%s/overview|%s>\n", item.test.ID, a.Title))
		}
	}

	writeGroup("In breach — immediate action required", breached)
	writeGroup("Urgent — action needed within 4 days", urgent)
	writeGroup("At risk", warning)

	fmt.Fprintf(&sb, "\nQuestions? Ask in %s.", fmtChannel(helpChannel))
	return sb.String()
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

func buildComplianceChannelAlert(testTitle, ownerName string, frameworks []string, timeLeft time.Duration, hasDueDate bool) string {
	timeStr := ""
	if hasDueDate {
		timeStr = fmt.Sprintf(", %s remaining", formatDuration(timeLeft))
	}
	return fmt.Sprintf(`Compliance alert%s: "%s" (owned by %s) needs urgent attention%s.`, formatFrameworks(frameworks), testTitle, ownerName, timeStr)
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "OVERDUE"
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
