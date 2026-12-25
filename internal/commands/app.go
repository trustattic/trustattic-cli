package commands

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/tui"
	"golang.org/x/term"
)

// runApp opens the app. Without a terminal there is nobody to answer it, so a script gets the help.
func runApp(cmd *cobra.Command, args []string) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return cmd.Help()
	}
	cfg, err := cli.LoadConfig()
	if err != nil {
		return err
	}
	api, err := cli.NewAPIClient(cfg)
	if err != nil {
		return err
	}
	return tui.Run(cmd.Context(), api, cfg.CurrentProject)
}
