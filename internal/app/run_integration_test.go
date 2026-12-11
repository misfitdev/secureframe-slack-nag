package app

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/misfitdev/secureframe-slack-nag/internal/testutil"
)

func TestRunReportsSecureframeOutage(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "")

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
admin_channel: CADMIN
admin_emails: [admin@example.com]
`), 0600); err != nil {
		t.Fatal(err)
	}
	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	var logged bytes.Buffer
	log.SetOutput(&logged)
	client := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host+req.URL.Path != "api.secureframe.com/users" &&
			req.URL.Host+req.URL.Path != "api.secureframe.com/user_accounts" {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(`{"error":"unavailable"}`))}, nil
	})}
	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	reportPath := filepath.Join(dir, "report.html")
	args := []string{"--config", configPath, "--target", "users", "--output", "admin,dm", "--html-report", reportPath}
	if err := run(flags, args, client, client); err == nil {
		t.Fatal("expected a failed collection to produce a nonzero run status")
	}
	if !strings.Contains(logged.String(), "[dry-run] channel CADMIN") ||
		!strings.Contains(logged.String(), "Secureframe personnel unavailable") ||
		strings.Contains(logged.String(), "[dry-run] DM ") {
		t.Fatalf("expected an admin alert and no personal DMs:\n%s", &logged)
	}
	artifact, err := os.ReadFile(reportPath)
	if err != nil || !bytes.Contains(artifact, []byte("Secureframe personnel unavailable")) {
		t.Fatalf("expected the outage alert in the HTML artifact: %v", err)
	}
}

func TestRunFailsWhenPolicyEvidenceIsUnavailable(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "")

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
admin_channel: CADMIN
admin_emails: [admin@example.com]
`), 0600); err != nil {
		t.Fatal(err)
	}
	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	var logged bytes.Buffer
	log.SetOutput(&logged)

	client := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		var body string
		switch req.URL.Path {
		case "/users":
			body = `{"data":[{"id":"U1","attributes":{"email":"user@example.com","first_name":"Alex","last_name":"Example"}}],"meta":{"total":1}}`
		case "/tasks":
			body = `{"data":[],"meta":{"total":0}}`
		case "/tests":
			body = `{"data":[{"id":"policy-test","attributes":{"enabled":true,"health_status":"fail","resource_category":"Policy","title":"Acknowledgement of policies"}}],"meta":{"total":1}}`
		case "/tests/policy-test/exports":
			status = http.StatusInternalServerError
			body = `{"error":"unavailable"}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	err := run(flags, []string{"--config", configPath, "--target", "users", "--output", "none"}, client, client)
	if err == nil {
		t.Fatal("expected unavailable policy evidence to produce a nonzero run status")
	}
	if !strings.Contains(logged.String(), "Policy signature evidence unavailable for 1 acknowledgement test") {
		t.Fatalf("missing policy evidence failure: %s", &logged)
	}
}

func TestRunCanSkipPolicyReminders(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "")

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
admin_channel: CADMIN
admin_emails: [admin@example.com]
`), 0600); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/users":
			body = `{"data":[{"id":"U1","attributes":{"email":"user@example.com","first_name":"Alex","last_name":"Example"}}],"meta":{"total":1}}`
		case "/tasks":
			body = `{"data":[{"id":"K1","attributes":{"title":"Accept policies","owner_id":"U1","task_type":"user_accepted_policies","overdue":true}}],"meta":{"total":1}}`
		default:
			t.Fatalf("policy skip made unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	err := run(flags, []string{"--config", configPath, "--target", "users", "--output", "none", "--skip-policy-reminders"}, client, client)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunDoesNotMergePeopleWithDuplicateEmails(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "")

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
admin_channel: CADMIN
admin_emails: [admin@example.com]
`), 0600); err != nil {
		t.Fatal(err)
	}
	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	var logged bytes.Buffer
	log.SetOutput(&logged)

	client := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/users":
			body = `{"data":[
				{"id":"U1","attributes":{"email":"shared@example.com","first_name":"Alex","last_name":"Example"}},
				{"id":"U2","attributes":{"email":"shared@example.com","first_name":"Blair","last_name":"Example"}}
			],"meta":{"total":2}}`
		case "/tasks":
			body = `{"data":[
				{"id":"K1","attributes":{"title":"Alex task","owner_id":"U1","overdue":true}},
				{"id":"K2","attributes":{"title":"Blair task","owner_id":"U2","overdue":true}}
			],"meta":{"total":2}}`
		case "/tests":
			body = `{"data":[],"meta":{"total":0}}`
		case "/user_accounts":
			body = `{"data":[
				{"id":"A1","attributes":{"email":"shared@example.com","vendor_name":"Slack","third_party_id":"USLACK1"},"relationships":{"company_user":{"data":{"id":"U1"}}}},
				{"id":"A2","attributes":{"email":"shared@example.com","vendor_name":"Slack","third_party_id":"USLACK2"},"relationships":{"company_user":{"data":{"id":"U2"}}}}
			],"meta":{"total":2}}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	if err := run(flags, []string{"--config", configPath, "--target", "users", "--output", "dm"}, client, client); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DM Alex Example (USLACK1)", "Alex task", "DM Blair Example (USLACK2)", "Blair task"} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("dry-run output missing %q: %s", want, &logged)
		}
	}
	if strings.Count(logged.String(), "[dry-run] DM ") != 2 {
		t.Fatalf("expected two distinct reminders: %s", &logged)
	}
}

