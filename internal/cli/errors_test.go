package cli_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestAPIError_ErrorIncludesStatusAndBody(t *testing.T) {
	err := &cli.APIError{StatusCode: 404, Body: []byte(`{"message":"not found"}`)}
	require.Contains(t, err.Error(), "404")
	require.Contains(t, err.Error(), "not found")
}

func TestCheckStatus(t *testing.T) {
	require.NoError(t, cli.CheckStatus(200, nil))
	require.NoError(t, cli.CheckStatus(204, nil))

	err := cli.CheckStatus(403, []byte(`{"message":"no"}`))
	require.Equal(t, 4, cli.ExitCode(err))
	require.Contains(t, err.Error(), "no")
}

func TestExitCode(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"done":               {nil, 0},
		"network":            {errors.New("dial tcp: refused"), 1},
		"server error":       {&cli.APIError{StatusCode: 500}, 1},
		"not found":          {&cli.APIError{StatusCode: 404}, 1},
		"usage":              {fmt.Errorf("%w: unknown flag", cli.ErrUsage), 2},
		"not signed in":      {cli.ErrNotLoggedIn, 3},
		"token refused":      {&cli.APIError{StatusCode: 401}, 3},
		"no permission":      {&cli.APIError{StatusCode: 403}, 4},
		"wrapped no access":  {fmt.Errorf("list: %w", &cli.APIError{StatusCode: 403}), 4},
		"wrapped not signed": {fmt.Errorf("client: %w", cli.ErrNotLoggedIn), 3},
	} {
		require.Equal(t, tc.want, cli.ExitCode(tc.err), name)
	}
}

func TestArgs_WrapsTheValidatorErrorAsUsage(t *testing.T) {
	validate := cli.Args(cobra.ExactArgs(1))

	require.NoError(t, validate(&cobra.Command{Use: "get"}, []string{"id"}))
	err := validate(&cobra.Command{Use: "get"}, nil)
	require.ErrorIs(t, err, cli.ErrUsage)
	require.Contains(t, err.Error(), "accepts 1 arg(s)")
}

func TestAPIError_ErrorRemovesControlCharactersFromTheBody(t *testing.T) {
	err := &cli.APIError{StatusCode: 500, Body: []byte("bad \x1b[31mname\x07\u009b")}
	require.Equal(t, "API error 500: bad [31mname", err.Error())
}
