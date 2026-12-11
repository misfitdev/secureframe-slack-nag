package secureframe

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/compliance"
)

type Client struct {
	http          *http.Client
	authorization string
}

func NewClient(httpClient *http.Client, accessKey, secretKey string) *Client {
	return &Client{http: httpClient, authorization: accessKey + " " + secretKey}
}

const taskReminderWindow = 5 * 24 * time.Hour

type User struct {
	ID         string `json:"id"`
	Attributes struct {
		Email            string `json:"email"`
		FirstName        string `json:"first_name"`
		LastName         string `json:"last_name"`
		Active           bool   `json:"active"`
		Invited          bool   `json:"invited"`
		InAuditScope     bool   `json:"in_audit_scope"`
		PersonnelStatus  string `json:"personnel_status"`
		EmployeeType     string `json:"employee_type"`
		OnboardingStatus string `json:"onboarding_status"`
	} `json:"attributes"`
}

type Task struct {
	ID         string `json:"id"`
	Attributes struct {
		Title       string     `json:"title"`
		OwnerID     string     `json:"owner_id"`
		CompletedAt *string    `json:"completed_at"`
		Overdue     bool       `json:"overdue"`
		DueAt       *time.Time `json:"due_at"`
		TaskType    string     `json:"task_type"`
	} `json:"attributes"`
}

type UserAccount struct {
	ID         string `json:"id"`
	Attributes struct {
		Email        string `json:"email"`
		VendorName   string `json:"vendor_name"`
		ThirdPartyID string `json:"third_party_id"` // Slack user ID for Slack accounts
		Username     string `json:"username"`
		HasUser      bool   `json:"has_user"`
	} `json:"attributes"`
	Relationships struct {
		CompanyUser struct {
			Data struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"data"`
		} `json:"company_user"`
	} `json:"relationships"`
}

type Test struct {
	ID         string `json:"id"`
	Attributes struct {
		Title             string     `json:"title"`
		Pass              bool       `json:"pass"`
		HealthStatus      string     `json:"health_status"`
		Category          string     `json:"resource_category"`
		OwnerName         string     `json:"owner_name"`
		RecommendedAction string     `json:"recommended_action"`
		NextDueDate       *time.Time `json:"next_due_date"`
		FirstFailedAt     *time.Time `json:"first_failed_at"`
		// Grace period a failing test gets before it counts as breached.
		ToleranceWindowSeconds int      `json:"tolerance_window_seconds"`
		FrameworkKeys          []string `json:"framework_keys"`
	} `json:"attributes"`
	Relationships struct {
		Owner struct {
			Data struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"data"`
		} `json:"owner"`
	} `json:"relationships"`
}

// sfPageMeta is the pagination block Secureframe returns. The API reports only a
// total Record count, not a page count.
type sfPageMeta struct {
	Total int `json:"total"`
}

// maxPages caps every fetch loop so a malformed response cannot spin forever.
const maxPages = 100

// morePages reports whether another page should be requested, given the records
// collected so far and the size of the page just received.
func morePages(collected, pageLen, total int) bool {
	if pageLen == 0 {
		return false
	}
	return total <= 0 || collected < total
}

const (
	sfMaxAttempts       = 4
	sfRetryBaseWait     = 2 * time.Second
	maxAPIResponseBytes = 16 << 20
	maxAPIErrorBytes    = 4 << 10
)

func apiErrorExcerpt(body []byte) string {
	if len(body) <= maxAPIErrorBytes {
		return string(body)
	}
	return string(body[:maxAPIErrorBytes]) + "…"
}

// get issues an authenticated GET, retrying rate limits and server errors
// with linear backoff so one transient failure does not abort the nightly.
func (c *Client) get(url string, out any) error {
	var lastErr error
	for attempt := 1; attempt <= sfMaxAttempts; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(attempt-1) * sfRetryBaseWait)
		}

		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}
		req.Header.Set("Authorization", c.authorization)
		req.Header.Set("Content-Type", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("executing request: %w", err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes+1))
		resp.Body.Close()
		if len(body) > maxAPIResponseBytes {
			return fmt.Errorf("secureframe API response exceeded %d bytes", maxAPIResponseBytes)
		}

		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			lastErr = fmt.Errorf("secureframe API returned %d for %s: %s", resp.StatusCode, url, apiErrorExcerpt(body))
			log.Printf("[warn] %v (attempt %d/%d)", lastErr, attempt, sfMaxAttempts)
			continue
		case resp.StatusCode != http.StatusOK:
			return fmt.Errorf("secureframe API returned %d for %s: %s", resp.StatusCode, url, apiErrorExcerpt(body))
		case readErr != nil:
			lastErr = fmt.Errorf("reading response: %w", readErr)
			continue
		}

		return json.Unmarshal(body, out)
	}
	return fmt.Errorf("giving up after %d attempts: %w", sfMaxAttempts, lastErr)
}

