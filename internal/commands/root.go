package commands

import "github.com/spf13/cobra"

// Register attaches every hand-written command onto root, and makes the root
// command with no arguments open the app.
func Register(root *cobra.Command) {
	root.RunE = runApp
	root.AddCommand(NewLoginCommand())
	root.AddCommand(NewLogoutCommand())
	root.AddCommand(NewUseCommand())
}
