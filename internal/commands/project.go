package commands

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewProjectCommand builds `trustattic project`: list and get.
func NewProjectCommand() *cobra.Command {
	project := group("project", "Projects")
	project.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the projects you can see",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			return showAll(cmd, func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
				return page(api.ProjectGet(ctx, &client.ProjectGetParams{Pagination: pg}))
			})
		},
	})
	project.AddCommand(&cobra.Command{
		Use:   "get [project]",
		Short: "Show a project (default: the current one)",
		Args:  cli.Args(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			var slug string
			if len(args) == 1 {
				slug = args[0]
			}
			api, slug, err := scoped(slug)
			if err != nil {
				return err
			}
			resp, err := api.ProjectSlugGetWithResponse(cmd.Context(), slug, &client.ProjectSlugGetParams{})
			if err != nil {
				return fmt.Errorf("get project: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return fmt.Errorf("get project: %w", err)
			}
			return show(cmd, resp.Body)
		},
	})
	return project
}

// NewMemberCommand builds `trustattic member`: list.
func NewMemberCommand() *cobra.Command {
	var project string
	member := group("member", "Members of a project")
	member.PersistentFlags().StringVar(&project, "project", "", projectUsage)
	member.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the accounts that have access to the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
				return page(api.ProjectAccountsGet(ctx, slug, &client.ProjectAccountsGetParams{Pagination: pg}))
			})
		},
	})
	return member
}
