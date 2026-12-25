package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// ProjectsView lists the projects the account can see.
func ProjectsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:  "projects",
		Title: "Projects",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "SLUG", Key: "slug"},
			{Title: "ACTIVE", Key: "active"},
		},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			params := &client.ProjectGetParams{Pagination: &client.Pagination{Page: &q.Page, PerPage: &q.PerPage}}
			if q.OrderField != "" {
				direction := "ASC"
				if q.Desc {
					direction = "DESC"
				}
				params.Pagination.OrderField = &q.OrderField
				params.Pagination.OrderDirection = &direction
			}

			resp, err := api.ProjectGetWithResponse(ctx, params)
			if err != nil {
				return Page{}, fmt.Errorf("list projects: %w", err)
			}
			if resp.StatusCode() != http.StatusOK {
				return Page{}, fmt.Errorf("list projects: %w", &cli.APIError{StatusCode: resp.StatusCode(), Body: resp.Body})
			}

			var body struct {
				Data []Row       `json:"data"`
				Meta client.Meta `json:"meta"`
			}
			if err := json.Unmarshal(resp.Body, &body); err != nil {
				return Page{}, fmt.Errorf("parse projects: %w", err)
			}
			return Page{Rows: body.Data, Total: body.Meta.Total}, nil
		},
	}
}
