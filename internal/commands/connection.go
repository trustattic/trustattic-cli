package commands

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

func connectionFetch(api *client.ClientWithResponses, slug string, params client.ConnectionGetParams) action.Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		return page(api.ConnectionGet(ctx, slug, &params))
	}
}

func resourceFetch(api *client.ClientWithResponses, slug string, params client.ResourceGetParams) action.Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		return page(api.ResourceGet(ctx, slug, &params))
	}
}

// NewConnectionCommand builds `trustattic connection`: list and get.
func NewConnectionCommand() *cobra.Command {
	var project string
	var providerKinds, statuses []string
	connection := group("connection", "Connections to cloud accounts")
	connection.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the connections of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, connectionFetch(api, slug, client.ConnectionGetParams{
				ProviderKind: strs[string](providerKinds),
				Status:       strs[client.ConnectionStatus](statuses),
			}))
		},
	}
	list.Flags().StringSliceVar(&providerKinds, "provider-kind", nil, "only connections of this provider, such as aws (repeatable)")
	list.Flags().StringSliceVar(&statuses, "status", nil, "only connections with this status (repeatable)")
	connection.AddCommand(list)

	connection.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a connection",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, connectionFetch(api, slug, client.ConnectionGetParams{}), args[0])
		},
	})
	return connection
}

// NewResourceCommand builds `trustattic resource`: list and get.
func NewResourceCommand() *cobra.Command {
	var project string
	var providerKinds, resourceTypes, regions, providerRegions, tags, statuses []string
	var connectionIDs, hasBackupByScheduleIDs uuidList
	resource := group("resource", "Resources found in the connections")
	resource.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the resources of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, resourceFetch(api, slug, client.ResourceGetParams{
				ProviderKind:          strs[string](providerKinds),
				ConnectionId:          connectionIDs.filter(),
				ResourceType:          strs[string](resourceTypes),
				Region:                strs[string](regions),
				ProviderRegion:        strs[string](providerRegions),
				Tags:                  strs[string](tags),
				HasBackupByScheduleId: hasBackupByScheduleIDs.filter(),
				Status:                strs[client.ResourceStatus](statuses),
			}))
		},
	}
	list.Flags().StringSliceVar(&providerKinds, "provider-kind", nil, "only resources of this provider (repeatable)")
	list.Flags().Var(&connectionIDs, "connection-id", "only resources of this connection (repeatable)")
	list.Flags().StringSliceVar(&resourceTypes, "resource-type", nil, "only resources of this type (repeatable)")
	list.Flags().StringSliceVar(&regions, "region", nil, "only resources in this normalized region, such as europe-west (repeatable)")
	list.Flags().StringSliceVar(&providerRegions, "provider-region", nil, "only resources in this provider region, such as eu-west-1 (repeatable)")
	list.Flags().StringArrayVar(&tags, "tag", nil, "only resources with this tag, key:value or key; all given tags must match (repeatable)")
	list.Flags().Var(&hasBackupByScheduleIDs, "has-backup-by-schedule-id", "only resources that this schedule has backed up (repeatable)")
	list.Flags().StringSliceVar(&statuses, "status", nil, "only resources with this status (repeatable)")
	resource.AddCommand(list)

	resource.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a resource",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, resourceFetch(api, slug, client.ResourceGetParams{}), args[0])
		},
	})
	return resource
}
