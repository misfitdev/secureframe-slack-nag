package secureframe

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/compliance"
	"github.com/misfitdev/secureframe-slack-nag/internal/testutil"
)

func TestTestUrgency(t *testing.T) {
	// next_due_date present: it is the deadline.
	nextDue := time.Now().Add(48 * time.Hour)
	var withNextDue Test
	withNextDue.Attributes.NextDueDate = &nextDue
	tl, ok := withNextDue.Urgency()
	if !ok {
		t.Error("next_due_date present should report a deadline")
	}
	if tl <= 0 || tl > 48*time.Hour {
		t.Errorf("timeLeft = %v, want roughly 48h", tl)
	}

	// No next_due_date: deadline is first_failed_at + tolerance window.
	firstFailed := time.Now().Add(-24 * time.Hour)
	var withTolerance Test
	withTolerance.Attributes.FirstFailedAt = &firstFailed
	withTolerance.Attributes.ToleranceWindowSeconds = int((72 * time.Hour).Seconds())
	tl, ok = withTolerance.Urgency()
	if !ok {
		t.Error("first_failed_at + tolerance should report a deadline")
	}
	if tl <= 47*time.Hour || tl > 48*time.Hour {
		t.Errorf("timeLeft = %v, want roughly 48h", tl)
	}

	// first_failed_at without a tolerance window: no deadline can be derived.
	var noTolerance Test
	noTolerance.Attributes.FirstFailedAt = &firstFailed
	if _, ok := noTolerance.Urgency(); ok {
		t.Error("first_failed_at without tolerance should report no deadline")
	}

	// Neither signal: no deadline.
	var bare Test
	tl, ok = bare.Urgency()
	if ok {
		t.Error("test with no deadline signals should report no deadline")
	}
	if tl != 0 {
		t.Errorf("timeLeft = %v, want 0", tl)
	}
}

// Active/in-scope filtering is done server-side via the q parameter, so the
// client is only responsible for decoding and terminating pagination.
func TestFetchActiveUsers_DecodesAndStopsPaginating(t *testing.T) {
	body := `{"data":[
		{"id":"U1","attributes":{"email":"a@x","active":true,"in_audit_scope":true}},
		{"id":"U2","attributes":{"email":"b@x","active":true,"in_audit_scope":true}}
	],"meta":{"total":2}}`
	client := NewClient(testutil.JSONClient(body), "ak", "sk")

	users, err := client.ActiveUsers(false)
	if err != nil {
		t.Fatalf("fetchActiveUsers: %v", err)
	}
	if len(users) != 2 || users[0].ID != "U1" || users[1].ID != "U2" {
		t.Fatalf("expected U1 and U2, got %+v", users)
	}
}

func TestGetRejectsOversizedResponse(t *testing.T) {
	client := NewClient(&http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", maxAPIResponseBytes+1))),
		}, nil
	})}, "ak", "sk")
	var result any
	err := client.get("https://api.secureframe.com/users", &result)
	if err == nil || !strings.Contains(err.Error(), "response exceeded") {
		t.Fatalf("oversized response error = %v", err)
	}
}

func TestAPIErrorExcerptIsBounded(t *testing.T) {
	body := []byte(strings.Repeat("x", maxAPIErrorBytes+100))
	got := apiErrorExcerpt(body)
	if len(got) > maxAPIErrorBytes+len("…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("error excerpt length = %d, suffix = %q", len(got), got[len(got)-3:])
	}
}

