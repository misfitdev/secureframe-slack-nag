package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

func renderReminder(t *testing.T, reminder personalComplianceReminder, channel string, now time.Time) string {
	t.Helper()
	set, err := templates.Load("")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := buildPersonalComplianceMessage(set.PersonalReminder, reminder, channel, now)
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

func TestPersonalReminderKeepsWholeTestsWithinSlackLimit(t *testing.T) {
	var reminder personalComplianceReminder
	for i := range 160 {
		item := testItem(fmt.Sprintf("test-%03d", i), fmt.Sprintf("Access review %03d", i))
		item.test.Attributes.RecommendedAction = strings.Repeat("a", 240)
		reminder.tests = append(reminder.tests, item)
	}
	msg := renderReminder(t, reminder, "CHELP", time.Now())
	if utf8.RuneCountInString(msg) > slackTextLimit || !strings.Contains(msg, "/test-000/remediation") ||
		strings.Contains(msg, "/test-159/remediation") || !strings.Contains(msg, "more in Secureframe") ||
		!strings.Contains(msg, "<#CHELP>") {
		t.Fatalf("oversized reminder was not reduced at a test boundary, length %d", utf8.RuneCountInString(msg))
	}
}

func TestPersonalReminderTruncatesOversizedTaskList(t *testing.T) {
	var reminder personalComplianceReminder
	for i := range 200 {
		var task secureframe.Task
		task.Attributes.Title = fmt.Sprintf("task-%03d %s", i, strings.Repeat("a", 300))
		reminder.tasks = append(reminder.tasks, task)
	}
	msg := renderReminder(t, reminder, "CHELP", time.Now())
	if utf8.RuneCountInString(msg) > slackTextLimit || !strings.Contains(msg, "task-000") ||
		strings.Contains(msg, "task-199") || !strings.Contains(msg, "more tasks in Secureframe") {
		t.Fatalf("oversized task list was not reduced at a task boundary, length %d", utf8.RuneCountInString(msg))
	}
}

func TestPersonalReminderTruncatesOversizedPolicyList(t *testing.T) {
	var names []string
	for i := range 200 {
		names = append(names, fmt.Sprintf("policy-%03d %s", i, strings.Repeat("a", 300)))
	}
	msg := renderReminder(t, personalComplianceReminder{
		signatures: &policySignatureReminder{names: names},
	}, "CHELP", time.Now())
	if utf8.RuneCountInString(msg) > slackTextLimit || !strings.Contains(msg, "policy-000") ||
		strings.Contains(msg, "policy-199") || !strings.Contains(msg, "more policies in Secureframe") {
		t.Fatalf("oversized policy list was not reduced at a policy boundary, length %d", utf8.RuneCountInString(msg))
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "OVERDUE"},
		{-3 * time.Hour, "OVERDUE"},
		{5 * time.Hour, "5h"},
		{23 * time.Hour, "23h"},
		{24 * time.Hour, "1d"},
		{48 * time.Hour, "2d"},
		{49 * time.Hour, "2d 1h"},
		{5 * 24 * time.Hour, "5d"},
	}
	for _, c := range cases {
		if got := formatDuration(c.d); got != c.want {
			t.Errorf("formatDuration(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestFormatFrameworks(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want string
	}{
		{"empty", nil, ""},
		{"known key mapped", []string{"soc2_alpha"}, " [SOC 2]"},
		{"duplicates collapse", []string{"soc2_alpha", "soc2"}, " [SOC 2]"},
		{"multiple", []string{"soc2_alpha", "hipaa"}, " [SOC 2, HIPAA]"},
		{"unknown key passes through", []string{"weird_key"}, " [weird_key]"},
	}
	for _, c := range cases {
		if got := formatFrameworks(c.keys); got != c.want {
			t.Errorf("%s: formatFrameworks(%v) = %q, want %q", c.name, c.keys, got, c.want)
		}
	}
}

func TestBuildTasksMessage(t *testing.T) {
	now := time.Date(2026, 11, 26, 16, 0, 0, 0, time.UTC)
	tomorrow := now.Add(24 * time.Hour)
	var overdue, upcoming secureframe.Task
	overdue.Attributes.Title, overdue.Attributes.Overdue = "Complete security training", true
	upcoming.Attributes.Title, upcoming.Attributes.DueAt, upcoming.Attributes.Overdue = "Submit equipment inventory", &tomorrow, true
	msg := renderReminder(t, personalComplianceReminder{
		name: "Nitin Example", tasks: []secureframe.Task{upcoming, overdue},
		signatures: &policySignatureReminder{task: upcoming, names: []string{"Code of Conduct", "Acceptable Use Policy"}},
		tests:      []testWithOwner{testItem("test-id", "Evidence review")},
	}, "C0AL6F66DK3", now)
	for _, want := range []string{
		"Greetings! 👋\n\nOne or more personal compliance issues have been identified that need your attention. Please review them as soon as you’re able.",
		"*Your Secureframe tasks (4)*",
		"• Complete security training · Overdue", "• Submit equipment inventory · Due",
		"• *Sign your assigned policies* · Due", "– Code of Conduct\n  – Acceptable Use Policy",
		"*Secureframe tests you own (1)*",
		slackDate(tomorrow), "<https://app.secureframe.com/onboard/employee|Open your tasks in Secureframe>",
		"If you have any questions, ask in <#C0AL6F66DK3>.\n\nThanks! 👍",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	if strings.Count(strings.ToLower(msg), "please") != 1 {
		t.Errorf("repeated 'please':\n%s", msg)
	}
}

// testItem builds a testWithOwner with just the fields the message builders read.
func testItem(id, title string) testWithOwner {
	var tw testWithOwner
	tw.test.ID = id
	tw.test.Attributes.Title = title
	return tw
}

func TestBuildOwnerTestSummary_ListsEveryTest(t *testing.T) {
	msg := renderReminder(t, personalComplianceReminder{
		name: "Tucker", tests: []testWithOwner{testItem("t1", "First Test"), testItem("t2", "Second Test")},
	}, "C123", time.Now())
	for _, want := range []string{
		"Greetings! 👋", "First Test", "Second Test",
		"https://app.secureframe.com/tests/t1/remediation",
		"https://app.secureframe.com/tests/t2/remediation",
		"<#C123>",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("summary missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "Your Secureframe tasks") {
		t.Errorf("empty sections should be omitted:\n%s", msg)
	}
}

func TestPersonalMessageLabelsEachTest(t *testing.T) {
	failing := testItem("t1", "Failing Test")
	failing.test.Attributes.HealthStatus = "fail"
	failing.test.Attributes.RecommendedAction = "Upload the updated review."

	pastDue := testItem("t2", "Past Deadline")
	pastDue.test.Attributes.HealthStatus = "at_risk"
	pastDue.hasDue = true
	pastDue.timeLeft = -time.Hour
	past := time.Date(2026, 11, 26, 16, 0, 0, 0, time.UTC)
	pastDue.test.Attributes.NextDueDate = &past

	upcoming := testItem("t3", "Future Deadline")
	upcoming.test.Attributes.HealthStatus = "at_risk"
	upcoming.hasDue = true
	upcoming.timeLeft = 48 * time.Hour
	upcomingDate := past.Add(48 * time.Hour)
	upcoming.test.Attributes.NextDueDate = &upcomingDate

	noDeadline := testItem("t4", "No Deadline")
	noDeadline.test.Attributes.HealthStatus = "at_risk"

	msg := renderReminder(t, personalComplianceReminder{
		name: "Tucker", tests: []testWithOwner{failing, pastDue, upcoming, noDeadline},
	}, "C123", time.Now())
	for _, want := range []string{
		"Failing Test> · Failing · No deadline listed",
		"Next step · Upload the updated review.",
		"Past Deadline> · Overdue · Deadline passed",
		"Future Deadline> · At risk · Due",
		"2d remaining",
		"No Deadline> · At risk · No deadline listed",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("test summary missing %q:\n%s", want, msg)
		}
	}
}

func TestBuildComplianceChannelAlert(t *testing.T) {
	set, err := templates.Load("")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)
	item := testItem("t1", "Some Test")
	item.ownerName = "Tucker DeWitt"
	item.hasDue, item.timeLeft = true, 48*time.Hour
	item.test.Attributes.FrameworkKeys = []string{"soc2_alpha"}
	item.test.Attributes.NextDueDate = &due
	withDue, err := templates.Text(set.ComplianceAlert, describeTest(item))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"*Secureframe · At risk*", "t1/remediation|Some Test>", "Owner · Tucker DeWitt", "[SOC 2]", slackDate(due), "2d remaining"} {
		if !strings.Contains(withDue, want) {
			t.Errorf("alert missing %q:\n%s", want, withDue)
		}
	}

	item.hasDue = false
	item.test.Attributes.HealthStatus = "fail"
	noDue, err := templates.Text(set.ComplianceAlert, describeTest(item))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(noDue, "remaining") || !strings.Contains(noDue, "No deadline listed") || !strings.Contains(noDue, "*Secureframe · Failing*") {
		t.Errorf("incorrect no-deadline failure alert:\n%s", noDue)
	}
}
