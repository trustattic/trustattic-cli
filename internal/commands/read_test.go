package commands_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"golang.org/x/term"

	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/commands"
)

const (
	id1 = "11111111-1111-1111-1111-111111111111"
	id2 = "22222222-2222-2222-2222-222222222222"
	id3 = "33333333-3333-3333-3333-333333333333"
	id4 = "44444444-4444-4444-4444-444444444444"
)

type call struct {
	Path  string
	Query url.Values
	Token string
}

// platform serves canned JSON by path and records every request. A path that is
// not in routes answers 404.
func platform(t *testing.T, routes map[string]string) *[]call {
	t.Helper()
	calls := &[]call{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, call{r.URL.Path, r.URL.Query(), r.Header.Get("X-Auth-Token")})
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	isolate(t, srv.URL)
	return calls
}

// isolate points the CLI at apiURL, with a token and an empty config in a
// temporary home: on macOS the config dir comes from HOME, elsewhere from XDG_CONFIG_HOME.
func isolate(t *testing.T, apiURL string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("TRUSTATTIC_TOKEN", "test-token")
	t.Setenv("TRUSTATTIC_API_URL", apiURL)
}

func newRoot() *cobra.Command {
	root := cli.NewRootCommand()
	commands.Register(root)
	return root
}

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func envelope(items ...string) string {
	return fmt.Sprintf(`{"data":[%s],"meta":{"total":%d}}`, strings.Join(items, ","), len(items))
}

func item(id string) string { return fmt.Sprintf(`{"id":%q,"name":"n-%s"}`, id, id[:1]) }

