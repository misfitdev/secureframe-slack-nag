package slacknotify

import (
	"regexp"
	"strings"
)

var memberID = regexp.MustCompile(`^[UW][A-Z0-9]+$`)

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidMemberID(id string) bool {
	return memberID.MatchString(id)
}

// Text escapes link and mention syntax in text that came from an inventory.
func Text(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", " ", "\r", " ", "|", " ").Replace(s)
}
