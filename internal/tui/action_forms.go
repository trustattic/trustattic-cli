package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// customDate is the choice of a date the person types.
const customDate = "custom"

func projectSteps(r Row) []Step {
	return []Step{{Title: "Project", Fields: []Field{
		{Key: "name", Prompt: "Name", Required: true, Initial: []string{text(r["name"])}},
		{Key: "logo", Prompt: "Logo URL (optional)", Initial: []string{text(r["logo_url"])}},
	}}}
}

// permissionField asks for permissions, with those held picked.
func permissionField(ctx context.Context, api client.ClientWithResponsesInterface, held []string) (Field, error) {
	choices, err := permissionChoices(ctx, api, held)
	return Field{Key: "permissions", Prompt: "Permissions", Many: true, Required: true, Choices: choices, Initial: held}, err
}

// accessStep asks what a service account may do, and in which projects; skip is set for the edit of an account.
func accessStep(ctx context.Context, api client.ClientWithResponsesInterface, open string, skip func(Answers) bool) (Step, error) {
	body, err := action.ListAll(ctx, action.ProjectFetch(api))
	if err != nil {
		return Step{}, fmt.Errorf("list projects: %w", err)
	}
	var list struct{ Data []project }
	if err := json.Unmarshal(body, &list); err != nil {
		return Step{}, fmt.Errorf("list projects: parse: %w", err)
	}
	projects := Field{Key: "projects", Prompt: "Projects", Help: "The account gets the same permissions in each", Many: true, Required: true}
	for _, p := range list.Data {
		projects.Choices = append(projects.Choices, Choice{p.Name + "  (" + p.Slug + ")", p.Slug})
		if p.Slug == open {
			projects.Initial = []string{open}
		}
	}
	permissions, err := permissionField(ctx, api, []string{action.ProjectView})
	if skip != nil {
		permissions.Required, permissions.Help = false, "Pick none to take away its access to these projects"
	}
	return Step{Title: "Access", Skip: skip, Fields: []Field{projects, permissions}}, err
}

// accessScopes are the picked projects, each with the picked permissions, as slug=permission,permission.
func accessScopes(projects, permissions string) []string {
	if projects == "" {
		return nil
	}
	scopes := strings.Split(projects, ",")
	for i, slug := range scopes {
		scopes[i] = slug + "=" + permissions
	}
	return scopes
}

// tokenSteps asks for the name and the end of a token.
func tokenSteps(now time.Time) []Step {
	after := func(label string, days int) Choice {
		end := now.UTC().AddDate(0, 0, days).Format(time.DateOnly)
		return Choice{"In " + label + ", on " + end, end}
	}
	return []Step{
		{Title: "Token", Fields: []Field{
			{Key: "name", Prompt: "Name (optional)", Help: "Such as the system that uses the token"},
			{Key: "expires", Prompt: "Expires", Choices: []Choice{after("30 days", 30), after("90 days", 90), after("one year", 365), {"On another date", customDate}}},
		}},
		{Title: "Date", Skip: func(a Answers) bool { return a.one("expires") != customDate }, Fields: []Field{
			{Key: "date", Prompt: "Expires on", Help: "Such as 2027-01-31 (its start in UTC) or 2027-01-31T12:00:00Z", Required: true, Refuse: func(answer string) string {
				if _, err := action.ParseExpiry(answer); err != nil {
					return "write a date as 2027-01-31"
				}
				return ""
			}},
		}},
	}
}
