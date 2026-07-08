package notify

import (
	"fmt"
	"strings"
	"testing"
)

// fakeResolver stubs Resolver, recording calls so tests can assert whether the
// name fallback was exercised.
type fakeResolver struct {
	byEmail    map[string]string
	byName     map[string]string // keyed by lowercased name
	emailCalls []string
	nameCalls  []string
}

func (f *fakeResolver) ResolveEmail(email string) (string, error) {
	f.emailCalls = append(f.emailCalls, email)
	if id, ok := f.byEmail[email]; ok {
		return id, nil
	}
	return "", fmt.Errorf("users_not_found")
}

func (f *fakeResolver) ResolveByName(name string) (string, error) {
	f.nameCalls = append(f.nameCalls, name)
	if id, ok := f.byName[strings.ToLower(name)]; ok {
		return id, nil
	}
	return "", fmt.Errorf("no Slack user found with name %q", name)
}

func TestResolvePerson(t *testing.T) {
	tests := []struct {
		name          string
		byEmail       map[string]string
		byName        map[string]string
		email         string
		person        string
		wantID        string
		wantErr       bool
		wantNameCalls int // how many times the name fallback should be hit
	}{
		{
			name:    "email hit, no fallback",
			byEmail: map[string]string{"alice@example.com": "U_EMAIL"},
			byName:  map[string]string{"alice smith": "U_NAME"},
			email:   "alice@example.com",
			person:  "Alice Smith",
			wantID:  "U_EMAIL",
		},
		{
			// The Alice case: Secureframe email absent from Slack, name resolves.
			name:          "email miss falls back to name",
			byEmail:       map[string]string{},
			byName:        map[string]string{"alice smith": "U000000001"},
			email:         "alice@example.com",
			person:        "Alice Smith",
			wantID:        "U000000001",
			wantNameCalls: 1,
		},
		{
			name:          "empty email goes straight to name",
			byName:        map[string]string{"bob jones": "U_MIKE"},
			email:         "",
			person:        "Bob Jones",
			wantID:        "U_MIKE",
			wantNameCalls: 1,
		},
		{
			name:          "both miss errors",
			byEmail:       map[string]string{},
			byName:        map[string]string{},
			email:         "ghost@example.com",
			person:        "Ghost User",
			wantErr:       true,
			wantNameCalls: 1,
		},
		{
			name:    "no email and no name errors without any lookup",
			email:   "",
			person:  "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeResolver{byEmail: tt.byEmail, byName: tt.byName}
			got, err := ResolvePerson(f, tt.email, tt.person)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
			if got != tt.wantID {
				t.Errorf("id = %q, want %q", got, tt.wantID)
			}
			if len(f.nameCalls) != tt.wantNameCalls {
				t.Errorf("name lookups = %d, want %d", len(f.nameCalls), tt.wantNameCalls)
			}
		})
	}
}

func TestResolveOwner(t *testing.T) {
	nameToEmail := map[string]string{"alice smith": "alice@example.com"}

	tests := []struct {
		name          string
		byEmail       map[string]string
		byName        map[string]string
		owner         string
		wantID        string
		wantErr       bool
		wantNameCalls int
	}{
		{
			name:    "known owner resolves by email",
			byEmail: map[string]string{"alice@example.com": "U_EMAIL"},
			owner:   "Alice Smith",
			wantID:  "U_EMAIL",
		},
		{
			name:          "known owner, email miss, name fallback",
			byEmail:       map[string]string{},
			byName:        map[string]string{"alice smith": "U000000001"},
			owner:         "Alice Smith",
			wantID:        "U000000001",
			wantNameCalls: 1,
		},
		{
			// Owner not in the Secureframe user map (empty email) still resolves
			// against the Slack directory by name.
			name:          "unknown owner resolves by name only",
			byName:        map[string]string{"bob jones": "U_MIKE"},
			owner:         "Bob Jones",
			wantID:        "U_MIKE",
			wantNameCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeResolver{byEmail: tt.byEmail, byName: tt.byName}
			got, err := ResolveOwner(f, nameToEmail, tt.owner)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
			if got != tt.wantID {
				t.Errorf("id = %q, want %q", got, tt.wantID)
			}
			if len(f.nameCalls) != tt.wantNameCalls {
				t.Errorf("name lookups = %d, want %d", len(f.nameCalls), tt.wantNameCalls)
			}
		})
	}
}
