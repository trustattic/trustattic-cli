package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// NewScheduleCommand builds `trustattic schedule`: list, get, history, create, update, run, pause, resume and delete.
func NewScheduleCommand() *cobra.Command {
	var project string
	var statuses []string
	var yesRun, yesPause, yesDelete bool
	var create, update scheduleFlags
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
			return showAll(cmd, action.ScheduleFetch(api, slug, client.ScheduleGetParams{Status: strs[client.ScheduleStatus](statuses)}))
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
			return showOne(cmd, action.ScheduleFetch(api, slug, client.ScheduleGetParams{}), args[0])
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
			body, status, err := action.HistoryFetch(api, slug, id)(cmd.Context(), nil)
			if err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			if err := cli.CheckStatus(status, body); err != nil {
				return fmt.Errorf("schedule history: %w", err)
			}
			return show(cmd, body)
		},
	})

	createCmd := &cobra.Command{
		Use:     "create",
		Short:   "Create a schedule from flags or a file",
		Long:    scheduleLong + "\nChoosing no resources is refused; --all-resources backs up every resource of the project.",
		Args:    cli.Args(cobra.NoArgs),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			fields, patch, err := create.body(cmd)
			if err != nil {
				return err
			}
			if create.file == "" && !fields.WholeProject && !fields.ChoosesResources() {
				return fmt.Errorf("%w: no resources chosen: pass --connection, --region, --provider-region, --resource-type, --tag or --resource-id, or --all-resources for the whole project", cli.ErrUsage)
			}
			question, err := scheduleQuestion(strings.TrimSpace("Create schedule "+fields.Name)+"?", fields)
			if err != nil {
				return err
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.create"), create.yes, question, ""); err != nil {
				return err
			}
			body, err := action.CreateSchedule(cmd.Context(), api, slug, patch)
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	create.add(createCmd, "create")
	schedule.AddCommand(createCmd)

	updateCmd := &cobra.Command{
		Use:     "update <id>",
		Short:   "Change a schedule with flags or a file; what you leave out stays as it is",
		Long:    scheduleLong + "\nA file is a merge patch: its fields replace the schedule's, `null` removes one. A paused schedule is not edited: resume it first.",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			fields, patch, err := update.body(cmd)
			if err != nil {
				return err
			}
			if string(patch) == "{}" {
				return fmt.Errorf("%w: nothing to change: pass a flag or --file", cli.ErrUsage)
			}
			question, err := scheduleQuestion("Update schedule "+args[0]+"?", fields)
			if err != nil {
				return err
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.update"), update.yes, question, ""); err != nil {
				return err
			}
			body, err := action.UpdateSchedule(cmd.Context(), api, slug, id, patch)
			if errors.Is(err, action.ErrSchedulePaused) {
				return fmt.Errorf("%w: resume it first with `trustattic schedule resume %s`", err, args[0])
			}
			if err != nil {
				return err
			}
			return show(cmd, body)
		},
	}
	update.add(updateCmd, "update")
	schedule.AddCommand(updateCmd)

	run := &cobra.Command{
		Use:     "run <id>",
		Short:   "Run a schedule now; it creates backups and costs money",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.run"), yesRun, "Run schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			if err := action.RunSchedule(cmd.Context(), api, slug, id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s is running.\n", args[0])
			return nil
		},
	}
	run.Flags().BoolVar(&yesRun, "yes", false, "run without asking")
	schedule.AddCommand(run)

	pause := &cobra.Command{
		Use:     "pause <id>",
		Short:   "Pause a schedule: it stops running until it is resumed",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.pause"), yesPause, "Pause schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			body, err := action.SetScheduleStatusBody(cmd.Context(), api, slug, id, client.DISABLED)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("output") {
				return show(cmd, body)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s paused.\n", args[0])
			return nil
		},
	}
	pause.Flags().BoolVar(&yesPause, "yes", false, "pause without asking")
	schedule.AddCommand(pause)

	schedule.AddCommand(&cobra.Command{
		Use:     "resume <id>",
		Short:   "Resume a paused schedule",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			body, err := action.SetScheduleStatusBody(cmd.Context(), api, slug, id, client.ENABLED)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("output") {
				return show(cmd, body)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s resumed.\n", args[0])
			return nil
		},
	})

	del := &cobra.Command{
		Use:     "delete <id>",
		Short:   "Delete a schedule that has never run",
		Args:    cli.Args(cobra.ExactArgs(1)),
		PreRunE: refuseInReadOnly,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := uuid.Parse(args[0])
			if err != nil {
				return fmt.Errorf("%w: schedule id: %w", cli.ErrUsage, err)
			}
			api, slug, err := scoped(project)
			if err != nil {
				return err
			}
			if err := confirm(cmd, action.Get("schedule.delete"), yesDelete, "Delete schedule "+args[0]+"?", ""); err != nil {
				return err
			}
			err = action.DeleteSchedule(cmd.Context(), api, slug, id)
			if errors.Is(err, action.ErrScheduleHasRun) {
				return fmt.Errorf("%w: pause it instead with `trustattic schedule pause %s`", err, args[0])
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Schedule %s deleted.\n", args[0])
			return nil
		},
	}
	del.Flags().BoolVar(&yesDelete, "yes", false, "delete without asking")
	schedule.AddCommand(del)
	return schedule
}

