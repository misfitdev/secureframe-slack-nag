package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
)

func TestParseSet(t *testing.T) {
	valid := []string{"dm", "channel", "admin"}
	cases := []struct {
		name  string
		value string
		want  map[string]bool
	}{
		{"empty defaults to all", "", map[string]bool{"dm": true, "channel": true, "admin": true}},
		{"all", "all", map[string]bool{"dm": true, "channel": true, "admin": true}},
		{"none", "none", map[string]bool{}},
		{"single", "dm", map[string]bool{"dm": true}},
		{"comma list", "dm,admin", map[string]bool{"dm": true, "admin": true}},
		{"case and whitespace", "  DM , Admin ", map[string]bool{"dm": true, "admin": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseSet(c.value, valid)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("parseSet(%q) = %v, want %v", c.value, got, c.want)
			}
		})
	}
	if _, err := parseSet(", ,", valid); err == nil {
		t.Error("an empty comma list must be rejected")
	}
}

func TestResolveOwnerSlackID(t *testing.T) {
	userIDToSlackID := map[string]string{"sf-1": "U_REL", "sf-2": "U_NAME", "sf-3": "U_OTHER"}
	users := []secureframe.User{{ID: "sf-2"}, {ID: "sf-1"}, {ID: "sf-3"}}
	users[0].Attributes.FirstName, users[0].Attributes.LastName = "Ayanna", "Edwards"
	for i := 1; i < len(users); i++ {
		users[i].Attributes.FirstName, users[i].Attributes.LastName = "Alex", "Example"
	}
	nameToUserID := uniqueUserIDsByName(users)

	withOwnerID := func(id, name string) secureframe.Test {
		var tt secureframe.Test
		tt.Relationships.Owner.Data.ID = id
		tt.Attributes.OwnerName = name
		return tt
	}

	cases := []struct {
		name string
		test secureframe.Test
		want string
	}{
		{"owner relationship wins", withOwnerID("sf-1", "Ayanna Edwards"), "U_REL"},
		{"falls back to name when relationship missing", withOwnerID("", "Ayanna Edwards"), "U_NAME"},
		{"falls back to name when relationship unmapped", withOwnerID("sf-unknown", "Ayanna Edwards"), "U_NAME"},
		{"relationship resolves an ambiguous name", withOwnerID("sf-1", "Alex Example"), "U_REL"},
		{"ambiguous name yields empty", withOwnerID("", "Alex Example"), ""},
		{"unresolvable name yields empty", withOwnerID("", "Ghost User"), ""},
		{"no owner at all yields empty", withOwnerID("", ""), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveOwnerSlackID(c.test, userIDToSlackID, nameToUserID); got != c.want {
				t.Errorf("resolveOwnerSlackID = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSortedKeys(t *testing.T) {
	m := map[string]*personIssues{
		"charlie@x": {},
		"alice@x":   {},
		"bob@x":     {},
	}
	got := sortedKeys(m)
	want := []string{"alice@x", "bob@x", "charlie@x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sortedKeys = %v, want %v", got, want)
	}
}

func TestTestClassifiers(t *testing.T) {
	mk := func(health string, hasDue bool, timeLeft time.Duration) testWithOwner {
		var item testWithOwner
		item.test.Attributes.HealthStatus = health
		item.hasDue = hasDue
		item.timeLeft = timeLeft
		return item
	}

	cases := []struct {
		name         string
		item         testWithOwner
		wantStatus   string
		wantEscalate bool
	}{
		{"fail escalates regardless of deadline", mk("fail", false, 0), "Failing", true},
		{"fail with future deadline is failing", mk("fail", true, 48*time.Hour), "Failing", true},
		{"at_risk past deadline", mk("at_risk", true, -time.Hour), "Overdue", true},
		{"at_risk within urgent window", mk("at_risk", true, urgentThreshold-time.Hour), "At risk", true},
		{"at_risk with distant deadline", mk("at_risk", true, urgentThreshold+time.Hour), "At risk", false},
		{"at_risk with no deadline", mk("at_risk", false, 0), "At risk", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := testStatus(c.item); got != c.wantStatus {
				t.Errorf("testStatus = %q, want %q", got, c.wantStatus)
			}
			if got := testEscalates(c.item); got != c.wantEscalate {
				t.Errorf("testEscalates = %v, want %v", got, c.wantEscalate)
			}
		})
	}
}
