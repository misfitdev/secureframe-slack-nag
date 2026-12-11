package secureframe

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/misfitdev/secureframe-slack-nag/internal/testutil"
)

func TestPolicyAcknowledgementEvidenceConfirmsUnsignedPolicies(t *testing.T) {
	var archive bytes.Buffer
	zipFile := zip.NewWriter(&archive)
	csv, err := zipFile.Create("test-export/policy_acceptance.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(csv, `Full Name,In Scope/Out of Scope,Start Date,End Date,Policy Name,Date Signed,Employee Start Date
Alex Example,In scope,,,Acceptable Use Policy,,
Alex Example,In scope,,,Signed Policy,2026-11-20,
Alex Example,In scope,,,Conflicting Evidence,2026-11-20,
Alex Example,In scope,,,Conflicting Evidence,,
Alex Example,Out of scope,,,Excluded Policy,,
Same Name,In scope,,,Ambiguous Policy,,
Other Person,In scope,,,No Outstanding Task,,
`); err != nil {
		t.Fatal(err)
	}
	if err := zipFile.Close(); err != nil {
		t.Fatal(err)
	}

	httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body io.Reader
		switch req.URL.Host {
		case "api.secureframe.com":
			if req.Method != http.MethodPost || req.URL.Path != "/tests/test-id/exports" ||
				req.URL.RawQuery != "" || req.Header.Get("Authorization") != "ak sk" {
				t.Fatalf("unexpected test export request")
			}
			body = strings.NewReader(`{"data":{"id":"export-id","attributes":{"status":"complete","url":"https://storage.example.com/export.zip"}}}`)
		case "storage.example.com":
			if req.Header.Get("Authorization") != "" {
				t.Fatalf("Secureframe credentials forwarded to export storage")
			}
			body = bytes.NewReader(archive.Bytes())
		default:
			t.Fatalf("unexpected export host %s", req.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})}
	rows, err := NewClient(httpClient, "ak", "sk").fetchPolicyAcknowledgements("test-id")
	if err != nil {
		t.Fatal(err)
	}
	var users []User
	if err := json.Unmarshal([]byte(`[
		{"id":"U1","attributes":{"first_name":"Alex","last_name":"Example"}},
		{"id":"U2","attributes":{"first_name":"Same","last_name":"Name"}},
		{"id":"U3","attributes":{"first_name":"Same","last_name":"Name"}},
		{"id":"U4","attributes":{"first_name":"Other","last_name":"Person"}}
	]`), &users); err != nil {
		t.Fatal(err)
	}
	got := confirmedUnsignedPolicies(users, rows)
	if len(got) != 2 || !slices.Equal(got["U1"], []string{"Acceptable Use Policy"}) ||
		!slices.Equal(got["U4"], []string{"No Outstanding Task"}) {
		t.Fatalf("unexpected named policy findings: %+v", got)
	}
}

func TestPolicyExportStatusRejectsOversizedResponse(t *testing.T) {
	httpClient := &http.Client{Transport: testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", maxAPIResponseBytes+1))),
		}, nil
	})}
	_, err := NewClient(httpClient, "ak", "sk").fetchPolicyAcknowledgements("test-id")
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized export status error = %v", err)
	}
}
