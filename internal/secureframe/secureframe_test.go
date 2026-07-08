package secureframe

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUrgency(t *testing.T) {
	// Explicit due date: time remaining is measured from it and flagged as real.
	due := time.Now().Add(48 * time.Hour)
	var withDue Test
	withDue.Attributes.DueAt = &due
	tl, hasDue := withDue.Urgency()
	if !hasDue {
		t.Error("due_at present should report hasDueDate=true")
	}
	if tl <= 0 || tl > 48*time.Hour {
		t.Errorf("timeLeft = %v, want roughly 48h", tl)
	}

	// No due date: falls back to the 5-day warning window, flagged as inferred.
	var noDue Test
	tl, hasDue = noDue.Urgency()
	if hasDue {
		t.Error("missing due_at should report hasDueDate=false")
	}
	if tl != 5*24*time.Hour {
		t.Errorf("timeLeft = %v, want 5d", tl)
	}
}

func TestContainsType(t *testing.T) {
	types := []string{"employee", "contractor"}
	if !containsType(types, "Employee") {
		t.Error("containsType should match case-insensitively")
	}
	if containsType(types, "auditor") {
		t.Error("containsType should not match an absent type")
	}
}

// rtFunc adapts a function to http.RoundTripper.
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubClient returns a Client whose transport replies with body for any request.
func stubClient(body string) *Client {
	return &Client{
		accessKey: "ak",
		secretKey: "sk",
		httpClient: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		})},
	}
}

func TestUsers_FiltersToActiveInScopeType(t *testing.T) {
	body := `{"data":[
		{"id":"U1","attributes":{"email":"keep@x","active":true,"in_audit_scope":true,"employee_type":"employee"}},
		{"id":"U2","attributes":{"email":"inactive@x","active":false,"in_audit_scope":true,"employee_type":"employee"}},
		{"id":"U3","attributes":{"email":"outofscope@x","active":true,"in_audit_scope":false,"employee_type":"employee"}},
		{"id":"U4","attributes":{"email":"wrongtype@x","active":true,"in_audit_scope":true,"employee_type":"vendor"}}
	],"meta":{"current_page":1,"total_pages":1}}`

	users, err := stubClient(body).Users([]string{"employee"}, false)
	if err != nil {
		t.Fatalf("Users: %v", err)
	}
	if len(users) != 1 || users[0].ID != "U1" {
		t.Fatalf("expected only U1, got %+v", users)
	}
}

func TestAtRiskTests_KeepsAtRiskAndFail(t *testing.T) {
	body := `{"data":[
		{"id":"t1","attributes":{"title":"A","health_status":"at_risk"}},
		{"id":"t2","attributes":{"title":"B","health_status":"fail"}},
		{"id":"t3","attributes":{"title":"C","health_status":"pass"}},
		{"id":"t4","attributes":{"title":"D","health_status":"disabled"}}
	],"meta":{"current_page":1,"total_pages":1}}`

	tests, err := stubClient(body).AtRiskTests(false)
	if err != nil {
		t.Fatalf("AtRiskTests: %v", err)
	}
	got := map[string]bool{}
	for _, tt := range tests {
		got[tt.ID] = true
	}
	if len(tests) != 2 || !got["t1"] || !got["t2"] {
		t.Fatalf("expected t1 and t2, got %+v", tests)
	}
}
