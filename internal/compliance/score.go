package compliance

import "fmt"

type Score struct {
	Passed int
	Total  int
}

func (s *Score) Record(passed bool) {
	s.Total++
	if passed {
		s.Passed++
	}
}

func (s Score) Percent() string {
	if s.Total == 0 {
		return ""
	}
	percent := fmt.Sprintf("%.1f", 100*float64(s.Passed)/float64(s.Total))
	if percent == "100.0" && s.HasGap() {
		return "<100"
	}
	return percent
}

func (s Score) Status() string {
	switch {
	case s.Total == 0:
		return "unscored"
	case s.Passed == s.Total:
		return "green"
	case s.Passed*100 >= s.Total*80:
		return "yellow"
	default:
		return "red"
	}
}

func (s Score) HasGap() bool {
	return s.Passed < s.Total
}