func TestRunRejectsAmbiguousEmailFallback(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "")

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
admin_channel: CADMIN
admin_emails: [admin@example.com]
`), 0600); err != nil {
		t.Fatal(err)
	}
	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	var logged bytes.Buffer
	log.SetOutput(&logged)

	client := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/users":
			body = `{"data":[
				{"id":"U1","attributes":{"email":"shared@example.com","first_name":"Alex","last_name":"Example"}},
				{"id":"U2","attributes":{"email":"shared@example.com","first_name":"Blair","last_name":"Example"}}
			],"meta":{"total":2}}`
		case "/tasks":
			body = `{"data":[
				{"id":"K1","attributes":{"title":"Alex task","owner_id":"U1","overdue":true}},
				{"id":"K2","attributes":{"title":"Blair task","owner_id":"U2","overdue":true}}
			],"meta":{"total":2}}`
		case "/tests":
			body = `{"data":[],"meta":{"total":0}}`
		case "/user_accounts":
			body = `{"data":[
				{"id":"A2","attributes":{"email":"shared@example.com","vendor_name":"Slack","third_party_id":"USLACK2"},"relationships":{"company_user":{"data":{"id":"U2"}}}},
				{"id":"AA","attributes":{"email":"admin@example.com","vendor_name":"Slack","third_party_id":"UADMIN"}}
			],"meta":{"total":2}}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	if err := run(flags, []string{"--config", configPath, "--target", "users", "--output", "dm,admin"}, client, client); err != nil {
		t.Fatal(err)
	}
	if strings.Count(logged.String(), "[dry-run] DM ") != 1 {
		t.Fatalf("expected only the directly linked user to receive a reminder: %s", &logged)
	}
	const recipient = "[dry-run] DM Blair Example (USLACK2)"
	_, dm, found := strings.Cut(logged.String(), recipient)
	if !found {
		t.Fatalf("missing Blair reminder: %s", &logged)
	}
	dm, _, _ = strings.Cut(dm, "[dry-run] channel")
	if !strings.Contains(dm, "Blair task") || strings.Contains(dm, "Alex task") {
		t.Fatalf("ambiguous fallback leaked Alex's task into Blair's reminder: %s", dm)
	}
	wantAlert := "Could not DM task reminder to Alex Example: shared email shared@example.com is ambiguous."
	if !strings.Contains(logged.String(), wantAlert) {
		t.Fatalf("missing ambiguous-recipient admin alert %q: %s", wantAlert, &logged)
	}
}

