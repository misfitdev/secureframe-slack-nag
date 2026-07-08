package nag

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/config"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
)

type stubFetcher struct {
	users []secureframe.User
	tests []secureframe.Test
}

func (s stubFetcher) Users([]string, bool) ([]secureframe.User, error) { return s.users, nil }
func (s stubFetcher) AtRiskTests(bool) ([]secureframe.Test, error)     { return s.tests, nil }

type sentDM struct{ id, msg string }
type sentPost struct{ channel, msg string }

type recordingSender struct {
	byEmail map[string]string
	byName  map[string]string // keyed by lowercased name
	dms     []sentDM
	posts   []sentPost
}

func (r *recordingSender) ResolveEmail(email string) (string, error) {
	if id, ok := r.byEmail[email]; ok {
		return id, nil
	}
	return "", fmt.Errorf("not found")
}

func (r *recordingSender) ResolveByName(name string) (string, error) {
	if id, ok := r.byName[strings.ToLower(name)]; ok {
		return id, nil
	}
	return "", fmt.Errorf("not found")
}

func (r *recordingSender) DM(id, _, msg string) error {
	r.dms = append(r.dms, sentDM{id, msg})
	return nil
}

func (r *recordingSender) PostChannel(channel, msg string) error {
	r.posts = append(r.posts, sentPost{channel, msg})
	return nil
}

func (r *recordingSender) dmTo(id string) (sentDM, bool) {
	for _, d := range r.dms {
		if d.id == id {
			return d, true
		}
	}
	return sentDM{}, false
}

func (r *recordingSender) postTo(channel string) (sentPost, bool) {
	for _, p := range r.posts {
		if p.channel == channel {
			return p, true
		}
	}
	return sentPost{}, false
}

func TestRun_NotifiesAcrossAudiences(t *testing.T) {
	var alice secureframe.User
	alice.ID = "SF_ALICE"
	alice.Attributes.Email = "alice@x"
	alice.Attributes.FirstName = "Alice"
	alice.Attributes.LastName = "Smith"
	alice.Attributes.Active = true
	alice.Attributes.InAuditScope = true
	alice.Attributes.EmployeeType = "employee"
	alice.Attributes.PersonnelStatus = "onboarding" // not all_tasks_completed

	due := time.Now().Add(48 * time.Hour) // urgent (<= 96h)
	var test secureframe.Test
	test.ID = "t1"
	test.Attributes.Title = "Encryption at rest"
	test.Attributes.HealthStatus = "at_risk"
	test.Attributes.OwnerName = "Bob Jones" // not in the user set; resolves by name
	test.Attributes.DueAt = &due
	test.Attributes.FrameworkKeys = []string{"soc2_alpha"}

	sender := &recordingSender{
		byEmail: map[string]string{"alice@x": "U_ALICE"},
		byName:  map[string]string{"bob jones": "U_BOB"},
	}

	cfg := &config.Config{
		Company:           "Acme",
		EmployeeTypes:     []string{"employee"},
		HelpChannel:       "C_HELP",
		ComplianceChannel: "C_COMP",
		AdminChannel:      "C_ADMIN",
		AdminSlackIDs:     []string{"U_ADMIN"},
	}

	err := Run(Options{
		Config:   cfg,
		SF:       stubFetcher{users: []secureframe.User{alice}, tests: []secureframe.Test{test}},
		Notifier: sender,
		DryRun:   false,
		Targets:  map[string]bool{"users": true, "tests": true},
		Outputs:  map[string]bool{"dm": true, "channel": true, "admin": true},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Personnel DM to Alice.
	if d, ok := sender.dmTo("U_ALICE"); !ok || !strings.Contains(d.msg, "Alice") {
		t.Errorf("expected task DM to U_ALICE mentioning Alice, got %+v (ok=%v)", d, ok)
	}
	// Owner test-summary DM to Bob (resolved by name fallback).
	if d, ok := sender.dmTo("U_BOB"); !ok || !strings.Contains(d.msg, "Encryption at rest") {
		t.Errorf("expected owner DM to U_BOB listing the test, got %+v (ok=%v)", d, ok)
	}
	// Urgent test escalated to the compliance channel.
	if p, ok := sender.postTo("C_COMP"); !ok || !strings.Contains(p.msg, "Encryption at rest") {
		t.Errorf("expected compliance escalation to C_COMP, got %+v (ok=%v)", p, ok)
	}
	// Admin summary posted to the admin channel and DMed to the admin.
	if p, ok := sender.postTo("C_ADMIN"); !ok || !strings.Contains(p.msg, "At-risk tests") {
		t.Errorf("expected admin summary to C_ADMIN, got %+v (ok=%v)", p, ok)
	}
	if _, ok := sender.dmTo("U_ADMIN"); !ok {
		t.Errorf("expected admin summary DM to U_ADMIN")
	}
}

// TestRun_OutputNoneStaysSilent verifies that with every output path disabled,
// Run resolves nobody and sends nothing even though targets are enabled.
func TestRun_OutputNoneStaysSilent(t *testing.T) {
	var alice secureframe.User
	alice.Attributes.Email = "alice@x"
	alice.Attributes.FirstName = "Alice"
	alice.Attributes.Active = true
	alice.Attributes.InAuditScope = true
	alice.Attributes.EmployeeType = "employee"
	alice.Attributes.PersonnelStatus = "onboarding"

	sender := &recordingSender{byEmail: map[string]string{"alice@x": "U_ALICE"}}

	cfg := &config.Config{
		Company:       "Acme",
		EmployeeTypes: []string{"employee"},
		HelpChannel:   "C_HELP",
		AdminChannel:  "C_ADMIN",
		AdminSlackIDs: []string{"U_ADMIN"},
	}

	err := Run(Options{
		Config:   cfg,
		SF:       stubFetcher{users: []secureframe.User{alice}},
		Notifier: sender,
		DryRun:   false,
		Targets:  map[string]bool{"users": true, "tests": true},
		Outputs:  map[string]bool{}, // output=none
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(sender.dms) != 0 || len(sender.posts) != 0 {
		t.Errorf("output=none must send nothing, got %d DMs and %d posts", len(sender.dms), len(sender.posts))
	}
}
