package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/misfitdev/secureframe-slack-nag/internal/compliance"
	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

func TestHTMLReportShowsGapsOrAllClear(t *testing.T) {
	set, err := templates.Load("")
	if err != nil {
		t.Fatal(err)
	}
	perfect := compliance.Score{Passed: 10, Total: 10}
	gap := compliance.Score{Passed: 99, Total: 100}
	scores := Scores{
		Areas: []Area{{Name: "Checks", Checks: []Check{
			{Name: "Completed check", Score: perfect},
			{Name: "Outstanding check", Score: gap},
			{Name: "Unscored check"},
		}}},
		Breakdowns: []scoreBreakdown{{
			Name: "Departments", Columns: []string{"Enrollment", "Policy"},
			Rows: []scoreRow{
				{Name: "Complete department", Scores: []compliance.Score{perfect, perfect}},
				{Name: "Department with a gap", Scores: []compliance.Score{gap, perfect}},
			},
		}},
	}
	var out bytes.Buffer
	if err := renderHTMLReport(set.Dashboard, &out, "", "Secureframe", scores, People{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{"Outstanding check", "Department with a gap", `class="score-badge yellow">99.0%`, "Unscored check"} {
		if !strings.Contains(html, want) {
			t.Errorf("issues report missing %q", want)
		}
	}
	for _, absent := range []string{"100.0%", "Completed check", "Complete department", ">Policy</th>", "Wow! Good job."} {
		if strings.Contains(html, absent) {
			t.Errorf("issues report includes %q", absent)
		}
	}

	out.Reset()
	clean := Scores{Areas: []Area{{Name: "Complete area", Checks: []Check{{Name: "Complete check", Score: perfect}}}}}
	if err := renderHTMLReport(set.Dashboard, &out, "", "Secureframe", clean, People{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	html = out.String()
	if !strings.Contains(html, "Wow! Good job. All green!") || !strings.Contains(html, "A capybara in a party hat") ||
		strings.Contains(html, "Executive overview") || strings.Contains(html, "100.0%") {
		t.Error("clean run should show only a celebration")
	}
}