func TestRun_DryRunCombinesWorkIntoOneDM(t *testing.T) {
	t.Setenv("SECUREFRAME_ACCESS_KEY", "ak")
	t.Setenv("SECUREFRAME_SECRET_KEY", "sk")
	t.Setenv("SLACK_BOT_TOKEN", "slack-token")

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, []byte(`help_channel: CHELP
compliance_channel: CCOMPLIANCE
compliance_escalations: false
admin_channel: CADMIN
admin_emails: [admin@example.com]
slack_workspace_url: https://example.slack.com
`), 0600); err != nil {
		t.Fatal(err)
	}

	originalLog := log.Writer()
	t.Cleanup(func() { log.SetOutput(originalLog) })
	flags := flag.NewFlagSet("secureframe-fixup", flag.ContinueOnError)
	reportPath := filepath.Join(t.TempDir(), "compliance-report.html")
	args := []string{"--config", configPath, "--target", "all", "--output", "all", "--html-report", reportPath}
	var logOutput bytes.Buffer
	log.SetOutput(&logOutput)

	slackHTTPClient := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("dry run attempted to send to Slack")
		return nil, fmt.Errorf("unexpected Slack request")
	})}
	httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Host + req.URL.Path {
		case "api.secureframe.com/users":
			body = `{"data":[{"id":"staff","attributes":{"email":"staff@example.com","first_name":"Alex","last_name":"Example","personnel_status":"overdue_tasks"}}],"meta":{"total":1}}`
		case "api.secureframe.com/tasks":
			body = `{"data":[{"id":"task1","attributes":{"title":"Complete security training","owner_id":"staff","overdue":true}}],"meta":{"total":1}}`
		case "api.secureframe.com/tests":
			body = `{"data":[{"id":"t1","attributes":{"title":"Review access evidence","health_status":"fail","test_domain":"Security","enabled":true,"owner_name":"Alex A. Example"},"relationships":{"owner":{"data":{"id":"staff"}}}}],"meta":{"total":1}}`
		case "api.secureframe.com/user_accounts":
			body = `{"data":[
				{"id":"A1","attributes":{"email":"admin@example.com","vendor_name":"Slack","third_party_id":"UADMIN"}},
				{"id":"A2","attributes":{"email":"employee@example.com","vendor_name":"Slack","third_party_id":"UEMPLOYEE"}},
				{"id":"A3","attributes":{"email":"staff@example.com","vendor_name":"Slack","third_party_id":"USTAFF"},"relationships":{"company_user":{"data":{"id":"staff"}}}}
			],"meta":{"total":3}}`
		default:
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})}

	if err := run(flags, args, httpClient, slackHTTPClient); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[dry-run] channel CADMIN",
		"*Secureframe task reminders · 1 person*",
		"*Secureframe controls needing action · 1 test*",
	} {
		if !strings.Contains(logOutput.String(), want) {
			t.Errorf("log missing %q:\n%s", want, logOutput.String())
		}
	}
	if strings.Count(logOutput.String(), "*Daily compliance report*") != 1 {
		t.Errorf("expected one preview body, got:\n%s", logOutput.String())
	}
	if strings.Contains(logOutput.String(), "DM UADMIN") {
		t.Error("the daily digest should be sent to the admin channel")
	}
	if strings.Contains(logOutput.String(), "[dry-run] channel CCOMPLIANCE") ||
		strings.Contains(logOutput.String(), "Compliance channel is unset") {
		t.Fatalf("disabled compliance escalation produced a post or warning:\n%s", &logOutput)
	}
	const recipient = "[dry-run] DM Alex Example (USTAFF)"
	logged := logOutput.String()
	if strings.Count(logged, "[dry-run] DM ") != 1 || strings.Count(logged, recipient) != 1 {
		t.Fatalf("expected one DM for the shared Slack member:\n%s", logged)
	}
	_, dm, _ := strings.Cut(logged, recipient)
	dm, _, _ = strings.Cut(dm, "[dry-run] channel")
	for _, want := range []string{
		"*Your Secureframe tasks (1)*\n• Complete security training",
		"*Secureframe tests you own (1)*\n• <https://app.secureframe.com/tests/t1/remediation|Review access evidence>",
	} {
		if !strings.Contains(dm, want) {
			t.Errorf("combined DM missing %q:\n%s", want, dm)
		}
	}
	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Executive overview", "Finding details", "Alex Example",
		"Compliance by group", "Secureframe control domains",
		`class="score-badge red">0.0%`,
		`<a href="https://example.slack.com/team/USTAFF" target="_blank" rel="noopener noreferrer">Alex Example</a>`,
	} {
		if !strings.Contains(string(report), want) {
			t.Errorf("HTML report missing %q", want)
		}
	}
}
