package commands

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewAccountCommand builds `trustattic account`: list.
func NewAccountCommand() *cobra.Command {
	var accountType string
	account := group("account", "Your account and the service accounts you own")

	list := &cobra.Command{
		Use:   "list",
		Short: "List your account and your service accounts, with their permissions",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			params := client.AccountGetParams{}
			if accountType != "" {
				kind := client.AccountType(accountType)
				params.Type = &kind
			}
			return showAll(cmd, func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
				params.Pagination = pg
				return page(api.AccountGet(ctx, &params))
			})
		},
	}
	list.Flags().StringVar(&accountType, "type", "", "only accounts of this type: USER or SERVICE_ACCOUNT")
	account.AddCommand(list)
	return account
}

// NewTokenCommand builds `trustattic token`: list.
func NewTokenCommand() *cobra.Command {
	var accountID string
	token := group("token", "API tokens")

	list := &cobra.Command{
		Use:   "list",
		Short: "List the tokens of an account (default: your own)",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			var id uuid.UUID
			if accountID != "" {
				if id, err = uuid.Parse(accountID); err != nil {
					return fmt.Errorf("%w: --account-id: %w", cli.ErrUsage, err)
				}
			} else {
				person, err := action.OwnAccount(cmd.Context(), api)
				if err != nil {
					return err
				}
				id = person.Account.Id
			}
			resp, err := api.AccountTokensGetWithResponse(cmd.Context(), id, &client.AccountTokensGetParams{})
			if err != nil {
				return fmt.Errorf("list tokens: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return fmt.Errorf("list tokens: %w", err)
			}
			return show(cmd, resp.Body)
		},
	}
	list.Flags().StringVar(&accountID, "account-id", "", "the account whose tokens to list")
	token.AddCommand(list)
	return token
}

// NewWhoamiCommand builds `trustattic whoami`.
func NewWhoamiCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the account you are signed in as",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			person, err := action.OwnAccount(cmd.Context(), api)
			if err != nil {
				return err
			}
			body, err := json.Marshal(person.Account)
			if err != nil {
				return fmt.Errorf("encode account: %w", err)
			}
			return show(cmd, body)
		},
	}
}