func decodeIDs(t *testing.T, out string) []string {
	t.Helper()
	var list struct{ Data []struct{ ID string } }
	require.NoError(t, json.Unmarshal([]byte(out), &list), out)
	var ids []string
	for _, d := range list.Data {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestList_RequestAndFilters(t *testing.T) {
	for name, tc := range map[string]struct {
		args  []string
		path  string
		query map[string][]string
	}{
		"project": {[]string{"project", "list"}, "/project", nil},
		"member":  {[]string{"member", "list", "--project", "acme"}, "/project/acme/accounts", nil},
		"connection": {
			[]string{"connection", "list", "--project", "acme", "--provider-kind", "aws", "--status", "AVAILABLE", "--status", "FAILED"},
			"/project/acme/connection",
			map[string][]string{"provider_kind": {"aws"}, "status": {"AVAILABLE", "FAILED"}},
		},
		"resource": {
			[]string{
				"resource", "list", "--project", "acme", "--provider-kind", "aws", "--connection-id", id1, "--resource-type", "db",
				"--region", "europe-west", "--provider-region", "eu-west-1", "--tag", "env:prod", "--has-backup-by-schedule-id", id2, "--status", "AVAILABLE",
			},
			"/project/acme/resource",
			map[string][]string{
				"provider_kind": {"aws"}, "connection_id": {id1}, "resource_type": {"db"}, "region": {"europe-west"},
				"provider_region": {"eu-west-1"}, "tags": {"env:prod"}, "has_backup_by_schedule_id": {id2}, "status": {"AVAILABLE"},
			},
		},
		"schedule": {[]string{"schedule", "list", "--project", "acme", "--status", "ENABLED"}, "/project/acme/schedule", map[string][]string{"status": {"ENABLED"}}},
		"backup": {
			[]string{"backup", "list", "--project", "acme", "--schedule-id", id1, "--resource-id", id2, "--connection-id", id3, "--run-id", id4, "--backup-type", "disk", "--status", "AVAILABLE"},
			"/project/acme/backup",
			map[string][]string{"schedule_id": {id1}, "resource_id": {id2}, "connection_id": {id3}, "run_id": {id4}, "backup_type": {"disk"}, "status": {"AVAILABLE"}},
		},
		"restore": {
			[]string{"restore", "list", "--project", "acme", "--backup-id", id1, "--restored-resource-id", id2, "--original-resource-id", id3, "--status", "AVAILABLE"},
			"/project/acme/restore",
			map[string][]string{"backup_id": {id1}, "restored_resource_id": {id2}, "original_resource_id": {id3}, "status": {"AVAILABLE"}},
		},
		"activity": {
			[]string{
				"activity", "list", "--project-id", id1, "--account-id", id2, "--token-id", id3, "--action", "Project.Update", "--kind", "write",
				"--from", "2026-12-01T00:00:00Z", "--to", "2026-12-02T00:00:00Z",
			},
			"/activity-log",
			map[string][]string{
				"project_id": {id1}, "account_id": {id2}, "token_id": {id3}, "action": {"Project.Update"}, "kind": {"write"},
				"occurredFrom": {"2026-12-01T00:00:00Z"}, "occurredTo": {"2026-12-02T00:00:00Z"},
			},
		},
		"account": {[]string{"account", "list", "--type", "USER"}, "/account", map[string][]string{"type": {"USER"}}},
	} {
		t.Run(name, func(t *testing.T) {
			calls := platform(t, map[string]string{tc.path: envelope(item(id1))})

			out, err := execute(t, append(tc.args, "-o", "json")...)

			require.NoError(t, err)
			require.Equal(t, []string{id1}, decodeIDs(t, out))
			require.Len(t, *calls, 1)
			got := (*calls)[0]
			require.Equal(t, tc.path, got.Path)
			require.Equal(t, "test-token", got.Token)
			require.Equal(t, "1", got.Query.Get("page"))
			require.Equal(t, "1000", got.Query.Get("per_page"))
			for key, want := range tc.query {
				require.Equal(t, want, got.Query[key], key)
			}
		})
	}
}

func TestList_CommaSeparatedValuesAreRepeatedValues(t *testing.T) {
	calls := platform(t, map[string]string{"/project/acme/connection": envelope()})

	_, err := execute(t, "connection", "list", "--project", "acme", "--status", "AVAILABLE,FAILED", "-o", "json")

	require.NoError(t, err)
	require.Equal(t, []string{"AVAILABLE", "FAILED"}, (*calls)[0].Query["status"])
}

func TestList_ReturnsEveryPage(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		pages = append(pages, r.URL.Query().Get("page")+"/"+r.URL.Query().Get("per_page"))
		var items []string
		for n := (page - 1) * 1000; n < min(page*1000, 2100); n++ {
			items = append(items, fmt.Sprintf(`{"id":"b%d"}`, n))
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s],"meta":{"total":2100}}`, strings.Join(items, ","))
	}))
	t.Cleanup(srv.Close)
	isolate(t, srv.URL)

	out, err := execute(t, "backup", "list", "--project", "acme", "-o", "json")

	require.NoError(t, err)
	ids := decodeIDs(t, out)
	require.Len(t, ids, 2100)
	require.Equal(t, "b2099", ids[2099])
	require.Equal(t, []string{"1/1000", "2/1000", "3/1000"}, pages)
}

func TestList_EmptyTable(t *testing.T) {
	platform(t, map[string]string{"/project": envelope()})

	out, err := execute(t, "project", "list", "-o", "table")

	require.NoError(t, err)
	require.Contains(t, out, "(no results)")
}

func TestGet_PicksTheItemFromTheList(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		path string
	}{
		"connection": {[]string{"connection", "get", id2, "--project", "acme"}, "/project/acme/connection"},
		"resource":   {[]string{"resource", "get", id2, "--project", "acme"}, "/project/acme/resource"},
		"schedule":   {[]string{"schedule", "get", id2, "--project", "acme"}, "/project/acme/schedule"},
		"backup":     {[]string{"backup", "get", id2, "--project", "acme"}, "/project/acme/backup"},
		"restore":    {[]string{"restore", "get", id2, "--project", "acme"}, "/project/acme/restore"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := platform(t, map[string]string{tc.path: envelope(item(id1), item(id2), item(id3))})

			out, err := execute(t, append(tc.args, "-o", "json")...)

			require.NoError(t, err)
			require.JSONEq(t, item(id2), out)
			require.Len(t, *calls, 1)
			require.Equal(t, tc.path, (*calls)[0].Path)
		})
	}
}

func TestGet_NotInTheListIsAnErrorWithExitCode1(t *testing.T) {
	platform(t, map[string]string{"/project/acme/connection": envelope(item(id1))})

	_, err := execute(t, "connection", "get", id3, "--project", "acme")

	require.ErrorIs(t, err, action.ErrNotFound)
	require.Equal(t, 1, cli.ExitCode(err))
}

func TestProjectGet_IsTheSingleRead(t *testing.T) {
	calls := platform(t, map[string]string{"/project/acme": item(id1)})

	out, err := execute(t, "project", "get", "acme", "-o", "json")

	require.NoError(t, err)
	require.JSONEq(t, item(id1), out)
	require.Len(t, *calls, 1)
	require.Empty(t, (*calls)[0].Query.Get("page"))
}

func TestScheduleHistory_IsOneRequestAndShownWhole(t *testing.T) {
	calls := platform(t, map[string]string{"/project/acme/schedule/" + id1 + "/history": envelope(item(id2), item(id3), item(id4))})

	out, err := execute(t, "schedule", "history", id1, "--project", "acme", "-o", "json")

	require.NoError(t, err)
	require.Equal(t, []string{id2, id3, id4}, decodeIDs(t, out))
	require.Len(t, *calls, 1)
	require.Empty(t, (*calls)[0].Query.Get("page"), "the API does not page the history")
}

func TestTokenList_DefaultsToTheOwnAccount(t *testing.T) {
	own := fmt.Sprintf(`{"data":[{"account":{"id":%q,"type":"USER","name":"me"},"permissions_scope":[]}],"meta":{"total":1}}`, id1)
	calls := platform(t, map[string]string{
		"/account":                   own,
		"/account/" + id1 + "/token": envelope(item(id2), item(id3)),
	})

	out, err := execute(t, "token", "list", "-o", "json")

	require.NoError(t, err)
	require.Equal(t, []string{id2, id3}, decodeIDs(t, out))
	require.Len(t, *calls, 2)
	require.Equal(t, "/account", (*calls)[0].Path)
	require.Empty(t, (*calls)[1].Query.Get("page"), "the API does not page tokens")
}

func TestTokenList_ForAnotherAccount(t *testing.T) {
	calls := platform(t, map[string]string{"/account/" + id4 + "/token": envelope(item(id2))})

	out, err := execute(t, "token", "list", "--account-id", id4, "-o", "json")

	require.NoError(t, err)
	require.Equal(t, []string{id2}, decodeIDs(t, out))
	require.Len(t, *calls, 1)
}

func TestWhoami_PrintsTheOwnAccount(t *testing.T) {
	platform(t, map[string]string{"/account": fmt.Sprintf(
		`{"data":[{"account":{"id":%q,"type":"USER","name":"Jane","email":"jane@example.com"},"permissions_scope":[]}],"meta":{"total":1}}`, id1)})

	out, err := execute(t, "whoami", "-o", "json")

	require.NoError(t, err)
	var account struct{ ID, Name, Email, Type string }
	require.NoError(t, json.Unmarshal([]byte(out), &account))
	require.Equal(t, "Jane", account.Name)
	require.Equal(t, "jane@example.com", account.Email)
	require.Equal(t, id1, account.ID)
}

func TestOutput_ModesAndTheDefaultForAPipe(t *testing.T) {
	platform(t, map[string]string{"/project": envelope(item(id1))})

	if term.IsTerminal(int(os.Stdout.Fd())) {
		t.Log("stdout is a terminal: the piped default is checked by the cli tests only")
	} else {
		out, err := execute(t, "project", "list")
		require.NoError(t, err)
		require.JSONEq(t, envelope(item(id1)), out, "JSON when piped")
	}

	out, err := execute(t, "project", "list", "-o", "table")
	require.NoError(t, err)
	require.Contains(t, out, "n-1")
	require.NotContains(t, out, `"name"`)

	out, err = execute(t, "project", "list", "-o", "yaml")
	require.NoError(t, err)
	require.Contains(t, out, "name: n-1")

	_, err = execute(t, "project", "list", "-o", "xml")
	require.ErrorIs(t, err, cli.ErrUsage)
}

func TestProject_FlagThenCurrentProjectThenUsageError(t *testing.T) {
	calls := platform(t, map[string]string{
		"/project/acme/schedule":  envelope(),
		"/project/other/schedule": envelope(),
	})

	_, err := execute(t, "schedule", "list")
	require.ErrorIs(t, err, cli.ErrUsage, "no project given and none saved")
	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)

	require.NoError(t, cli.SaveConfig(cli.Config{CurrentProject: "acme"}))
	_, err = execute(t, "schedule", "list", "-o", "json")
	require.NoError(t, err)
	_, err = execute(t, "schedule", "list", "--project", "other", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, "/project/acme/schedule", (*calls)[0].Path)
	require.Equal(t, "/project/other/schedule", (*calls)[1].Path)
}

func TestToken_EnvironmentWinsOverTheSavedToken(t *testing.T) {
	calls := platform(t, map[string]string{"/project": envelope()})
	require.NoError(t, cli.SaveConfig(cli.Config{Token: "saved-token"}))

	_, err := execute(t, "project", "list", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, "test-token", (*calls)[0].Token)

	t.Setenv("TRUSTATTIC_TOKEN", "")
	_, err = execute(t, "project", "list", "-o", "json")
	require.NoError(t, err)
	require.Equal(t, "saved-token", (*calls)[1].Token)
}

func TestLoginWhoamiLogout_WithAToken(t *testing.T) {
	calls := platform(t, map[string]string{"/account": envelope()})
	t.Setenv("TRUSTATTIC_TOKEN", "")

	_, err := execute(t, "whoami")
	require.Equal(t, 3, cli.ExitCode(err), "not signed in")

	_, err = execute(t, "login", "--token", "from-login")
	require.NoError(t, err)
	_, _ = execute(t, "whoami")
	require.Equal(t, "from-login", (*calls)[0].Token)

	_, err = execute(t, "logout")
	require.NoError(t, err)
	_, err = execute(t, "whoami")
	require.Equal(t, 3, cli.ExitCode(err), "signed out again")
}

func TestExitCodes(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"no"}`)
	}))
	t.Cleanup(srv.Close)
	isolate(t, srv.URL)

	for code, want := range map[int]int{401: 3, 403: 4, 404: 1, 500: 1} {
		status = code
		_, err := execute(t, "project", "list", "-o", "json")
		require.Equal(t, want, cli.ExitCode(err), "status %d", code)
	}
}

