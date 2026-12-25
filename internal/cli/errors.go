package cli

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
)

// ErrUsage marks a mistake in how a command was called; it exits with code 2.
var ErrUsage = errors.New("usage error")

// APIError wraps a non-2xx API response so it can be rendered consistently.
type APIError struct {
	StatusCode int
	Body       []byte
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d: %s", e.StatusCode, clean(string(e.Body)))
}

// CheckStatus returns an *APIError for a response that is not 2xx.
func CheckStatus(status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	return &APIError{StatusCode: status, Body: body}
}

// Args makes the error of a cobra argument validator a usage error.
func Args(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return fmt.Errorf("%w: %w", ErrUsage, err)
		}
		return nil
	}
}

// ExitCode is the process exit code for the error a command returned: 0 done,
// 1 the API or the network failed, 2 wrong usage, 3 not signed in, 4 no permission.
func ExitCode(err error) int {
	apiErr, isAPI := errors.AsType[*APIError](err)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrUsage):
		return 2
	case errors.Is(err, ErrNotLoggedIn), isAPI && apiErr.StatusCode == http.StatusUnauthorized:
		return 3
	case isAPI && apiErr.StatusCode == http.StatusForbidden:
		return 4
	}
	return 1
}
