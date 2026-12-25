package commands_test

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/commands"
)

func TestRegister_RootRunsTheAppAndPrintsHelpWithoutATerminal(t *testing.T) {
	root := &cobra.Command{Use: "trustattic"}
	commands.Register(root)
	require.NotNil(t, root.RunE, "no arguments must open the app")

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(nil)
	require.NoError(t, root.Execute())
	require.Contains(t, out.String(), "Available Commands")
}
