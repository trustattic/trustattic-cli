package commands

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewProjectCommand builds `trustattic project`: list, get, create and update.
func NewProjectCommand() *cobra.Command {
	var name, logoURL string
	var yes bool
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
			return showAll(cmd, action.ProjectFetch(api))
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

	create := &cobra.Command{
		Use:     "create <name>",
		Short:   "Create a project",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			api, _, err := connect()
			if err != nil {
				return err
			}
			own, err := action.OwnAccount(cmd.Context(), api)
			if err != nil {
				return err
			}
			if own.Account.Type == "SERVICE_ACCOUNT" {
				fmt.Fprintln(cmd.ErrOrStderr(), action.Get("project.create").ServiceWarning)
			}
			body, err := action.CreateProject(cmd.Context(), api, client.ProjectInput{Name: &args[0], LogoUrl: action.Optional(logoURL)})
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	create.Flags().StringVar(&logoURL, "logo-url", "", "address of the project's logo")
	project.AddCommand(create)

	update := &cobra.Command{
		Use:     "update [project]",
		Short:   "Rename a project or set its logo (default: the current one)",
		Args:    cli.Args(cobra.MaximumNArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" && logoURL == "" {
				return fmt.Errorf("%w: give --name or --logo-url", cli.ErrUsage)
			}
			var slug string
			if len(args) == 1 {
				slug = args[0]
			}
			api, slug, err := scoped(slug)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("project.update"), yes, "Update project "+slug+"?", ""); err != nil {
				return err
			}
			body, err := action.UpdateProject(cmd.Context(), api, slug, client.ProjectInput{Name: action.Optional(name), LogoUrl: action.Optional(logoURL)})
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	update.Flags().StringVar(&name, "name", "", "the new name")
	update.Flags().StringVar(&logoURL, "logo-url", "", "address of the project's logo")
	update.Flags().BoolVar(&yes, "yes", false, "update without asking")
	project.AddCommand(update)
	return project
}

// NewMemberCommand builds `trustattic member`: list, invite, set, remove and leave.
func NewMemberCommand() *cobra.Command {
	var project string
	var permissions []string
	var yes bool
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
			return showAll(cmd, action.MemberFetch(api, slug))
		},
	})

	invite := &cobra.Command{
		Use:     "invite <email>",
		Short:   "Invite a person to the project",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(permissions) == 0 {
				return fmt.Errorf("%w: give at least one --permission", cli.ErrUsage)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			body, err := action.InviteMember(cmd.Context(), api, slug, args[0], permissions)
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	invite.Flags().StringSliceVar(&permissions, "permission", nil, "a permission to give, such as project/manage (repeatable; see `trustattic permission list`)")
	member.AddCommand(invite)

	set := &cobra.Command{
		Use:     "set <account-id>",
		Short:   "Replace the permissions of a member",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: account id: %w", cli.ErrUsage, err)
			}
			if len(permissions) == 0 {
				return fmt.Errorf("%w: give at least one --permission; `member remove` takes the access away", cli.ErrUsage)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("member.set"), yes, "Replace permissions of member "+id.String()+"?", ""); err != nil {
				return err
			}
			body, err := action.SetMemberPermissions(cmd.Context(), api, slug, id, permissions)
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	set.Flags().StringSliceVar(&permissions, "permission", nil, "a permission to give, such as project/manage (repeatable)")
	set.Flags().BoolVar(&yes, "yes", false, "set without asking")
	member.AddCommand(set)

	remove := &cobra.Command{
		Use:     "remove <account-id>",
		Short:   "Take a member's access to the project away",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: account id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			all, err := action.ListAll(cmd.Context(), action.MemberFetch(api, slug))
			if err != nil {
				return fmt.Errorf("list: %w", err)
			}
			var members struct {
				Data []struct {
					Account struct{ ID, Name, Email string }
				}
			}
			if err := json.Unmarshal(all, &members); err != nil {
				return fmt.Errorf("parse members: %w", err)
			}
			var name string
			found := false
			for _, m := range members.Data {
				if strings.EqualFold(m.Account.ID, args[0]) {
					name, found = cmp.Or(m.Account.Name, m.Account.Email), true
				}
			}
			if !found {
				return fmt.Errorf("%w: no member with id %s", action.ErrNotFound, args[0])
			}

			if err := confirm(cmd, action.Get("member.remove"), yes, fmt.Sprintf("Remove %q from project %q?", name, slug), name); err != nil {
				return err
			}
			if err := action.RemoveMember(cmd.Context(), api, slug, id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%q removed from project %q.\n", name, slug)
			return nil
		},
	}
	remove.Flags().BoolVar(&yes, "yes", false, "remove without asking")
	member.AddCommand(remove)

	leave := &cobra.Command{
		Use:     "leave",
		Short:   "Leave the project (the API lets only a manager do this)",
		Args:    cli.Args(cobra.NoArgs),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			own, err := action.OwnAccount(cmd.Context(), api)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("member.leave"), yes, fmt.Sprintf("Leave project %q?", slug), ""); err != nil {
				return err
			}
			if err := action.RemoveMember(cmd.Context(), api, slug, own.Account.Id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "You left project %q.\n", slug)
			return nil
		},
	}
	leave.Flags().BoolVar(&yes, "yes", false, "leave without asking")
	member.AddCommand(leave)
	return member
}
