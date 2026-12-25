package commands

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

func scheduleFetch(api *client.ClientWithResponses, slug string, params client.ScheduleGetParams) action.Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		return page(api.ScheduleGet(ctx, slug, &params))
	}
}

// NewScheduleCommand builds `trustattic schedule`: list, get and history.
func NewScheduleCommand() *cobra.Command {
	var project string
	var statuses []string
	schedule := group("schedule", "Backup schedules")
	schedule.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the schedules of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, scheduleFetch(api, slug, client.ScheduleGetParams{Status: strs[client.ScheduleStatus](statuses)}))
		},
	}
	list.Flags().StringSliceVar(&statuses, "status", nil, "only schedules with this status (repeatable)")
	schedule.AddCommand(list)

	schedule.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a schedule",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, scheduleFetch(api, slug, client.ScheduleGetParams{}), args[0])
		},
	})

	schedule.AddCommand(&cobra.Command{
		Use:   "history <id>",
		Short: "List the runs of a schedule",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			resp, err := api.ScheduleGetHistoryWithResponse(cmd.Context(), slug, id, &client.ScheduleGetHistoryParams{})
			if err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			return show(cmd, resp.Body)
		},
	})
	return schedule
}