const scheduleLong = `A schedule is a selector (which resources), a frequency in UTC (--preset hourly, daily, weekly or monthly, or --cron), backup types and a retention.
Backup types are resource_type=backup_type, as the API names them. --file takes a full or partial schedule as JSON or YAML, or - for standard input, and replaces all other flags.`

// scheduleFieldFlags are the flags that make the fields of a schedule; --file excludes them all.
var scheduleFieldFlags = []string{"name", "cron", "preset", "connection", "region", "provider-region", "resource-type", "tag", "resource-id", "all-resources", "backup-type", "retention-days", "retention-amount", "copy-region", "export-bucket"}

// scheduleFlags are the flags of `schedule create` and `schedule update`.
type scheduleFlags struct {
	file               string
	name, cron, preset string
	connections        []string
	regions            []string
	providerRegions    []string
	resourceTypes      []string
	tags               []string
	resourceIDs        []string
	allResources       bool
	backupTypes        []string
	retentionDays      int
	retentionAmount    int
	copyRegion         string
	exportBucket       string
	yes                bool
}

func (f *scheduleFlags) add(cmd *cobra.Command, verb string) {
	flags := cmd.Flags()
	flags.StringVar(&f.file, "file", "", "the schedule as a JSON or YAML file, or - for standard input")
	flags.StringVar(&f.name, "name", "", "name of the schedule")
	flags.StringVar(&f.cron, "cron", "", "cron expression in UTC")
	flags.StringVar(&f.preset, "preset", "", "hourly, daily, weekly or monthly, in UTC")
	flags.StringSliceVar(&f.connections, "connection", nil, "select the resources of this connection id (repeatable)")
	flags.StringSliceVar(&f.regions, "region", nil, "select the resources in this region (repeatable)")
	flags.StringSliceVar(&f.providerRegions, "provider-region", nil, "select the resources in this provider region, such as eu-west-1 (repeatable)")
	flags.StringSliceVar(&f.resourceTypes, "resource-type", nil, "select the resources of this type (repeatable)")
	flags.StringSliceVar(&f.tags, "tag", nil, "select the resources with this tag, key or key:value; all tags must match (repeatable)")
	flags.StringSliceVar(&f.resourceIDs, "resource-id", nil, "select this resource id (repeatable)")
	flags.BoolVar(&f.allResources, "all-resources", false, "select every resource of the project, now and later")
	flags.StringSliceVar(&f.backupTypes, "backup-type", nil, "resource_type=backup_type to make (repeatable)")
	flags.IntVar(&f.retentionDays, "retention-days", 0, "delete backups older than this many days")
	flags.IntVar(&f.retentionAmount, "retention-amount", 0, "keep at most this many of the newest backups")
	remove := ""
	if verb == "update" {
		remove = `; "" removes it`
	}
	flags.StringVar(&f.copyRegion, "copy-region", "", "copy each backup to this provider region, such as eu-central-1"+remove)
	flags.StringVar(&f.exportBucket, "export-bucket", "", "export each database snapshot to this bucket; needs every backup type to be DATABASE_SNAPSHOT"+remove)
	flags.BoolVar(&f.yes, "yes", false, verb+" without asking")
}