func TestExitCodes_NotSignedInAndNetwork(t *testing.T) {
	isolate(t, "http://127.0.0.1:1")

	_, err := execute(t, "project", "list")
	require.Equal(t, 1, cli.ExitCode(err), "network")

	t.Setenv("TRUSTATTIC_TOKEN", "")
	_, err = execute(t, "project", "list")
	require.ErrorIs(t, err, cli.ErrNotLoggedIn)
	require.Equal(t, 3, cli.ExitCode(err))
}

func TestUsageErrorsExitWith2(t *testing.T) {
	platform(t, nil)
	for name, args := range map[string][]string{
		"get without id":        {"connection", "get", "--project", "acme"},
		"extra argument":        {"project", "list", "extra"},
		"unknown flag":          {"schedule", "list", "--nope"},
		"unknown verb":          {"project", "frobnicate"},
		"unknown command":       {"frobnicate"},
		"bad uuid in a filter":  {"backup", "list", "--project", "acme", "--schedule-id", "not-a-uuid"},
		"bad account id":        {"token", "list", "--account-id", "not-a-uuid"},
		"login without a token": {"login"},
		"use with two projects": {"use", "a", "b"},
		"logout with arguments": {"logout", "extra"},
		"login with arguments":  {"login", "--token", "t", "extra"},
	} {
		_, err := execute(t, args...)
		require.ErrorIs(t, err, cli.ErrUsage, name)
		require.Equal(t, 2, cli.ExitCode(err), name)
	}
}

func TestCommandsAreTheReadActions(t *testing.T) {
	var ids []string
	for _, a := range action.All {
		ids = append(ids, a.ID)
	}

	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if slices.Contains([]string{"list", "get", "history"}, sub.Name()) {
				require.Contains(t, ids, c.Name()+"."+sub.Name(), "command `%s %s` has no action", c.Name(), sub.Name())
			}
			walk(sub)
		}
	}
	walk(newRoot())
}

func TestNoGeneratedCommandsRemain(t *testing.T) {
	var names []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			names = append(names, sub.Name())
			walk(sub)
		}
	}
	walk(newRoot())

	for _, gone := range []string{"create", "update", "delete", "run", "check", "invite", "copy", "keyless", "external-types", "healthcheck", "permissions", "notification", "activity-log"} {
		require.NotContains(t, names, gone)
	}
	for _, want := range []string{"project", "member", "connection", "resource", "schedule", "backup", "restore", "activity", "account", "token", "login", "logout", "whoami", "use"} {
		require.Contains(t, names, want)
	}
}