func TestFetchIncompleteTasks_FiltersByCompletionAndWindow(t *testing.T) {
	soon := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	far := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"data":[
		{"id":"done","attributes":{"title":"Done","completed_at":"2026-01-01T00:00:00Z","overdue":true}},
		{"id":"overdue","attributes":{"title":"Overdue","overdue":true}},
		{"id":"soon","attributes":{"title":"Due soon","overdue":false,"due_at":"` + soon + `"}},
		{"id":"far","attributes":{"title":"Due later","overdue":false,"due_at":"` + far + `"}},
		{"id":"signature","attributes":{"title":"Accepted policies","task_type":"user_accepted_policies","due_at":"` + far + `"}},
		{"id":"nodue","attributes":{"title":"No due date","overdue":false}}
	],"meta":{"total":2}}`
	client := NewClient(testutil.JSONClient(body), "ak", "sk")

	tasks, err := client.IncompleteTasks(false)
	if err != nil {
		t.Fatalf("fetchIncompleteTasks: %v", err)
	}
	got := map[string]bool{}
	for _, tt := range tasks {
		got[tt.ID] = true
	}
	if len(tasks) != 3 || !got["overdue"] || !got["soon"] || !got["signature"] {
		t.Fatalf("expected overdue, soon, and outstanding signatures, got %+v", got)
	}
}

// health_status filtering is done server-side via the q parameter, so the client
// is only responsible for decoding owner relationships and framework keys.
func TestFetchAtRiskTests_DecodesOwnerAndFrameworks(t *testing.T) {
	body := `{"data":[
		{"id":"t1","attributes":{"title":"A","health_status":"at_risk","owner_name":"Ayanna Edwards","framework_keys":["soc2_alpha"]},
		 "relationships":{"owner":{"data":{"id":"sf-1","type":"user"}}}},
		{"id":"t2","attributes":{"title":"B","health_status":"fail"}}
	],"meta":{"total":2}}`
	client := NewClient(testutil.JSONClient(body), "ak", "sk")

	tests, err := client.AtRiskTests(false)
	if err != nil {
		t.Fatalf("fetchAtRiskTests: %v", err)
	}
	if len(tests) != 2 {
		t.Fatalf("expected 2 tests, got %d", len(tests))
	}
	if got := tests[0].Relationships.Owner.Data.ID; got != "sf-1" {
		t.Errorf("owner relationship ID = %q, want %q", got, "sf-1")
	}
	if got := tests[0].Attributes.OwnerName; got != "Ayanna Edwards" {
		t.Errorf("owner_name = %q, want %q", got, "Ayanna Edwards")
	}
	if got := tests[0].Attributes.FrameworkKeys; len(got) != 1 || got[0] != "soc2_alpha" {
		t.Errorf("framework_keys = %v, want [soc2_alpha]", got)
	}
}

func TestFetchSecureframeTestScores(t *testing.T) {
	client := NewClient(testutil.JSONClient(`{"data":[
		{"attributes":{"enabled":true,"health_status":"pass","test_domain":"Access"}},
		{"attributes":{"enabled":true,"health_status":"fail","test_domain":"Access"}},
		{"attributes":{"enabled":true,"health_status":"at_risk"}},
		{"attributes":{"enabled":true,"health_status":"disabled","test_domain":"Privacy"}},
		{"attributes":{"enabled":false,"health_status":"pass","test_domain":"Privacy"}}
	],"meta":{"total":5}}`), "ak", "sk")
	scores, err := client.TestScores()
	if err != nil {
		t.Fatal(err)
	}
	if scores.Overall != (compliance.Score{Passed: 1, Total: 3}) || scores.Domains["Access"] != (compliance.Score{Passed: 1, Total: 2}) ||
		scores.Domains["Uncategorized"] != (compliance.Score{Passed: 0, Total: 1}) || len(scores.Domains) != 2 {
		t.Fatalf("incorrect scores for evaluated, enabled tests: %+v", scores)
	}
}

func TestMorePages(t *testing.T) {
	cases := []struct {
		name                      string
		collected, pageLen, total int
		want                      bool
	}{
		{"empty page always stops", 100, 0, 500, false},
		{"more records remain", 100, 100, 250, true},
		{"all records collected", 250, 50, 250, false},
		{"no total falls back to page emptiness", 100, 100, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := morePages(c.collected, c.pageLen, c.total); got != c.want {
				t.Errorf("morePages(%d, %d, %d) = %v, want %v", c.collected, c.pageLen, c.total, got, c.want)
			}
		})
	}
}

func TestCollectionFetchesFailWhenPageLimitReached(t *testing.T) {
	cases := []struct {
		name string
		path string
		body string
		run  func(*Client) error
	}{
		{
			name: "users", path: "/users",
			body: `{"data":[{"id":"U1"}],"meta":{"total":101}}`,
			run:  func(c *Client) error { _, err := c.ActiveUsers(false); return err },
		},
		{
			name: "user accounts", path: "/user_accounts",
			body: `{"data":[{"id":"A1"}],"meta":{"total":101}}`,
			run:  func(c *Client) error { _, err := c.UserAccounts(false); return err },
		},
		{
			name: "at-risk tests", path: "/tests",
			body: `{"data":[{"id":"T1"}],"meta":{"total":101}}`,
			run:  func(c *Client) error { _, err := c.AtRiskTests(false); return err },
		},
		{
			name: "tasks", path: "/tasks",
			body: `{"data":[{"id":"K1","attributes":{"overdue":true}}],"meta":{"total":101}}`,
			run:  func(c *Client) error { _, err := c.IncompleteTasks(false); return err },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != tc.path {
					t.Fatalf("request path = %q, want %q", req.URL.Path, tc.path)
				}
				requests++
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})}
			err := tc.run(NewClient(httpClient, "ak", "sk"))
			if err == nil || !strings.Contains(err.Error(), "exceeded 100 pages") {
				t.Fatalf("page-limit error = %v", err)
			}
			if requests != maxPages {
				t.Fatalf("requests = %d, want %d", requests, maxPages)
			}
		})
	}
}
