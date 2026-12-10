package report

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/misfitdev/secureframe-slack-nag/internal/testutil"
)

func TestReportLinksTestOwners(t *testing.T) {
	people := NewPeople("https://example.slack.com", map[string]string{"person@example.com": "UMEMBER"})
	people.AddName("Person Example", "UMEMBER")
	parts := people.linkText("Encryption check (owner: Person Example)", "At-risk tests")
	if len(parts) != 3 || parts[1] != (reportPart{Text: "Person Example", URL: "https://example.slack.com/team/UMEMBER"}) {
		t.Fatalf("test owner was not linked: %+v", parts)
	}
}

func TestSlackProfileFallbackUsesExactArchivedEmail(t *testing.T) {
	httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "slack.com" || req.URL.Path != "/api/users.list" {
			t.Fatalf("unexpected Slack request: %s", req.URL)
		}
		body := `{"ok":true,"members":[
			{"id":"UARCHIVED","deleted":true,"profile":{"email":"former@example.com"}},
			{"id":"UNOTREQUESTED","profile":{"email":"other@example.com"}}
		]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	people := NewPeople("https://example.slack.com", nil)
	if err := people.AddMissingSlackProfiles(httpClient, "slack-token", "Former employee — former@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := people.emailURL("former@example.com"); got != "https://example.slack.com/team/UARCHIVED" {
		t.Fatalf("archived profile URL = %q", got)
	}
	if got := people.emailURL("other@example.com"); got != "" {
		t.Fatalf("unrelated Slack profile retained: %q", got)
	}
}

func TestSlackProfileFallbackResolvesKnownPersonnelEmail(t *testing.T) {
	httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"ok":true,"members":[
			{"id":"UALEX","real_name":"Alex Example","profile":{"email":"alex@example.com"}}
		]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	people := NewPeople("https://example.slack.com", nil)
	people.AddName("Alex Example", "")
	people.AddEmail("alex@example.com", "")
	if err := people.AddMissingSlackProfiles(httpClient, "slack-token", "Alex Example — overdue training"); err != nil {
		t.Fatal(err)
	}
	parts := people.linkText("Alex Example — overdue training", "Personnel compliance issues")
	if len(parts) != 3 || parts[1] != (reportPart{Text: "Alex Example", URL: "https://example.slack.com/team/UALEX"}) {
		t.Fatalf("known personnel email did not resolve the named profile: %+v", parts)
	}
}

func TestAddNameIgnoresUnresolvedPlaceholderButPreservesAmbiguity(t *testing.T) {
	people := NewPeople("https://example.slack.com", nil)
	people.AddName("Alex Example", "")
	people.AddName("Alex Example", "UALEX")
	if got := people.labelURL("Alex Example"); got != "https://example.slack.com/team/UALEX" {
		t.Fatalf("resolved name after placeholder = %q", got)
	}
	people.AddName("Alex Example", "UOTHER")
	if got := people.labelURL("Alex Example"); got != "" {
		t.Fatalf("ambiguous name retained profile URL %q", got)
	}
}
