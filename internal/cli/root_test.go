package cli_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestNewRootCommand_HasNameAndOutputFlag(t *testing.T) {
	root := cli.NewRootCommand()
	require.Equal(t, "trustattic", root.Use)

	flag := root.PersistentFlags().Lookup("output")
	require.NotNil(t, flag, "expected a persistent --output flag")
}

func TestNewRootCommand_OutputFlagHasShorthandO(t *testing.T) {
	root := cli.NewRootCommand()

	flag := root.PersistentFlags().Lookup("output")
	require.NotNil(t, flag)
	require.Equal(t, "o", flag.Shorthand, "the design spec documents both --output json and -o json")
	require.Same(t, flag, root.PersistentFlags().ShorthandLookup("o"))
}

func TestNewRootCommand_RejectsUnknownOutputValue(t *testing.T) {
	root := cli.NewRootCommand()
	root.SetArgs([]string{"--output", "xml"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.RunE = func(cmd *cobra.Command, args []string) error { return nil }

	err := root.Execute()
	require.Error(t, err, "an unsupported --output value must not silently fall back to styled output")
	require.Contains(t, err.Error(), `unknown --output value "xml"`)
	require.ErrorIs(t, err, cli.ErrUsage)
}

func TestNewRootCommand_AcceptsEveryOutputValue(t *testing.T) {
	for _, args := range [][]string{{}, {"--output", "json"}, {"-o", "json"}, {"-o", "table"}, {"-o", "yaml"}} {
		root := cli.NewRootCommand()
		root.SetArgs(args)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.RunE = func(cmd *cobra.Command, args []string) error { return nil }

		require.NoErrorf(t, root.Execute(), "args %v", args)
	}
}

func TestNewRootCommand_UnknownFlagIsUsage(t *testing.T) {
	root := cli.NewRootCommand()
	root.SetArgs([]string{"--nope"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	err := root.Execute()
	require.ErrorIs(t, err, cli.ErrUsage)
	require.Equal(t, 2, cli.ExitCode(err))
}

func TestNewRootCommand_UnknownCommandIsUsage(t *testing.T) {
	root := cli.NewRootCommand()
	root.AddCommand(&cobra.Command{Use: "known", RunE: func(*cobra.Command, []string) error { return nil }})
	root.SetArgs([]string{"unknown"})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	err := root.Execute()
	require.ErrorIs(t, err, cli.ErrUsage)
	require.Contains(t, err.Error(), `unknown command "unknown"`)
}

func TestNewRootCommand_NoArgumentsPrintsHelp(t *testing.T) {
	root := cli.NewRootCommand()
	root.AddCommand(&cobra.Command{Use: "known", Short: "a known command", RunE: func(*cobra.Command, []string) error { return nil }})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs([]string{})

	require.NoError(t, root.Execute())
	require.Contains(t, out.String(), "known")
}
