package report

import (
	"html"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var slackReportLink = regexp.MustCompile(`<(https://[^|<>\s]+)\|([^<>]+)>`)
var reportHeadingCount = regexp.MustCompile(` \([0-9]+\)$`)

type reportPart struct {
	Text string
	URL  string
}

type reportSection struct {
	Title string
	Items [][]reportPart
}

type reportGroup struct {
	Name     string
	Kind     string
	Sections []reportSection
}

func renderHTMLReport(t *template.Template, out io.Writer, summary, scope string, scores Scores, people People, now time.Time) error {
	groups := []reportGroup{
		{Name: "Operational alerts", Kind: "alerts"},
		{Name: "Secureframe", Kind: "secureframe"},
	}
	groupIndex := 1
	hasFindings := false
	for _, finding := range parseFindingSections(summary) {
		switch finding.title {
		case "Needs attention":
			groupIndex = 0
		case "Personnel compliance issues", "Policy signatures needed", "At-risk tests":
			groupIndex = 1
		}
		if len(finding.lines) == 0 {
			continue
		}
		hasFindings = true
		section := reportSection{Title: finding.title}
		for _, item := range finding.lines {
			section.Items = append(section.Items, htmlReportParts(item, finding.title, people))
		}
		groups[groupIndex].Sections = append(groups[groupIndex].Sections, section)
	}

	generated := now.UTC()
	issues := scores.issuesOnly()
	return t.Execute(out, struct {
		Groups       []reportGroup
		HasFindings  bool
		Generated    string
		GeneratedISO string
		Scope        string
		Scores       Scores
		AllClear     bool
	}{
		Groups: groups, HasFindings: hasFindings,
		Generated: generated.Format("Jan 2, 2006 · 15:04 UTC"), GeneratedISO: generated.Format(time.RFC3339),
		Scope:    scope,
		Scores:   issues,
		AllClear: !hasFindings && len(issues.Areas) == 0 && len(issues.Breakdowns) == 0,
	})
}

func htmlReportParts(item, section string, people People) []reportPart {
	var parts []reportPart
	end := 0
	for _, link := range slackReportLink.FindAllStringSubmatchIndex(item, -1) {
		if end < link[0] {
			parts = append(parts, people.linkText(html.UnescapeString(item[end:link[0]]), section)...)
		}
		parts = append(parts, reportPart{
			URL:  item[link[2]:link[3]],
			Text: html.UnescapeString(item[link[4]:link[5]]),
		})
		end = link[1]
	}
	if end < len(item) {
		parts = append(parts, people.linkText(html.UnescapeString(item[end:]), section)...)
	}
	return parts
}

func WriteHTML(t *template.Template, path, summary, scope string, scores Scores, people People, now time.Time) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".compliance-report-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	renderErr := renderHTMLReport(t, file, summary, scope, scores, people, now)
	closeErr := file.Close()
	if renderErr != nil {
		return renderErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
