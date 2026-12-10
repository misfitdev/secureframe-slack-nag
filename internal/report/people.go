package report

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/slack-go/slack"

	"github.com/misfitdev/secureframe-slack-nag/internal/slacknotify"
)

var slackMemberID = regexp.MustCompile(`^[UW][A-Z0-9]+$`)
var reportEmail = regexp.MustCompile(`[A-Za-z0-9._%+'-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)

type People struct {
	workspace string
	byEmail   map[string]string
	byName    map[string]string
}

func ValidSlackWorkspace(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".slack.com") &&
		u.Port() == "" && u.User == nil && strings.TrimRight(u.Path, "/") == "" &&
		u.RawQuery == "" && u.Fragment == ""
}

func NewPeople(workspace string, emailIDs map[string]string) People {
	p := People{
		workspace: strings.TrimRight(workspace, "/"),
		byEmail:   make(map[string]string),
		byName:    make(map[string]string),
	}
	for email, id := range emailIDs {
		p.AddEmail(email, id)
	}
	return p
}

func (p People) MemberID(email string) string {
	return p.byEmail[slacknotify.NormalizeEmail(email)]
}

func (p People) AddEmail(email, id string) {
	email = slacknotify.NormalizeEmail(email)
	existing, exists := p.byEmail[email]
	if email != "" && (!exists || (existing == "" && id != "")) {
		p.byEmail[email] = id
	}
}

func personNameKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func (p People) AddName(name, id string) {
	key := personNameKey(name)
	if key == "" || id == "" {
		return
	}
	if existing, ok := p.byName[key]; ok && existing != id {
		// Never turn an ambiguous display name into somebody else's link.
		p.byName[key] = ""
		return
	}
	p.byName[key] = id
}

func (p People) profileURL(id string) string {
	if p.workspace == "" || !slackMemberID.MatchString(id) {
		return ""
	}
	return p.workspace + "/team/" + id
}

func (p People) emailURL(email string) string {
	return p.profileURL(p.byEmail[slacknotify.NormalizeEmail(email)])
}

func (p People) AddMissingSlackProfiles(httpClient *http.Client, token, summary string) error {
	if p.workspace == "" || token == "" {
		return nil
	}
	missing := make(map[string]bool)
	for email, id := range p.byEmail {
		if email != "" && id == "" {
			missing[email] = true
		}
	}
	for _, email := range reportEmail.FindAllString(html.UnescapeString(summary), -1) {
		if p.emailURL(email) == "" {
			missing[slacknotify.NormalizeEmail(email)] = true
		}
	}
	if len(missing) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := slack.New(token, slack.OptionHTTPClient(httpClient))
	members, err := client.GetUsersContext(ctx, slack.GetUsersOptionLimit(200))
	if err != nil {
		return err
	}
	type candidate struct {
		member    slack.User
		ambiguous bool
	}
	matches := make(map[string]candidate)
	for _, member := range members {
		email := slacknotify.NormalizeEmail(member.Profile.Email)
		if !missing[email] || !slackMemberID.MatchString(member.ID) {
			continue
		}
		current, found := matches[email]
		switch {
		case !found || (current.member.Deleted && !member.Deleted):
			matches[email] = candidate{member: member}
		case current.member.Deleted == member.Deleted && current.member.ID != member.ID:
			current.ambiguous = true
			matches[email] = current
		}
	}
	for email, match := range matches {
		if !match.ambiguous {
			p.byEmail[email] = match.member.ID
			p.AddName(match.member.RealName, match.member.ID)
		}
	}
	return nil
}

func (p People) labelURL(label string) string {
	if email := reportEmail.FindString(label); email != "" {
		return p.emailURL(email)
	}
	return p.profileURL(p.byName[personNameKey(label)])
}

func (p People) linkText(text, section string) []reportPart {
	start, end := 0, 0
	switch section {
	case "Personnel compliance issues", "Policy signatures needed":
		end = strings.Index(text, " — ")
	case "At-risk tests":
		const ownerPrefix = " (owner: "
		if i := strings.LastIndex(text, ownerPrefix); i >= 0 {
			start = i + len(ownerPrefix)
			if n := strings.IndexByte(text[start:], ')'); n > 0 {
				end = start + n
			}
		}
	}
	if end > start {
		if profile := p.labelURL(text[start:end]); profile != "" {
			return []reportPart{{Text: text[:start]}, {Text: text[start:end], URL: profile}, {Text: text[end:]}}
		}
	}

	var result []reportPart
	last := 0
	for _, match := range reportEmail.FindAllStringIndex(text, -1) {
		address := text[match[0]:match[1]]
		if profile := p.emailURL(address); profile != "" {
			result = append(result, reportPart{Text: text[last:match[0]]}, reportPart{Text: address, URL: profile})
			last = match[1]
		}
	}
	return append(result, reportPart{Text: text[last:]})
}
