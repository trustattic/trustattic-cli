package commands

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const projectUsage = "slug of the project (default: the one set with `trustattic use`)"

// group builds a command that only holds subcommands; given an unknown one it fails with a usage error.
func group(use, short string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cli.Args(cobra.NoArgs),
		RunE:  func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
}

// connect loads the config and builds the API client.
func connect() (*client.ClientWithResponses, cli.Config, error) {
	cfg, err := cli.LoadConfig()
	if err != nil {
		return nil, cli.Config{}, err
	}
	api, err := cli.NewAPIClient(cfg)
	if err != nil {
		return nil, cli.Config{}, err
	}
	return api, cfg, nil
}

// scoped is connect plus the slug of the project the command works in: --project, else `trustattic use`.
func scoped(project string) (*client.ClientWithResponses, string, error) {
	api, cfg, err := connect()
	if err != nil {
		return nil, "", err
	}
	if project == "" {
		project = cfg.CurrentProject
	}
	if project == "" {
		return nil, "", fmt.Errorf("%w: no project set: pass --project or run `trustattic use <project>`", cli.ErrUsage)
	}
	return api, project, nil
}

// page turns the answer of a plain client call into what an action.Fetch returns.
func page(resp *http.Response, err error) ([]byte, int, error) {
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return body, resp.StatusCode, err
}

// show prints a body in the format --output asks for.
func show(cmd *cobra.Command, body []byte) error {
	out, err := cmd.Flags().GetString("output")
	if err != nil {
		return err
	}
	mode, err := cli.ParseMode(out)
	if err != nil {
		return err
	}
	return cli.Render(cmd.OutOrStdout(), mode, term.IsTerminal(int(os.Stdout.Fd())), body)
}

// showAll prints every item of a list.
func showAll(cmd *cobra.Command, fetch action.Fetch) error {
	body, err := action.ListAll(cmd.Context(), fetch)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	return show(cmd, body)
}

// showOne prints the item of a list that has the id, for resources the API cannot read one by one.
func showOne(cmd *cobra.Command, fetch action.Fetch, id string) error {
	body, err := action.ListAll(cmd.Context(), fetch)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	item, err := action.Find(body, id)
	if err != nil {
		return err
	}
	return show(cmd, item)
}

// strs returns the values as a filter, or nil when there are none.
func strs[T ~string](values []string) *[]T {
	if len(values) == 0 {
		return nil
	}
	out := make([]T, len(values))
	for i, v := range values {
		out[i] = T(v)
	}
	return &out
}

// uuidList is a repeatable flag whose values are UUIDs; "a,b" is two values.
type uuidList []uuid.UUID

func (l *uuidList) Set(value string) error {
	for _, v := range strings.Split(value, ",") {
		id, err := uuid.Parse(v)
		if err != nil {
			return err
		}
		*l = append(*l, id)
	}
	return nil
}

func (l *uuidList) String() string { return fmt.Sprint([]uuid.UUID(*l)) }

func (l *uuidList) Type() string { return "uuid" }

// filter returns the values as a query filter, or nil when the flag was not given.
func (l uuidList) filter() *[]uuid.UUID {
	if len(l) == 0 {
		return nil
	}
	values := []uuid.UUID(l)
	return &values
}
