package compliance

import "testing"

func TestComplianceScoreThresholds(t *testing.T) {
	for _, tc := range []struct {
		score Score
		want  string
	}{
		{Score{100, 100}, "green"},
		{Score{95, 100}, "yellow"},
		{Score{9999, 10000}, "yellow"},
		{Score{949, 1000}, "yellow"},
		{Score{80, 100}, "yellow"},
		{Score{79, 100}, "red"},
		{Score{0, 0}, "unscored"},
	} {
		if got := tc.score.Status(); got != tc.want {
			t.Errorf("%+v status = %q, want %q", tc.score, got, tc.want)
		}
	}
}
