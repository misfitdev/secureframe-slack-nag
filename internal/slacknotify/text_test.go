package slacknotify

import "testing"

func TestValidMemberID(t *testing.T) {
	for _, id := range []string{"U123", "WABC123"} {
		if !ValidMemberID(id) {
			t.Errorf("valid member ID rejected: %q", id)
		}
	}
	for _, id := range []string{"", "C123", "U123>", "U 123", "u123"} {
		if ValidMemberID(id) {
			t.Errorf("invalid member ID accepted: %q", id)
		}
	}
}
