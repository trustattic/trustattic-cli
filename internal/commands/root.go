package commands

import "github.com/spf13/cobra"

// Register attaches every hand-written command onto root.
func Register(root *cobra.Command) {
	root.AddCommand(NewLoginCommand())
	root.AddCommand(NewLogoutCommand())
	root.AddCommand(NewWhoamiCommand())
	root.AddCommand(NewUseCommand())
	root.AddCommand(NewProjectCommand())
	root.AddCommand(NewMemberCommand())
	root.AddCommand(NewConnectionCommand())
	root.AddCommand(NewResourceCommand())
	root.AddCommand(NewScheduleCommand())
	root.AddCommand(NewBackupCommand())
	root.AddCommand(NewRestoreCommand())
	root.AddCommand(NewActivityCommand())
	root.AddCommand(NewAccountCommand())
	root.AddCommand(NewTokenCommand())
}
