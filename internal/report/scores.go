package report

import (
	"slices"
	"strings"

	"github.com/misfitdev/secureframe-slack-nag/internal/compliance"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
)

type Check struct {
	Name  string
	Unit  string
	Score compliance.Score
}

type Area struct {
	Name   string
	Checks []Check
}

type scoreBreakdown struct {
	Name    string
	By      string
	Columns []string
	Rows    []scoreRow
}

type scoreRow struct {
	Name   string
	Scores []compliance.Score
}

type Scores struct {
	Areas      []Area
	Breakdowns []scoreBreakdown
}

func (s Scores) issuesOnly() Scores {
	var filtered Scores
	for _, area := range s.Areas {
		checks := make([]Check, 0, len(area.Checks))
		for _, check := range area.Checks {
			if check.Score.HasGap() || check.Score.Total == 0 {
				checks = append(checks, check)
			}
		}
		if len(checks) > 0 {
			area.Checks = checks
			filtered.Areas = append(filtered.Areas, area)
		}
	}
	for _, breakdown := range s.Breakdowns {
		var rows []scoreRow
		gapColumns := make([]bool, len(breakdown.Columns))
		for _, row := range breakdown.Rows {
			if slices.ContainsFunc(row.Scores, compliance.Score.HasGap) {
				rows = append(rows, row)
				for i, score := range row.Scores {
					gapColumns[i] = gapColumns[i] || score.HasGap()
				}
			}
		}
		if len(rows) > 0 {
			var columns []string
			for i, title := range breakdown.Columns {
				if gapColumns[i] {
					columns = append(columns, title)
				}
			}
			for i, row := range rows {
				var checks []compliance.Score
				for j, score := range row.Scores {
					if gapColumns[j] {
						checks = append(checks, score)
					}
				}
				rows[i].Scores = checks
			}
			breakdown.Columns = columns
			breakdown.Rows = rows
			filtered.Breakdowns = append(filtered.Breakdowns, breakdown)
		}
	}
	return filtered
}

func PersonnelScore(users []secureframe.User) compliance.Score {
	var score compliance.Score
	for _, user := range users {
		switch user.Attributes.PersonnelStatus {
		case "all_tasks_completed":
			score.Record(true)
		case "overdue_tasks", "incomplete_tasks", "not_invited":
			score.Record(false)
		}
	}
	return score
}

func (report *Scores) AddSecureframeTestBreakdown(s secureframe.TestScores) {
	if len(s.Domains) == 0 {
		return
	}
	breakdown := scoreBreakdown{
		Name: "Secureframe control domains", By: "Control domain",
		Columns: []string{"Passing enabled tests"},
	}
	for domain, status := range s.Domains {
		breakdown.Rows = append(breakdown.Rows, scoreRow{Name: domain, Scores: []compliance.Score{status}})
	}
	slices.SortFunc(breakdown.Rows, compareScoreRows)
	report.Breakdowns = append(report.Breakdowns, breakdown)
}

func compareScoreRows(a, b scoreRow) int {
	left, right := a.Scores[0], b.Scores[0]
	switch {
	case left.Total == 0 && right.Total != 0:
		return 1
	case left.Total != 0 && right.Total == 0:
		return -1
	case left.Passed*right.Total < right.Passed*left.Total:
		return -1
	case left.Passed*right.Total > right.Passed*left.Total:
		return 1
	}
	return strings.Compare(a.Name, b.Name)
}
