package report

import (
	"strings"
	"testing"

	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

func TestDailySlackDigestKeepsFullDetailsViaArtifact(t *testing.T) {
	raw := "*Personnel compliance issues (5):*\n" +
		"• Person A\n• Person B\n• Person C\n• Person D\n• Person E\n\n" +
		"*At-risk tests (1):*\n• Access review (owner: Person F) — Failing\n\n" +
		"*Policy signatures needed (1):*\n• Person F — Sign Code of Conduct"
	const artifact = "https://gitlab.example.com/team/tools/-/jobs/42/artifacts/file/secureframe-fixup/compliance-report.html"
	set, err := templates.Load("")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := SlackDigest(set.DailyDigest, raw, artifact)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"*Daily compliance report*", "<" + artifact + "|Open the full compliance report>",
		"Sign Code of Conduct", "*Secureframe controls needing action · 1 test*",
		"*Secureframe task reminders · 5 people*", "_1 more in the full report._",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("digest missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "Person E") ||
		strings.Index(msg, "*Secureframe controls needing action") > strings.Index(msg, "*Secureframe task reminders") {
		t.Fatalf("digest repeats full detail or hides priority:\n%s", msg)
	}
	local, err := SlackDigest(set.DailyDigest, raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(local, "Person E") || !strings.Contains(local, "Access review") {
		t.Fatalf("digest without artifact lost findings:\n%s", local)
	}
}
