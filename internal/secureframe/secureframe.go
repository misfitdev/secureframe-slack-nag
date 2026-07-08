package secureframe

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type User struct {
	ID         string `json:"id"`
	Attributes struct {
		Email           string `json:"email"`
		FirstName       string `json:"first_name"`
		LastName        string `json:"last_name"`
		Active          bool   `json:"active"`
		Invited         bool   `json:"invited"`
		InAuditScope    bool   `json:"in_audit_scope"`
		PersonnelStatus string `json:"personnel_status"`
		EmployeeType    string `json:"employee_type"`
	} `json:"attributes"`
}

type Test struct {
	ID         string `json:"id"`
	Attributes struct {
		Title         string     `json:"title"`
		Key           string     `json:"key"`
		Pass          bool       `json:"pass"`
		HealthStatus  string     `json:"health_status"`
		OwnerName     string     `json:"owner_name"`
		DueAt         *time.Time `json:"due_at"`
		FirstFailedAt *time.Time `json:"first_failed_at"`
		FrameworkKeys []string   `json:"framework_keys"`
	} `json:"attributes"`
}

type pageMeta struct {
	CurrentPage int `json:"current_page"`
	TotalPages  int `json:"total_pages"`
}

// Client talks to the Secureframe REST API.
type Client struct {
	accessKey  string
	secretKey  string
	httpClient *http.Client
}

// New returns a Client authenticating with the given API key pair.
func New(accessKey, secretKey string) *Client {
	return &Client{
		accessKey:  accessKey,
		secretKey:  secretKey,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) get(url string, out any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	// Secureframe's scheme is the two keys space-separated, not Bearer/Basic.
	req.Header.Set("Authorization", fmt.Sprintf("%s %s", c.accessKey, c.secretKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("secureframe API returned %d for %s: %s", resp.StatusCode, url, snippet)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

// Users returns all active, in-scope users matching employeeTypes.
// Personnel status filtering is left to the caller.
func (c *Client) Users(employeeTypes []string, verbose bool) ([]User, error) {
	type response struct {
		Data []User   `json:"data"`
		Meta pageMeta `json:"meta"`
	}

	var all []User
	for page := 1; ; page++ {
		var r response
		url := fmt.Sprintf("https://api.secureframe.com/users?page=%d&per_page=100", page)
		if err := c.get(url, &r); err != nil {
			return nil, fmt.Errorf("fetching users page %d: %w", page, err)
		}

		for _, u := range r.Data {
			a := u.Attributes
			if verbose {
				log.Printf("[verbose] user %s (%s): active=%v in_audit_scope=%v personnel_status=%q employee_type=%q",
					a.Email, u.ID, a.Active, a.InAuditScope, a.PersonnelStatus, a.EmployeeType)
			}
			if !a.Active || !a.InAuditScope {
				continue
			}
			if !containsType(employeeTypes, a.EmployeeType) {
				continue
			}
			all = append(all, u)
		}

		if (r.Meta.TotalPages > 0 && page >= r.Meta.TotalPages) || len(r.Data) == 0 {
			break
		}
	}
	return all, nil
}

// AtRiskTests returns tests that are at_risk or failing.
func (c *Client) AtRiskTests(verbose bool) ([]Test, error) {
	type response struct {
		Data []Test   `json:"data"`
		Meta pageMeta `json:"meta"`
	}

	var all []Test
	statusCounts := make(map[string]int)
	for page := 1; ; page++ {
		var r response
		url := fmt.Sprintf("https://api.secureframe.com/tests?page=%d&per_page=100", page)
		if err := c.get(url, &r); err != nil {
			return nil, fmt.Errorf("fetching tests page %d: %w", page, err)
		}

		for _, t := range r.Data {
			a := t.Attributes
			statusCounts[a.HealthStatus]++
			if verbose {
				log.Printf("[verbose] test %s %q: pass=%v health=%q owner=%q due_at=%v first_failed_at=%v",
					t.ID, a.Title, a.Pass, a.HealthStatus, a.OwnerName, a.DueAt, a.FirstFailedAt)
			}
			if a.HealthStatus == "at_risk" || a.HealthStatus == "fail" {
				all = append(all, t)
			}
		}

		log.Printf("[tests] page %d: %d record(s)", page, len(r.Data))
		if (r.Meta.TotalPages > 0 && page >= r.Meta.TotalPages) || len(r.Data) == 0 {
			break
		}
	}
	for status, count := range statusCounts {
		log.Printf("health_status %q: %d test(s)", status, count)
	}
	return all, nil
}

// Urgency returns the time remaining until a test is due and whether the
// deadline came from an explicit due_at field. When due_at is absent, the test
// is treated as within the warning window (~5 days) but not yet urgent.
func (t Test) Urgency() (timeLeft time.Duration, hasDueDate bool) {
	a := t.Attributes
	if a.DueAt != nil {
		return time.Until(*a.DueAt), true
	}
	return 5 * 24 * time.Hour, false
}

func containsType(types []string, t string) bool {
	for _, et := range types {
		if strings.EqualFold(et, t) {
			return true
		}
	}
	return false
}
