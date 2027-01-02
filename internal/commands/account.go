package commands

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewAccountCommand builds `trustattic account`: list, create and update.
func NewAccountCommand() *cobra.Command {
	var accountType, name, email string
	var scopes []string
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
			return showAll(cmd, action.AccountFetch(api, params))
		},
	}
	list.Flags().StringVar(&accountType, "type", "", "only accounts of this type: USER or SERVICE_ACCOUNT")
	account.AddCommand(list)

	create := &cobra.Command{
		Use:     "create <name>",
		Short:   "Create a service account",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(scopes) == 0 {
				return fmt.Errorf("%w: give at least one --scope", cli.ErrUsage)
			}
			api, _, err := connect()
			if err != nil {
				return err
			}
			input, err := action.AccountInput(cmd.Context(), api, args[0], "", scopes)
			if err != nil {
				return err
			}
			body, err := action.CreateAccount(cmd.Context(), api, input)
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	create.Flags().StringArrayVar(&scopes, "scope", nil, "what the account may do in a project, slug=permission,permission (repeatable; see `trustattic permission list`)")
	account.AddCommand(create)

	update := &cobra.Command{
		Use:     "update [account-id]",
		Short:   "Change your own profile, or a service account you own (default: your own)",
		Args:    cli.Args(cobra.MaximumNArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" && email == "" && len(scopes) == 0 {
				return fmt.Errorf("%w: give --name, --email or --scope", cli.ErrUsage)
			}
			var id uuid.UUID
			if len(args) == 1 {
				var err error
				if id, err = uuid.Parse(args[0]); err != nil {
					return fmt.Errorf("%w: account id: %w", cli.ErrUsage, err)
				}
			}
			api, _, err := connect()
			if err != nil {
				return err
			}
			if len(args) == 0 {
				person, err := action.OwnAccount(cmd.Context(), api)
				if err != nil {
					return err
				}
				id = person.Account.Id
			}
			input, err := action.AccountInput(cmd.Context(), api, name, email, scopes)
			if err != nil {
				return err
			}
			body, err := action.UpdateAccount(cmd.Context(), api, id, input)
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	update.Flags().StringVar(&name, "name", "", "the new name")
	update.Flags().StringVar(&email, "email", "", "the new email")
	update.Flags().StringArrayVar(&scopes, "scope", nil, "what the service account may do in a project, slug=permission,permission; a project with no permissions is cleared (repeatable)")
	account.AddCommand(update)
	return account
}

// NewTokenCommand builds `trustattic token`: list, create and revoke.
func NewTokenCommand() *cobra.Command {
	var accountID, name, expireAt string
	var yes bool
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
			id, err := action.TokenAccountID(cmd.Context(), api, accountID)
			if err != nil {
				return err
			}
			body, status, err := action.TokenFetch(api, id)(cmd.Context(), nil)
			if err != nil {
				return fmt.Errorf("list tokens: %w", err)
			}
			if err := cli.CheckStatus(status, body); err != nil {
				return fmt.Errorf("list tokens: %w", err)
			}
			return show(cmd, body)
		},
	}
	token.AddCommand(list)
	token.PersistentFlags().StringVar(&accountID, "account-id", "", "the account the token belongs to (default: your own)")

	create := &cobra.Command{
		Use:     "create",
		Short:   "Create a token; its key is shown once",
		Args:    cli.Args(cobra.NoArgs),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			if expireAt == "" {
				return fmt.Errorf("%w: give --expire-at", cli.ErrUsage)
			}
			expiry, err := action.ParseExpiry(expireAt)
			if err != nil {
				return err
			}
			api, _, err := connect()
			if err != nil {
				return err
			}
			id, err := action.TokenAccountID(cmd.Context(), api, accountID)
			if err != nil {
				return err
			}
			body, err := action.CreateToken(cmd.Context(), api, id, action.Optional(name), expiry)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.ErrOrStderr(), "The key is shown once: copy it now.")
			return show(cmd, body)
		},
	}
	create.Flags().StringVar(&name, "name", "", "the token's name (default: the API makes one)")
	create.Flags().StringVar(&expireAt, "expire-at", "", "when the token stops working: 2027-01-31 (its start in UTC) or 2027-01-31T12:00:00Z")
	token.AddCommand(create)

	revoke := &cobra.Command{
		Use:     "revoke <token-id>",
		Short:   "Revoke a token: it stops working at once",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			tokenID, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: token id: %w", cli.ErrUsage, err)
			}
			api, _, err := connect()
			if err != nil {
				return err
			}
			id, err := action.TokenAccountID(cmd.Context(), api, accountID)
			if err != nil {
				return err
			}
			all, err := action.ListAll(cmd.Context(), action.TokenFetch(api, id))
			if err != nil {
				return fmt.Errorf("list: %w", err)
			}
			found, err := action.Find(all, args[0])
			if err != nil {
				return err
			}
			var tok struct{ Name string }
			if err := json.Unmarshal(found, &tok); err != nil {
				return fmt.Errorf("parse token: %w", err)
			}

			if err := confirm(cmd, action.Get("token.revoke"), yes, fmt.Sprintf("Revoke token %q?", tok.Name), tok.Name); err != nil {
				return err
			}
			if err := action.RevokeToken(cmd.Context(), api, id, tokenID); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Token %q revoked.\n", tok.Name)
			return nil
		},
	}
	revoke.Flags().BoolVar(&yes, "yes", false, "revoke without asking")
	token.AddCommand(revoke)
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