// fetchActiveUsers returns every active, in-audit-scope user. Inactive and
// out-of-scope users are excluded server-side; they drive neither personnel
// reminders nor test-owner resolution.
func (c *Client) ActiveUsers(verbose bool) ([]User, error) {
	type response struct {
		Data []User     `json:"data"`
		Meta sfPageMeta `json:"meta"`
	}

	var all []User
	for page := 1; ; page++ {
		var r response
		q := url.QueryEscape("active:true AND in_audit_scope:true")
		reqURL := fmt.Sprintf("https://api.secureframe.com/users?page=%d&per_page=100&q=%s", page, q)
		if err := c.get(reqURL, &r); err != nil {
			return nil, fmt.Errorf("fetching users page %d: %w", page, err)
		}

		for _, u := range r.Data {
			a := u.Attributes
			if verbose {
				log.Printf("[verbose] user %s (%s): active=%v in_audit_scope=%v personnel_status=%q employee_type=%q",
					a.Email, u.ID, a.Active, a.InAuditScope, a.PersonnelStatus, a.EmployeeType)
			}
			all = append(all, u)
		}

		if !morePages(len(all), len(r.Data), r.Meta.Total) {
			break
		}
		if page >= maxPages {
			return nil, fmt.Errorf("Secureframe users exceeded %d pages", maxPages)
		}
	}
	return all, nil
}

func (c *Client) UserAccounts(verbose bool) ([]UserAccount, error) {
	type response struct {
		Data []UserAccount `json:"data"`
		Meta sfPageMeta    `json:"meta"`
	}

	var all []UserAccount
	for page := 1; ; page++ {
		var r response
		url := fmt.Sprintf("https://api.secureframe.com/user_accounts?page=%d&per_page=100&relationships=true&q=vendor_name:Slack", page)
		if verbose {
			log.Printf("[verbose] fetching Slack user accounts page %d", page)
		}
		if err := c.get(url, &r); err != nil {
			return nil, fmt.Errorf("fetching user accounts page %d: %w", page, err)
		}

		for _, ua := range r.Data {
			if verbose {
				log.Printf("[verbose] user_account %s: email=%s vendor=%s third_party_id=%s username=%q",
					ua.ID, ua.Attributes.Email, ua.Attributes.VendorName, ua.Attributes.ThirdPartyID, ua.Attributes.Username)
			}
			all = append(all, ua)
		}

		if !morePages(len(all), len(r.Data), r.Meta.Total) {
			break
		}
		if page >= maxPages {
			return nil, fmt.Errorf("Secureframe user accounts exceeded %d pages", maxPages)
		}
	}
	return all, nil
}

// fetchAtRiskTests returns at-risk and failing tests. Background Screening
// tests are excluded server-side: their pace is set by the background-check
// vendor, so the owner cannot act on a reminder.
func (c *Client) AtRiskTests(verbose bool) ([]Test, error) {
	type response struct {
		Data []Test     `json:"data"`
		Meta sfPageMeta `json:"meta"`
	}

	var all []Test
	for page := 1; ; page++ {
		var r response
		q := `health_status:at_risk OR health_status:fail NOT resource_category:"Background Screening"`
		escapedQ := url.QueryEscape(q)
		url := fmt.Sprintf("https://api.secureframe.com/tests?page=%d&per_page=100&relationships=true&q=%s",
			page, escapedQ)
		if err := c.get(url, &r); err != nil {
			return nil, fmt.Errorf("fetching tests page %d: %w", page, err)
		}

		for _, t := range r.Data {
			a := t.Attributes
			if verbose {
				log.Printf("[verbose] test %s %q: pass=%v health=%q owner=%q owner_id=%s next_due=%v first_failed_at=%v tolerance=%ds",
					t.ID, a.Title, a.Pass, a.HealthStatus, a.OwnerName, t.Relationships.Owner.Data.ID, a.NextDueDate, a.FirstFailedAt, a.ToleranceWindowSeconds)
			}
			all = append(all, t)
		}

		log.Printf("[tests] page %d: %d at-risk/failing test(s)", page, len(r.Data))
		if !morePages(len(all), len(r.Data), r.Meta.Total) {
			break
		}
		if page >= maxPages {
			return nil, fmt.Errorf("Secureframe at-risk tests exceeded %d pages", maxPages)
		}
	}
	return all, nil
}

type TestScores struct {
	Overall          compliance.Score
	Domains          map[string]compliance.Score
	PolicyAckTestIDs []string
}

