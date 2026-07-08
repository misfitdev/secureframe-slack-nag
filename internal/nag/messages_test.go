package nag

import (
	"strings"
	"testing"
	"time"
)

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
	msg := buildTasksMessage("Alice", "C0000000000")
	for _, want := range []string{"Hi Alice", "https://app.secureframe.com/onboard/employee", "<#C0000000000>"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
}

// testItem builds a testWithOwner with just the fields the message builders read.
func testItem(id, title string) testWithOwner {
	var tw testWithOwner
	tw.test.ID = id
	tw.test.Attributes.Title = title
	return tw
}

func TestBuildOwnerTestSummary_AllGroups(t *testing.T) {
	msg := buildOwnerTestSummary(
		"Alex",
		[]testWithOwner{testItem("b1", "Breached Test")},
		[]testWithOwner{testItem("u1", "Urgent Test")},
		[]testWithOwner{testItem("w1", "AtRisk Test")},
		"C123",
	)
	for _, want := range []string{
		"Hi Alex,", "In breach", "Urgent", "At risk",
		"Breached Test", "Urgent Test", "AtRisk Test",
		"https://app.secureframe.com/tests/b1/overview", "<#C123>",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("summary missing %q:\n%s", want, msg)
		}
	}
}

func TestBuildOwnerTestSummary_OmitsEmptyGroups(t *testing.T) {
	msg := buildOwnerTestSummary(
		"Alex",
		nil,
		nil,
		[]testWithOwner{testItem("w1", "AtRisk Test")},
		"C123",
	)
	if !strings.Contains(msg, "At risk") {
		t.Errorf("expected the At risk group:\n%s", msg)
	}
	if strings.Contains(msg, "In breach") || strings.Contains(msg, "Urgent") {
		t.Errorf("empty groups should be omitted:\n%s", msg)
	}
}

func TestBuildComplianceChannelAlert(t *testing.T) {
	withDue := buildComplianceChannelAlert("Some Test", "Alex DeWitt", []string{"soc2_alpha"}, 48*time.Hour, true)
	for _, want := range []string{`"Some Test"`, "Alex DeWitt", "[SOC 2]", "2d remaining"} {
		if !strings.Contains(withDue, want) {
			t.Errorf("alert missing %q:\n%s", want, withDue)
		}
	}

	// No due date: the remaining-time clause is dropped.
	noDue := buildComplianceChannelAlert("Some Test", "Alex DeWitt", nil, 48*time.Hour, false)
	if strings.Contains(noDue, "remaining") {
		t.Errorf("no-due-date alert should omit remaining time:\n%s", noDue)
	}
}
