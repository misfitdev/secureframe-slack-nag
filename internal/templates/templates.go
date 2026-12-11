package templates

import (
	"embed"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/misfitdev/secureframe-slack-nag/internal/slacknotify"
)

//go:embed files/*.tmpl
var defaults embed.FS

type Set struct {
	PersonalReminder   *template.Template
	ComplianceAlert    *template.Template
	DailyDigest        *template.Template
	DigestContinuation string
	Dashboard          *htmltemplate.Template
}

func Load(dir string) (Set, error) {
	var set Set
	var continuation *template.Template
	if dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			return Set{}, fmt.Errorf("opening template directory: %w", err)
		}
		if !info.IsDir() {
			return Set{}, fmt.Errorf("template path %q must be a directory", dir)
		}
	}
	for _, entry := range []struct {
		name string
		dest **template.Template
	}{
		{"personal-reminder.slack.tmpl", &set.PersonalReminder},
		{"compliance-alert.slack.tmpl", &set.ComplianceAlert},
		{"daily-digest.slack.tmpl", &set.DailyDigest},
		{"digest-continuation.slack.tmpl", &continuation},
	} {
		content, err := read(dir, entry.name)
		if err != nil {
			return Set{}, err
		}
		parsed, err := template.New(entry.name).Option("missingkey=error").Funcs(template.FuncMap{
			"slackText": slacknotify.Text,
			"countLabel": func(count int, singular, plural string) string {
				if count == 1 {
					return "1 " + singular
				}
				return fmt.Sprintf("%d %s", count, plural)
			},
		}).Parse(content)
		if err != nil {
			return Set{}, fmt.Errorf("parsing %s: %w", entry.name, err)
		}
		*entry.dest = parsed
	}
	heading, err := Text(continuation, nil)
	if err != nil {
		return Set{}, err
	}
	set.DigestContinuation = heading

	const dashboard = "report.html.tmpl"
	content, err := read(dir, dashboard)
	if err != nil {
		return Set{}, err
	}
	set.Dashboard, err = htmltemplate.New(dashboard).Parse(content)
	if err != nil {
		return Set{}, fmt.Errorf("parsing %s: %w", dashboard, err)
	}
	return set, nil
}

func read(dir, name string) (string, error) {
	if dir != "" {
		path := filepath.Join(dir, name)
		content, err := os.ReadFile(path)
		if err == nil {
			return string(content), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("reading template: %w", err)
		}
	}
	content, err := defaults.ReadFile("files/" + name)
	return string(content), err
}

func Text(t *template.Template, data any) (string, error) {
	var out strings.Builder
	if err := t.Execute(&out, data); err != nil {
		return "", fmt.Errorf("rendering %s: %w", t.Name(), err)
	}
	return strings.TrimSpace(out.String()), nil
}