// The dashboard needs the passing population in addition to the tests fetched
// by the reminder workflow. Score only enabled tests with evaluated results.
func (c *Client) TestScores() (TestScores, error) {
	scores := TestScores{Domains: make(map[string]compliance.Score)}
	collected := 0
	for page := 1; page <= maxPages; page++ {
		var result struct {
			Data []struct {
				ID         string `json:"id"`
				Attributes struct {
					Enabled  bool   `json:"enabled"`
					Health   string `json:"health_status"`
					Domain   string `json:"test_domain"`
					Title    string `json:"title"`
					Category string `json:"resource_category"`
				} `json:"attributes"`
			} `json:"data"`
			Meta sfPageMeta `json:"meta"`
		}
		query := url.Values{
			"page": {fmt.Sprint(page)}, "per_page": {"100"}, "q": {"enabled:true"},
		}
		if err := c.get("https://api.secureframe.com/tests?"+query.Encode(), &result); err != nil {
			return TestScores{}, fmt.Errorf("Secureframe score page %d: %w", page, err)
		}
		if result.Data == nil || (len(result.Data) == 0 && collected < result.Meta.Total) {
			return TestScores{}, fmt.Errorf("Secureframe score page %d returned incomplete results", page)
		}
		for _, test := range result.Data {
			a := test.Attributes
			if !a.Enabled || (a.Health != "pass" && a.Health != "fail" && a.Health != "at_risk") {
				continue
			}
			if test.ID != "" && IsPolicyAcknowledgementTest(a.Title, a.Category, a.Health) {
				scores.PolicyAckTestIDs = append(scores.PolicyAckTestIDs, test.ID)
			}
			domain := a.Domain
			if domain == "" {
				domain = "Uncategorized"
			}
			passed := a.Health == "pass"
			scores.Overall.Record(passed)
			domainScore := scores.Domains[domain]
			domainScore.Record(passed)
			scores.Domains[domain] = domainScore
		}
		collected += len(result.Data)
		if !morePages(collected, len(result.Data), result.Meta.Total) {
			return scores, nil
		}
	}
	return TestScores{}, fmt.Errorf("Secureframe test scores exceeded %d pages", maxPages)
}

// excludedTaskTypes are task types people cannot self-serve (agent installs are
// IT-managed; background checks run on the vendor's timeline), so reminding the
// owner is just noise.
var excludedTaskTypes = []string{
	"user_secureframe_agent_installed",
	"user_completed_background_check",
}

func (t Task) ReminderDue(now time.Time) bool {
	a := t.Attributes
	return a.Overdue || (a.DueAt != nil && a.DueAt.Before(now.Add(taskReminderWindow)))
}

// Report all outstanding policy acknowledgements. Other tasks appear when
// they enter the existing reminder window.
func (c *Client) IncompleteTasks(verbose bool) ([]Task, error) {
	type response struct {
		Data []Task     `json:"data"`
		Meta sfPageMeta `json:"meta"`
	}

	q := "completed:false"
	for _, tt := range excludedTaskTypes {
		q += " NOT task_type:" + tt
	}
	escapedQ := url.QueryEscape(q)

	var all []Task
	fetched := 0
	for page := 1; ; page++ {
		var r response
		url := fmt.Sprintf("https://api.secureframe.com/tasks?page=%d&per_page=100&relationships=true&q=%s",
			page, escapedQ)
		if err := c.get(url, &r); err != nil {
			return nil, fmt.Errorf("fetching tasks page %d: %w", page, err)
		}
		fetched += len(r.Data)

		now := time.Now()
		for _, t := range r.Data {
			a := t.Attributes
			if verbose {
				log.Printf("[verbose] task %s: title=%q owner_id=%s completed_at=%v overdue=%v due_at=%v task_type=%s",
					t.ID, a.Title, a.OwnerID, a.CompletedAt, a.Overdue, a.DueAt, a.TaskType)
			}
			if a.CompletedAt != nil {
				continue
			}
			if a.TaskType == PolicyAcknowledgementTask || t.ReminderDue(now) {
				all = append(all, t)
			}
		}

		if !morePages(fetched, len(r.Data), r.Meta.Total) {
			break
		}
		if page >= maxPages {
			return nil, fmt.Errorf("Secureframe tasks exceeded %d pages", maxPages)
		}
	}
	return all, nil
}

// Deadline derives when a test must be remediated. The /tests resource has
// no due_at; the deadline is next_due_date when Secureframe provides one,
// otherwise first_failed_at plus the test's tolerance window. Returns false when
// the test carries neither signal.
func (t Test) Deadline() (deadline time.Time, ok bool) {
	a := t.Attributes
	if a.NextDueDate != nil {
		return *a.NextDueDate, true
	}
	if a.FirstFailedAt != nil && a.ToleranceWindowSeconds > 0 {
		return a.FirstFailedAt.Add(time.Duration(a.ToleranceWindowSeconds) * time.Second), true
	}
	return time.Time{}, false
}

// Urgency returns the time remaining until a test's derived deadline and
// whether a deadline could be derived at all.
func (t Test) Urgency() (timeLeft time.Duration, hasDeadline bool) {
	deadline, ok := t.Deadline()
	if !ok {
		return 0, false
	}
	return time.Until(deadline), true
}
