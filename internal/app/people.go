package app

import (
	"github.com/misfitdev/secureframe-slack-nag/internal/report"
	"github.com/misfitdev/secureframe-slack-nag/internal/secureframe"
	"github.com/misfitdev/secureframe-slack-nag/internal/slacknotify"
)

func buildReportPeople(workspace string, emailIDs, userIDs map[string]string, ambiguousEmails map[string]bool, users []secureframe.User, tests []testWithOwner) report.People {
	p := report.NewPeople(workspace, emailIDs)
	for _, user := range users {
		a := user.Attributes
		email := slacknotify.NormalizeEmail(a.Email)
		id := userIDs[user.ID]
		if id == "" {
			id = p.MemberID(email)
		}
		p.AddName(a.FirstName+" "+a.LastName, id)
		if !ambiguousEmails[email] {
			p.AddEmail(email, id)
		}
	}
	for _, item := range tests {
		if id := userIDs[item.test.Relationships.Owner.Data.ID]; id != "" {
			p.AddName(item.ownerName, id)
		}
	}
	return p
}
