package report

import (
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/misfitdev/secureframe-slack-nag/internal/templates"
)

type findingTextSection struct {
	title string
	lines []string
}

// The same finding sections supply the HTML report and the Slack digest.
func parseFindingSections(report string) []findingTextSection {
	var sections []findingTextSection
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, "*") && strings.HasSuffix(line, "*") {
			title := reportHeadingCount.ReplaceAllString(strings.TrimSuffix(strings.Trim(line, "*"), ":"), "")
			sections = append(sections, findingTextSection{title: title})
		} else if item, ok := strings.CutPrefix(line, "• "); ok && len(sections) > 0 {
			section := &sections[len(sections)-1]
			section.lines = append(section.lines, item)
		}
	}
	return sections
}

type digestSection struct {
	Title string
	Count int
	Lines []string
	More  int
}

func SlackDigest(t *template.Template, raw, artifactURL string) (string, error) {
	if raw == "" {
		return "", nil
	}
	sections := parseFindingSections(raw)
	slices.SortStableFunc(sections, func(a, b findingTextSection) int {
		return digestPriority(a.title) - digestPriority(b.title)
	})
	data := struct {
		ArtifactURL string
		Sections    []digestSection
	}{ArtifactURL: artifactURL}
	for _, section := range sections {
		count := len(section.lines)
		if count == 0 {
			continue
		}
		limit := count
		if artifactURL != "" {
			limit = min(limit, 4)
		}
		data.Sections = append(data.Sections, digestSection{
			Title: section.title, Count: count, Lines: section.lines[:limit], More: count - limit,
		})
	}
	return templates.Text(t, data)
}

func digestPriority(title string) int {
	switch title {
	case "Needs attention":
		return 0
	case "At-risk tests":
		return 1
	case "Policy signatures needed":
		return 2
	case "Personnel compliance issues":
		return 3
	default:
		return 4
	}
}

func GitLabArtifactURL(jobURL, projectDirectory, reportPath string) string {
	job, err := url.Parse(jobURL)
	if err != nil || job.Scheme != "https" || job.Hostname() == "" || job.User != nil ||
		job.RawQuery != "" || job.Fragment != "" || projectDirectory == "" {
		return ""
	}
	absolute, err := filepath.Abs(reportPath)
	if err != nil {
		return ""
	}
	relative, err := filepath.Rel(projectDirectory, absolute)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	job.Path = path.Join(job.Path, "artifacts/file", filepath.ToSlash(relative))
	job.RawPath = ""
	return job.String()
}
