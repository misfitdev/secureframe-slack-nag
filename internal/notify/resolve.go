package notify

import (
	"fmt"
	"strings"
)

// Resolver maps a person to a Slack user ID. Implemented by *Notifier; stubbed
// in tests.
type Resolver interface {
	ResolveEmail(email string) (string, error)
	ResolveByName(name string) (string, error)
}

// ResolvePerson resolves a person to a Slack user ID by email first, then by
// name against the Slack directory. The name fallback catches users whose Slack
// profile email differs from their Secureframe email. Either argument may be "".
func ResolvePerson(r Resolver, email, name string) (string, error) {
	if email != "" {
		if sid, err := r.ResolveEmail(email); err == nil {
			return sid, nil
		}
	}
	if name != "" {
		return r.ResolveByName(name)
	}
	return "", fmt.Errorf("no email or name to resolve")
}

// ResolveOwner resolves a Secureframe test owner's display name to a Slack user
// ID via the name-to-email map, falling back to the Slack directory by name.
func ResolveOwner(r Resolver, nameToEmail map[string]string, ownerName string) (string, error) {
	return ResolvePerson(r, nameToEmail[strings.ToLower(ownerName)], ownerName)
}
