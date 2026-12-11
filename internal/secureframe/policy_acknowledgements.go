package secureframe

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

const PolicyAcknowledgementTask = "user_accepted_policies"
const secureframeAPI = "https://api.secureframe.com/"
const maxPolicyExportBytes = 16 << 20

type policyAcknowledgement struct {
	FullName string
	Policy   string
	Signed   bool
}

type sfTestExport struct {
	Data struct {
		ID         string `json:"id"`
		Attributes struct {
			Status string `json:"status"`
			URL    string `json:"url"`
		} `json:"attributes"`
	} `json:"data"`
}

func IsPolicyAcknowledgementTest(title, category, status string) bool {
	title = strings.ToLower(strings.TrimSpace(title))
	return category == "Policy" && (status == "fail" || status == "at_risk") &&
		(strings.HasPrefix(title, "acknowledgement of ") || strings.HasPrefix(title, "acknowledgment of "))
}

func (c *Client) fetchPolicyAcknowledgements(testID string) ([]policyAcknowledgement, error) {
	var exported sfTestExport
	// The policy acknowledgement parser consumes the default ZIP/CSV export.
	// Requesting is_json=true would produce an incompatible JSON artifact.
	endpoint := secureframeAPI + "tests/" + url.PathEscape(testID) + "/exports"
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", c.authorization)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusAccepted {
		resp.Body.Close()
		return nil, fmt.Errorf("creating evidence export: HTTP %d", resp.StatusCode)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes+1))
	resp.Body.Close()
	if readErr != nil || len(body) > maxAPIResponseBytes {
		return nil, fmt.Errorf("export status could not be read within the size limit")
	}
	if err := json.Unmarshal(body, &exported); err != nil {
		return nil, fmt.Errorf("decoding export status: %w", err)
	}

	const maxPolls = 12
	for poll := 0; ; poll++ {
		switch exported.Data.Attributes.Status {
		case "complete":
			return c.downloadPolicyAcknowledgements(exported.Data.Attributes.URL)
		case "pending":
			if exported.Data.ID == "" {
				return nil, fmt.Errorf("pending export is missing an ID")
			}
		default:
			return nil, fmt.Errorf("test export status %q", exported.Data.Attributes.Status)
		}
		if poll == maxPolls {
			return nil, fmt.Errorf("test export did not complete")
		}
		time.Sleep(time.Second)
		endpoint = secureframeAPI + "test_exports/" + url.PathEscape(exported.Data.ID)
		if err := c.get(endpoint, &exported); err != nil {
			return nil, fmt.Errorf("checking test export: %w", err)
		}
	}
}

func (c *Client) downloadPolicyAcknowledgements(location string) ([]policyAcknowledgement, error) {
	endpoint, err := url.Parse(location)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil {
		return nil, fmt.Errorf("test export is missing a valid HTTPS download URL")
	}
	// Download the artifact without forwarding Secureframe API credentials.
	client := *c.http
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := client.Get(endpoint.String())
	if err != nil {
		return nil, fmt.Errorf("could not download test export")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading test export: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPolicyExportBytes+1))
	if err != nil || len(body) > maxPolicyExportBytes {
		return nil, fmt.Errorf("test export could not be read within the size limit")
	}
	return parsePolicyAcknowledgements(body)
}

func parsePolicyAcknowledgements(body []byte) ([]policyAcknowledgement, error) {
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("reading evidence archive: %w", err)
	}
	for _, file := range archive.File {
		if path.Base(file.Name) != "policy_acceptance.csv" {
			continue
		}
		if file.UncompressedSize64 > maxPolicyExportBytes {
			return nil, fmt.Errorf("policy acceptance CSV exceeds the size limit")
		}
		csvFile, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer csvFile.Close()
		rows := csv.NewReader(csvFile)
		header, err := rows.Read()
		if err != nil {
			return nil, err
		}
		columns := make(map[string]int)
		for i, name := range header {
			columns[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))] = i
		}
		for _, required := range []string{"full name", "in scope/out of scope", "policy name", "date signed"} {
			if _, ok := columns[required]; !ok {
				return nil, fmt.Errorf("policy acceptance evidence is missing %q", required)
			}
		}
		var results []policyAcknowledgement
		for {
			row, err := rows.Read()
			if err == io.EOF {
				return results, nil
			}
			if err != nil {
				return nil, err
			}
			if !strings.EqualFold(strings.TrimSpace(row[columns["in scope/out of scope"]]), "in scope") {
				continue
			}
			name := strings.TrimSpace(row[columns["full name"]])
			policy := strings.TrimSpace(row[columns["policy name"]])
			if name != "" && policy != "" {
				results = append(results, policyAcknowledgement{
					FullName: name, Policy: policy, Signed: strings.TrimSpace(row[columns["date signed"]]) != "",
				})
			}
		}
	}
	return nil, fmt.Errorf("test export has no policy acceptance evidence")
}

func confirmedUnsignedPolicies(users []User, evidence []policyAcknowledgement) map[string][]string {
	normalizeName := func(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }
	identities := make(map[string][]string)
	for _, user := range users {
		name := normalizeName(user.Attributes.FirstName + " " + user.Attributes.LastName)
		if name != "" {
			identities[name] = append(identities[name], user.ID)
		}
	}
	type signatureState struct {
		signed   bool
		unsigned bool
	}
	statuses := make(map[string]map[string]signatureState)
	for _, Record := range evidence {
		ids := identities[normalizeName(Record.FullName)]
		if len(ids) != 1 {
			continue
		}
		id := ids[0]
		if statuses[id] == nil {
			statuses[id] = make(map[string]signatureState)
		}
		state := statuses[id][Record.Policy]
		state.signed = state.signed || Record.Signed
		state.unsigned = state.unsigned || !Record.Signed
		statuses[id][Record.Policy] = state
	}
	confirmed := make(map[string][]string)
	for id, policies := range statuses {
		for name, state := range policies {
			if state.unsigned && !state.signed {
				confirmed[id] = append(confirmed[id], name)
			}
		}
		slices.Sort(confirmed[id])
	}
	return confirmed
}

func (c *Client) FindUnsignedPolicies(testIDs []string, users []User) (map[string][]string, int) {
	var evidence []policyAcknowledgement
	var unavailable int
	seen := make(map[string]bool)
	for _, testID := range testIDs {
		if seen[testID] {
			continue
		}
		seen[testID] = true
		rows, err := c.fetchPolicyAcknowledgements(testID)
		if err != nil {
			log.Printf("Secureframe policy acknowledgement evidence unavailable for test %s: %v", testID, err)
			unavailable++
			continue
		}
		evidence = append(evidence, rows...)
	}
	return confirmedUnsignedPolicies(users, evidence), unavailable
}
