package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewActivityCommand builds `trustattic activity`: list.
func NewActivityCommand() *cobra.Command {
	var actions, kinds []string
	var from, to string
	var projectIDs, accountIDs, tokenIDs uuidList
	activity := group("activity", "What happened in your projects")

	list := &cobra.Command{
		Use:   "list",
		Short: "List recorded activity",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			params := client.ActivityLogGetParams{
				ProjectId: projectIDs.filter(),
				AccountId: accountIDs.filter(),
				TokenId:   tokenIDs.filter(),
				Action:    strs[string](actions),
				Kind:      strs[string](kinds),
			}
			if from != "" {
				occurredFrom, err := time.Parse(time.RFC3339, from)
				if err != nil {
					return fmt.Errorf("%w: --from: %w", cli.ErrUsage, err)
				}
				params.OccurredFrom = &occurredFrom
			}
			if to != "" {
				occurredTo, err := time.Parse(time.RFC3339, to)
				if err != nil {
					return fmt.Errorf("%w: --to: %w", cli.ErrUsage, err)
				}
				params.OccurredTo = &occurredTo
			}
			api, _, err := connect()
			if err != nil {
				return err
			}
			return showAll(cmd, func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
				params.Pagination = pg
				return page(api.ActivityLogGet(ctx, &params))
			})
		},
	}
	list.Flags().Var(&projectIDs, "project-id", "only activity in this project (repeatable)")
	list.Flags().Var(&accountIDs, "account-id", "only activity of this account (repeatable)")
	list.Flags().Var(&tokenIDs, "token-id", "only activity done with this token (repeatable)")
	list.Flags().StringSliceVar(&actions, "action", nil, "only this action, such as Project.Update (repeatable)")
	list.Flags().StringSliceVar(&kinds, "kind", nil, "only this kind: read or write (repeatable)")
	list.Flags().StringVar(&from, "from", "", "only activity at or after this time (RFC 3339)")
	list.Flags().StringVar(&to, "to", "", "only activity at or before this time (RFC 3339)")
	activity.AddCommand(list)
	return activity
}
