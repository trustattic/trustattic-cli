package commands

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

func backupFetch(api *client.ClientWithResponses, slug string, params client.BackupGetParams) action.Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		return page(api.BackupGet(ctx, slug, &params))
	}
}

func restoreFetch(api *client.ClientWithResponses, slug string, params client.RestoreGetParams) action.Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		return page(api.RestoreGet(ctx, slug, &params))
	}
}

// NewBackupCommand builds `trustattic backup`: list and get.
func NewBackupCommand() *cobra.Command {
	var project, status string
	var backupTypes []string
	var scheduleIDs, resourceIDs, connectionIDs, runIDs uuidList
	backup := group("backup", "Backups")
	backup.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the backups of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			params := client.BackupGetParams{
				ScheduleId:   scheduleIDs.filter(),
				ResourceId:   resourceIDs.filter(),
				ConnectionId: connectionIDs.filter(),
				RunId:        runIDs.filter(),
				BackupType:   strs[string](backupTypes),
			}
			if status != "" {
				params.Status = &status
			}
			return showAll(cmd, backupFetch(api, slug, params))
		},
	}
	list.Flags().Var(&scheduleIDs, "schedule-id", "only backups made by this schedule (repeatable)")
	list.Flags().Var(&resourceIDs, "resource-id", "only backups of this resource (repeatable)")
	list.Flags().Var(&connectionIDs, "connection-id", "only backups of this connection (repeatable)")
	list.Flags().Var(&runIDs, "run-id", "only backups of this run (repeatable)")
	list.Flags().StringSliceVar(&backupTypes, "backup-type", nil, "only backups of this type, such as disk (repeatable)")
	list.Flags().StringVar(&status, "status", "", "only backups with this status")
	backup.AddCommand(list)

	backup.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a backup",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, backupFetch(api, slug, client.BackupGetParams{}), args[0])
		},
	})
	return backup
}

// NewRestoreCommand builds `trustattic restore`: list and get.
func NewRestoreCommand() *cobra.Command {
	var project string
	var statuses []string
	var backupIDs, restoredResourceIDs, originalResourceIDs uuidList
	restore := group("restore", "Restores of backups")
	restore.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	list := &cobra.Command{
		Use:   "list",
		Short: "List the restores of the project",
		Args:  cli.Args(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, restoreFetch(api, slug, client.RestoreGetParams{
				BackupId:           backupIDs.filter(),
				RestoredResourceId: restoredResourceIDs.filter(),
				OriginalResourceId: originalResourceIDs.filter(),
				Status:             strs[client.BackupRestoreStatus](statuses),
			}))
		},
	}
	list.Flags().Var(&backupIDs, "backup-id", "only restores of this backup (repeatable)")
	list.Flags().Var(&restoredResourceIDs, "restored-resource-id", "only restores that created this resource (repeatable)")
	list.Flags().Var(&originalResourceIDs, "original-resource-id", "only restores of backups of this resource (repeatable)")
	list.Flags().StringSliceVar(&statuses, "status", nil, "only restores with this status (repeatable)")
	restore.AddCommand(list)

	restore.AddCommand(&cobra.Command{
		Use:   "get <id>",
		Short: "Show a restore",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showOne(cmd, restoreFetch(api, slug, client.RestoreGetParams{}), args[0])
		},
	})
	return restore
}
