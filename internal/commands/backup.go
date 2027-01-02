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

// NewBackupCommand builds `trustattic backup`: list, get, restore, copy, hold and release.
func NewBackupCommand() *cobra.Command {
	var project, status, bucket, reason string
	var backupTypes, advanced []string
	var yes, held bool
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
			if cmd.Flags().Changed("held") {
				params.Held = &held
			}
			return showAll(cmd, action.BackupFetch(api, slug, params))
		},
	}
	list.Flags().Var(&scheduleIDs, "schedule-id", "only backups made by this schedule (repeatable)")
	list.Flags().Var(&resourceIDs, "resource-id", "only backups of this resource (repeatable)")
	list.Flags().Var(&connectionIDs, "connection-id", "only backups of this connection (repeatable)")
	list.Flags().Var(&runIDs, "run-id", "only backups of this run (repeatable)")
	list.Flags().StringSliceVar(&backupTypes, "backup-type", nil, "only backups of this type, such as disk (repeatable)")
	list.Flags().StringVar(&status, "status", "", "only backups with this status")
	list.Flags().BoolVar(&held, "held", false, "only backups that are held; --held=false for those that are not")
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
			return showOne(cmd, action.BackupFetch(api, slug, client.BackupGetParams{}), args[0])
		},
	})

	restore := &cobra.Command{
		Use:     "restore <id>",
		Short:   "Restore a backup that can be restored",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: backup id: %w", cli.ErrUsage, err)
			}
			body, err := action.RestoreBody(advanced)
			if err != nil {
				return err
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			all, err := action.ListAll(cmd.Context(), action.BackupFetch(api, slug, client.BackupGetParams{}))
			if err != nil {
				return fmt.Errorf("list: %w", err)
			}
			found, err := action.Find(all, args[0])
			if err != nil {
				return err
			}
			var row map[string]any
			if err := json.Unmarshal(found, &row); err != nil {
				return fmt.Errorf("parse backup: %w", err)
			}
			if reason := action.NotRestorable(row); reason != "" {
				return fmt.Errorf("backup %s cannot be restored: %s", args[0], reason)
			}

			if err := confirm(cmd, action.Get("backup.restore"), yes, "Restore backup "+args[0]+"?", ""); err != nil {
				return err
			}
			restored, err := action.RestoreBackup(cmd.Context(), api, slug, id, body)
			if err != nil {
				return err
			}
			return show(cmd, restored)
		},
	}
	restore.Flags().BoolVar(&yes, "yes", false, "restore without asking")
	restore.Flags().StringArrayVar(&advanced, "advanced", nil, "optional restore field as name=value, with the API's names: name, zone, volume_type, kms_key_id, size_gb, iops, throughput_mibps (disk) or network_ref (database); repeatable")
	backup.AddCommand(restore)

	copyBackup := &cobra.Command{
		Use:     "copy <id>",
		Short:   "Copy a backup to a bucket; it writes data in your cloud account and costs money",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: backup id: %w", cli.ErrUsage, err)
			}
			if bucket == "" {
				return fmt.Errorf("%w: --bucket is needed: the bucket that receives the copy", cli.ErrUsage)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}

			if err := confirm(cmd, action.Get("backup.copy"), yes, "Copy backup "+args[0]+" to bucket "+bucket+"?", ""); err != nil {
				return err
			}
			copied, err := action.CopyBackup(cmd.Context(), api, slug, id, bucket)
			if err != nil {
				return err
			}
			return show(cmd, copied)
		},
	}
	copyBackup.Flags().StringVar(&bucket, "bucket", "", "bucket that receives the copy")
	copyBackup.Flags().BoolVar(&yes, "yes", false, "copy without asking")
	backup.AddCommand(copyBackup)

	hold := &cobra.Command{
		Use:     "hold <id>",
		Short:   "Keep a backup from retention until it is released; on a held backup it changes the reason",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: backup id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("backup.hold"), yes, "Hold backup "+id.String()+"?", ""); err != nil {
				return err
			}
			kept, err := action.HoldBackup(cmd.Context(), api, slug, id, reason)
			if err != nil {
				return err
			}
			return show(cmd, kept)
		},
	}
	hold.Flags().StringVar(&reason, "reason", "", "why it is held, shown to everyone who can view the backup")
	hold.Flags().BoolVar(&yes, "yes", false, "hold without asking")
	backup.AddCommand(hold)

	release := &cobra.Command{
		Use:     "release <id>",
		Short:   "Release a held backup; retention may delete it from its next run",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: backup id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("backup.release"), yes, "Release backup "+args[0]+"?", ""); err != nil {
				return err
			}
			released, err := action.ReleaseBackup(cmd.Context(), api, slug, id)
			if err != nil {
				return err
			}
			return show(cmd, released)
		},
	}
	release.Flags().BoolVar(&yes, "yes", false, "release without asking")
	backup.AddCommand(release)
	return backup
}

// NewCopyCommand builds `trustattic copy`: list.
func NewCopyCommand() *cobra.Command {
	var project string
	copies := group("copy", "Copies of backups")
	copies.PersistentFlags().StringVar(&project, "project", "", projectUsage)

	copies.AddCommand(&cobra.Command{
		Use:   "list <backup-id>",
		Short: "List the copies of a backup, newest first",
		Args:  cli.Args(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: backup id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			return showAll(cmd, action.CopyFetch(api, slug, id))
		},
	})
	return copies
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
			return showAll(cmd, action.RestoreFetch(api, slug, client.RestoreGetParams{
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
			return showOne(cmd, action.RestoreFetch(api, slug, client.RestoreGetParams{}), args[0])
		},
	})
	return restore
}
