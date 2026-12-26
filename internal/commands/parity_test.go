package commands_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/tui"
)

func TestEveryViewingActionIsACommand(t *testing.T) {
	root := newRoot()
	for _, a := range action.All {
		path := strings.Split(a.ID, ".")

		found, _, err := root.Find(path)

		require.NoError(t, err, a.ID)
		require.Equal(t, path[1], found.Name(), a.ID)
		require.Equal(t, path[0], found.Parent().Name(), a.ID)
	}
}

// idOf is the id of an item of a list: its own, or its account's.
func idOf(t *testing.T, item map[string]any) string {
	t.Helper()
	if id, ok := item["id"].(string); ok {
		return id
	}
	account, ok := item["account"].(map[string]any)
	require.True(t, ok, "item with no id: %v", item)
	return account["id"].(string)
}

func TestCommandsAndScreensShowTheSameRows(t *testing.T) {
	const (
		connID  = id1
		goneID  = id2
		schedID = id3
		meID    = id4
	)
	account := fmt.Sprintf(`{"account":{"id":%q,"name":"Jane","email":"jane@example.com","type":"USER","status":"ACTIVE"},"permissions_scope":[]}`, meID)
	routes := map[string]string{
		"/project":                                       envelope(item(id1), item(id2)),
		"/project/acme":                                  fmt.Sprintf(`{"id":%q,"slug":"acme","name":"Acme","active":true}`, id1),
		"/project/acme/accounts":                         envelope(account),
		"/project/acme/connection":                       envelope(item(connID)),
		"/project/acme/resource":                         envelope(item(id1), item(id2)),
		"/project/acme/schedule":                         envelope(fmt.Sprintf(`{"id":%q,"name":"nightly","selector":{"connection_ids":[%q,%q]}}`, schedID, connID, goneID)),
		"/project/acme/schedule/" + schedID + "/history": envelope(item(id1)),
		"/project/acme/backup":                           envelope(item(id1), item(id2)),
		"/project/acme/restore":                          envelope(item(id1)),
		"/activity-log":                                  envelope(item(id1), item(id2)),
		"/account":                                       envelope(account),
		"/account/" + meID + "/token":                    envelope(item(id1)),
	}

	for _, c := range []struct {
		view    string
		command []string
		filters map[string]string
	}{
		{"projects", []string{"project", "list"}, nil},
		{"members", []string{"member", "list", "--project", "acme"}, nil},
		{"connections", []string{"connection", "list", "--project", "acme"}, nil},
		{"resources", []string{"resource", "list", "--project", "acme"}, nil},
		{"schedules", []string{"schedule", "list", "--project", "acme"}, nil},
		{"runs", []string{"schedule", "history", schedID, "--project", "acme"}, map[string]string{"schedule_id": schedID}},
		{"backups", []string{"backup", "list", "--project", "acme"}, nil},
		{"restores", []string{"restore", "list", "--project", "acme"}, nil},
		{"activity", []string{"activity", "list"}, nil},
		{"accounts", []string{"account", "list"}, nil},
		{"tokens", []string{"token", "list", "--account-id", meID}, map[string]string{"account_id": meID}},
	} {
		t.Run(c.view, func(t *testing.T) {
			calls := platform(t, routes)
			api, err := cli.NewAPIClient(cli.Config{})
			require.NoError(t, err)
			var view tui.View
			for _, v := range tui.Views(api) {
				if v.Name == c.view {
					view = v
				}
			}
			require.NotEmpty(t, view.Name, "no screen %s", c.view)

			out, err := execute(t, append(c.command, "-o", "json")...)
			require.NoError(t, err)
			var fromCommand struct{ Data []map[string]any }
			require.NoError(t, json.Unmarshal([]byte(out), &fromCommand), out)
			commandCalls := slices.Clone(*calls)

			page, err := view.Fetch(context.Background(), tui.Query{Project: "acme", Page: 1, PerPage: 100, Filters: c.filters})
			require.NoError(t, err)

			var commandIDs, screenIDs []string
			for _, item := range fromCommand.Data {
				commandIDs = append(commandIDs, idOf(t, item))
			}
			for _, r := range page.Rows {
				screenIDs = append(screenIDs, idOf(t, r))
			}
			require.NotEmpty(t, commandIDs)
			require.Equal(t, commandIDs, screenIDs)

			var screenPaths []string
			for _, call := range (*calls)[len(commandCalls):] {
				screenPaths = append(screenPaths, call.Path)
			}
			for _, call := range commandCalls {
				require.Contains(t, screenPaths, call.Path, "the screen reads what the command reads")
			}
		})
	}
}

func TestScheduleCommandsShowDeletedConnections(t *testing.T) {
	const (
		connID  = id1
		goneID  = id2
		schedID = id3
	)
	platform(t, map[string]string{
		"/project/acme/schedule":   envelope(fmt.Sprintf(`{"id":%q,"name":"nightly","selector":{"connection_ids":[%q,%q]}}`, schedID, connID, goneID)),
		"/project/acme/connection": envelope(item(connID)),
	})

	for _, args := range [][]string{
		{"schedule", "list", "--project", "acme", "-o", "json"},
		{"schedule", "get", schedID, "--project", "acme", "-o", "json"},
	} {
		out, err := execute(t, args...)
		require.NoError(t, err)
		require.Contains(t, out, `"missing_connection_ids"`, args)
		require.Contains(t, out, goneID, args)
	}
}