// body is the fields the flags give and the JSON the command sends: the file, or the patch of the fields.
func (f *scheduleFlags) body(cmd *cobra.Command) (action.ScheduleFields, []byte, error) {
	if f.file != "" {
		if i := slices.IndexFunc(scheduleFieldFlags, cmd.Flags().Changed); i >= 0 {
			return action.ScheduleFields{}, nil, fmt.Errorf("%w: --file replaces --%s and the other field flags: use one or the other", cli.ErrUsage, scheduleFieldFlags[i])
		}
		var raw []byte
		var err error
		if f.file == "-" {
			raw, err = io.ReadAll(cmd.InOrStdin())
		} else {
			raw, err = os.ReadFile(f.file)
		}
		if err != nil {
			return action.ScheduleFields{}, nil, fmt.Errorf("read %s: %w", f.file, err)
		}
		var doc any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return action.ScheduleFields{}, nil, fmt.Errorf("%w: parse %s: %w", cli.ErrUsage, f.file, err)
		}
		body, err := json.Marshal(doc)
		if err != nil {
			return action.ScheduleFields{}, nil, fmt.Errorf("%w: %s: %w", cli.ErrUsage, f.file, err)
		}
		return action.ScheduleFields{}, body, nil
	}

	fields := action.ScheduleFields{
		Name: f.name, Frequency: f.cron, WholeProject: f.allResources, ConnectionIDs: f.connections, Regions: f.regions,
		ProviderRegions: f.providerRegions, ResourceTypes: f.resourceTypes, Tags: f.tags, ResourceIDs: f.resourceIDs, BackupTypes: f.backupTypes,
	}
	switch {
	case f.cron != "" && f.preset != "":
		return fields, nil, fmt.Errorf("%w: --cron and --preset are two ways to say the same: use one", cli.ErrUsage)
	case f.preset != "" && action.CronOf(f.preset) == f.preset:
		return fields, nil, fmt.Errorf("%w: --preset %q is not hourly, daily, weekly or monthly: use --cron for another", cli.ErrUsage, f.preset)
	case fields.WholeProject && fields.ChoosesResources():
		return fields, nil, fmt.Errorf("%w: --all-resources selects everything: it goes with no other selector flag", cli.ErrUsage)
	}
	if f.preset != "" {
		fields.Frequency = f.preset
	}
	if cmd.Flags().Changed("retention-days") {
		fields.RetentionDays = &f.retentionDays
	}
	if cmd.Flags().Changed("retention-amount") {
		fields.RetentionAmount = &f.retentionAmount
	}
	// An empty value removes the setting, and a new schedule has none.
	updating := cmd.Name() == "update"
	if cmd.Flags().Changed("copy-region") && (f.copyRegion != "" || updating) {
		fields.CopyRegion = &f.copyRegion
	}
	if cmd.Flags().Changed("export-bucket") && (f.exportBucket != "" || updating) {
		fields.ExportBucket = &f.exportBucket
	}
	patch, err := fields.Patch()
	return fields, patch, err
}

// scheduleQuestion is what the confirmation says: the whole project when it is chosen, and the next runs of the frequency.
func scheduleQuestion(question string, fields action.ScheduleFields) (string, error) {
	if fields.WholeProject {
		question += " This backs up every resource of the project, and each one added later."
	}
	if fields.CopyRegion != nil && *fields.CopyRegion != "" {
		question += " Each backup is copied to " + *fields.CopyRegion + ", which costs money."
	}
	if fields.ExportBucket != nil && *fields.ExportBucket != "" {
		question += " Each database snapshot is exported to the bucket " + *fields.ExportBucket + ", which costs money."
	}
	if fields.Frequency != "" {
		runs, err := action.NextRuns(action.CronOf(fields.Frequency), time.Now().UTC(), 3)
		if err != nil {
			return "", err
		}
		question += " Next runs: " + action.FormatRuns(runs) + "."
	}
	return question, nil
}
