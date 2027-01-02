package commands_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/cli"
)

type sent struct{ Method, Path, Body string }

// answer is what the fake platform replies to "METHOD /path"; status 0 never replies.
type answer struct {
	status int
	body   string
}

// writable serves the routes, keyed "METHOD /path", records every request with its body, and answers 404 to the rest.
func writable(t *testing.T, routes map[string]answer) *[]sent {
	t.Helper()
	calls := &[]sent{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, sent{r.Method, r.URL.Path, string(body)})
		a, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if a.status == 0 {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	isolate(t, srv.URL)
	return calls
}

// changes is the requests that are not reads.
func changes(calls []sent) []sent {
	var out []sent
	for _, c := range calls {
		if c.Method != http.MethodGet {
			out = append(out, c)
		}
	}
	return out
}

// noTerminal is a standard input that is a file, as in a script or a pipe, not a terminal.
func noTerminal(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Open(os.DevNull)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

const scheduleDoc = `{"id":"` + id1 + `","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","selector":{"connection_ids":["` + id2 + `"]},` +
	`"settings":{"future":{"a":[1,2]}},"next_run":"2026-12-27T02:00:00Z","future_field":{"x":true}}`

func TestConnectionCheck_NeedsNoConfirmation(t *testing.T) {
	calls := writable(t, map[string]answer{"GET /project/acme/connection/" + id1 + "/check": {200, `{"regions":{"status":"OK","message":"eu-west-1 reachable"}}`}})

	out, err := execute(t, "connection", "check", id1, "--project", "acme", "-o", "json")

	require.NoError(t, err)
	require.Contains(t, out, "eu-west-1")
	require.Len(t, *calls, 1)
}

func TestConnectionDelete_TypeTheName(t *testing.T) {
	routes := map[string]answer{
		"GET /project/acme/connection":           {200, envelope(`{"id":"` + id1 + `","name":"prod-aws"}`)},
		"DELETE /project/acme/connection/" + id1: {204, ""},
	}
	args := []string{"connection", "delete", id1, "--project", "acme"}

	t.Run("the right name deletes, and the prompt says nothing changes in the cloud account", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("prod-aws\n"), args...)
		require.NoError(t, err)
		require.Equal(t, []sent{{"DELETE", "/project/acme/connection/" + id1, ""}}, changes(*calls))
		require.Contains(t, errOut, "prod-aws")
		require.Contains(t, errOut, "nothing changes in the cloud account")
	})
	t.Run("another name sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader("prod\n"), args...)
		require.Error(t, err)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("--yes confirms by itself", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
	})
	t.Run("a script without --yes exits 2", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, err.Error(), "--yes")
		require.Empty(t, changes(*calls))
	})
}

func TestScheduleRun_ConfirmationAndRequest(t *testing.T) {
	path := "/project/acme/schedule/" + id1 + "/run"
	routes := map[string]answer{"POST " + path: {201, ""}}
	args := []string{"schedule", "run", id1, "--project", "acme"}

	t.Run("--yes sends the request", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.Equal(t, "POST "+path, got[0].Method+" "+got[0].Path)
		require.JSONEq(t, `{}`, got[0].Body)
	})
	t.Run("a script without --yes exits 2 and sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
	t.Run("yes at the prompt, which warns about the cost", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), args...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
		require.Contains(t, errOut, "costs money")
	})
	t.Run("no at the prompt", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader("n\n"), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
}

func TestSchedulePauseResume_SendTheWholeScheduleBack(t *testing.T) {
	path := "/project/acme/schedule/" + id1
	resumed := strings.Replace(scheduleDoc, `"ENABLED"`, `"DISABLED"`, 1)
	for name, tc := range map[string]struct {
		args, status, list string
		flags              []string
	}{
		"pause":  {"pause", "DISABLED", scheduleDoc, []string{"--yes"}},
		"resume": {"resume", "ENABLED", resumed, nil},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, map[string]answer{
				"GET /project/acme/schedule":   {200, envelope(tc.list)},
				"GET /project/acme/connection": {200, envelope()},
				"PUT " + path:                  {202, tc.list},
			})
			_, _, err := run(t, context.Background(), noTerminal(t), append([]string{"schedule", tc.args, id1, "--project", "acme"}, tc.flags...)...)
			require.NoError(t, err)

			var want map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.list), &want))
			want["status"] = tc.status
			wantBody, err := json.Marshal(want)
			require.NoError(t, err)
			got := changes(*calls)
			require.Len(t, got, 1)
			require.Equal(t, "PUT", got[0].Method)
			require.JSONEq(t, string(wantBody), got[0].Body, "only the status changes; fields the CLI does not know stay")
		})
	}
}

func TestSchedulePauseResume_PrintJSONWhenRequested(t *testing.T) {
	path := "/project/acme/schedule/" + id1
	for name, tc := range map[string]struct {
		args  string
		flags []string
	}{
		"pause":  {"pause", []string{"--yes"}},
		"resume": {"resume", nil},
	} {
		t.Run(name, func(t *testing.T) {
			writable(t, map[string]answer{
				"GET /project/acme/schedule":   {200, envelope(scheduleDoc)},
				"GET /project/acme/connection": {200, envelope()},
				"PUT " + path:                  {202, scheduleDoc},
			})
			args := append([]string{"schedule", tc.args, id1, "--project", "acme"}, tc.flags...)
			out, _, err := run(t, context.Background(), noTerminal(t), append(args, "-o", "json")...)
			require.NoError(t, err)

			var got map[string]any
			require.NoError(t, json.Unmarshal([]byte(out), &got), out)
			require.Equal(t, id1, got["id"])
		})
	}
}

func TestSchedulePause_AsksAndResumeDoesNot(t *testing.T) {
	routes := map[string]answer{
		"GET /project/acme/schedule":        {200, envelope(scheduleDoc)},
		"PUT /project/acme/schedule/" + id1: {202, scheduleDoc},
	}

	calls := writable(t, routes)
	_, _, err := run(t, context.Background(), noTerminal(t), "schedule", "pause", id1, "--project", "acme")
	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, changes(*calls))

	calls = writable(t, routes)
	_, _, err = run(t, context.Background(), noTerminal(t), "schedule", "resume", id1, "--project", "acme")
	require.NoError(t, err)
	require.Len(t, changes(*calls), 1)
}

func TestScheduleDelete(t *testing.T) {
	path := "DELETE /project/acme/schedule/" + id1
	args := []string{"schedule", "delete", id1, "--project", "acme", "--yes"}

	calls := writable(t, map[string]answer{path: {204, ""}})
	_, _, err := run(t, context.Background(), noTerminal(t), args...)
	require.NoError(t, err)
	require.Len(t, changes(*calls), 1)

	writable(t, map[string]answer{path: {409, `{"error":"schedule has run history"}`}})
	_, _, err = run(t, context.Background(), noTerminal(t), args...)
	require.Error(t, err)
	require.Equal(t, 1, cli.ExitCode(err))
	require.Contains(t, err.Error(), "has run")
	require.Contains(t, err.Error(), "trustattic schedule pause "+id1, "the refusal says what to do instead")
}

func TestBackupRestore(t *testing.T) {
	path := "/project/acme/backup/" + id1 + "/restore"
	backup := func(restorable bool) string {
		doc, err := json.Marshal(map[string]any{"id": id1, "status": "AVAILABLE", "restorable": restorable, "created_internally": true, "last_seen_at": "2026-12-26T00:00:00Z"})
		require.NoError(t, err)
		return envelope(string(doc))
	}
	routes := func(restorable bool) map[string]answer {
		return map[string]answer{
			"GET /project/acme/backup": {200, backup(restorable)},
			"POST " + path:             {201, `{"id":"` + id2 + `"}`},
		}
	}
	args := []string{"backup", "restore", id1, "--project", "acme", "--yes"}

	for name, tc := range map[string]struct {
		extra []string
		body  string
	}{
		"defaults":           {nil, `{}`},
		"disk fields":        {[]string{"--advanced", "name=restored", "--advanced", "size_gb=100", "--advanced", "zone=eu-west-1a"}, `{"disk":{"name":"restored","size_gb":100,"zone":"eu-west-1a"}}`},
		"database fields":    {[]string{"--advanced", "network_ref=my-subnets"}, `{"database":{"network_ref":"my-subnets"}}`},
		"value with an =":    {[]string{"--advanced", "name=a=b"}, `{"disk":{"name":"a=b"}}`},
		"another number key": {[]string{"--advanced", "iops=3000", "--advanced", "throughput_mibps=125"}, `{"disk":{"iops":3000,"throughput_mibps":125}}`},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, routes(true))
			_, _, err := run(t, context.Background(), noTerminal(t), append(args, tc.extra...)...)
			require.NoError(t, err)
			got := changes(*calls)
			require.Len(t, got, 1)
			require.JSONEq(t, tc.body, got[0].Body)
		})
	}

	for name, extra := range map[string][]string{
		"disk and database fields together": {"--advanced", "name=x", "--advanced", "network_ref=y"},
		"a field the API does not have":     {"--advanced", "colour=red"},
		"a number that is not one":          {"--advanced", "size_gb=big"},
		"no equals sign":                    {"--advanced", "name"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, routes(true))
			_, _, err := run(t, context.Background(), noTerminal(t), append(args, extra...)...)
			require.Equal(t, 2, cli.ExitCode(err))
			require.Empty(t, changes(*calls))
		})
	}

	t.Run("a backup that cannot be restored is not sent, and the reason is given", func(t *testing.T) {
		calls := writable(t, routes(false))
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Error(t, err)
		require.Contains(t, err.Error(), "cannot be restored")
		require.Contains(t, err.Error(), "connection is down or not allowed")
		require.Empty(t, changes(*calls))
	})
	t.Run("asks first", func(t *testing.T) {
		calls := writable(t, routes(true))
		_, _, err := run(t, context.Background(), noTerminal(t), "backup", "restore", id1, "--project", "acme")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
}

func TestBackupCopy(t *testing.T) {
	path := "/project/acme/backup/" + id1 + "/copy"
	routes := map[string]answer{"POST " + path: {202, `{"id":"` + id2 + `","backup_id":"` + id1 + `","bucket":"archive","status":"IN_PROGRESS","restorable":false}`}}
	args := []string{"backup", "copy", id1, "--bucket", "archive", "--project", "acme"}

	t.Run("--yes sends the bucket and shows the copy", func(t *testing.T) {
		calls := writable(t, routes)
		out, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes", "-o", "json")...)
		require.NoError(t, err)
		require.Equal(t, []sent{{"POST", path, `{"bucket":"archive"}`}}, changes(*calls))
		require.Contains(t, out, id2)
	})
	t.Run("a person is told the cost and the bucket, and answers yes", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), args...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
		require.Contains(t, errOut, "costs money")
		require.Contains(t, errOut, "archive")
	})
	t.Run("an answer other than yes sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader("n\n"), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("asks first", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("no bucket sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "backup", "copy", id1, "--project", "acme", "--yes")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
	t.Run("an id that is not a UUID sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "backup", "copy", "x", "--bucket", "archive", "--project", "acme", "--yes")
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
	t.Run("the API refusing shows its answer", func(t *testing.T) {
		writable(t, map[string]answer{"POST " + path: {400, `{"error":"bucket is not reachable"}`}})
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.Error(t, err)
		require.Equal(t, 1, cli.ExitCode(err))
		require.Contains(t, err.Error(), "bucket is not reachable")
	})
}

func TestCopyList(t *testing.T) {
	path := "/project/acme/backup/" + id1 + "/copy"
	calls := writable(t, map[string]answer{"GET " + path: {200, envelope(
		`{"id":"`+id2+`","backup_id":"`+id1+`","bucket":"archive","status":"AVAILABLE","restorable":false}`,
		`{"id":"`+id3+`","backup_id":"`+id1+`","bucket":"other","status":"FAILED","restorable":false}`,
	)}})

	out, err := execute(t, "copy", "list", id1, "--project", "acme", "-o", "json")

	require.NoError(t, err)
	require.Contains(t, out, "archive")
	require.Contains(t, out, "FAILED")
	require.Len(t, *calls, 1)
	require.Equal(t, path, (*calls)[0].Path)

	_, err = execute(t, "copy", "list", "--project", "acme")
	require.Equal(t, 2, cli.ExitCode(err), "a backup id is needed")
}

func TestBackupHoldAndRelease(t *testing.T) {
	path := "/project/acme/backup/" + id1 + "/hold"
	routes := map[string]answer{
		"PUT " + path:    {200, `{"id":"` + id1 + `","status":"AVAILABLE","held":true,"hold_reason":"audit"}`},
		"DELETE " + path: {200, `{"id":"` + id1 + `","status":"AVAILABLE","held":false}`},
	}
	hold := []string{"backup", "hold", id1, "--project", "acme"}
	release := []string{"backup", "release", id1, "--project", "acme"}

	t.Run("a hold sends the reason without asking and shows the backup", func(t *testing.T) {
		calls := writable(t, routes)
		out, _, err := run(t, context.Background(), noTerminal(t), append(hold, "--reason", "audit", "-o", "json")...)
		require.NoError(t, err)
		require.Equal(t, []sent{{"PUT", path, `{"reason":"audit"}`}}, changes(*calls))
		require.Contains(t, out, `"held": true`)
	})
	t.Run("a hold needs no reason", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), hold...)
		require.NoError(t, err)
		require.Equal(t, []sent{{"PUT", path, `{}`}}, changes(*calls))
	})
	t.Run("a release asks first", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), release...)
		require.Equal(t, 2, cli.ExitCode(err))
		_, errOut, err := run(t, context.Background(), strings.NewReader("n\n"), release...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Contains(t, errOut, "Retention may delete")
		require.Empty(t, changes(*calls))
	})
	t.Run("--yes releases", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), append(release, "--yes")...)
		require.NoError(t, err)
		require.Equal(t, []sent{{"DELETE", path, ""}}, changes(*calls))
	})
	t.Run("an id that is not a UUID sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		for _, verb := range []string{"hold", "release"} {
			_, _, err := run(t, context.Background(), noTerminal(t), "backup", verb, "x", "--project", "acme")
			require.Equal(t, 2, cli.ExitCode(err))
		}
		require.Empty(t, *calls)
	})
	t.Run("the API refusing shows its answer", func(t *testing.T) {
		writable(t, map[string]answer{"PUT " + path: {409, `{"message":"the backup is deleted"}`}})
		_, _, err := run(t, context.Background(), noTerminal(t), hold...)
		require.Equal(t, 1, cli.ExitCode(err))
		require.Contains(t, err.Error(), "the backup is deleted")
	})
}

func TestNotificationList(t *testing.T) {
	calls := writable(t, map[string]answer{"GET /project/acme/notification": {200, envelope(
		`{"id":"` + id1 + `","kind":"backup_failed","severity":"error","subject_type":"resource","subject_id":"` + id2 + `","message":"backup failed"}`,
	)}})

	out, err := execute(t, "notification", "list", "--project", "acme", "-o", "json")

	require.NoError(t, err)
	require.Contains(t, out, "backup_failed")
	require.Len(t, *calls, 1)
}

func TestWrites_ReadOnlyStopsEveryChangeBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"connection delete": {"connection", "delete", id1, "--yes"},
		"schedule run":      {"schedule", "run", id1, "--yes"},
		"schedule pause":    {"schedule", "pause", id1, "--yes"},
		"schedule resume":   {"schedule", "resume", id1},
		"schedule delete":   {"schedule", "delete", id1, "--yes"},
		"backup restore":    {"backup", "restore", id1, "--yes"},
		"backup copy":       {"backup", "copy", id1, "--bucket", "archive", "--yes"},
		"backup hold":       {"backup", "hold", id1},
		"backup release":    {"backup", "release", id1, "--yes"},
		"project create":    {"project", "create", "Shop"},
		"project update":    {"project", "update", "acme", "--name", "Shop"},
		"member invite":     {"member", "invite", "max@example.com", "--permission", "project/view"},
		"member set":        {"member", "set", id1, "--permission", "project/view"},
		"member remove":     {"member", "remove", id1, "--yes"},
		"member leave":      {"member", "leave", "--yes"},
		"account create":    {"account", "create", "ci", "--scope", "acme=project/view"},
		"account update":    {"account", "update", "--name", "Jane"},
		"token create":      {"token", "create", "--expire-at", "2027-01-31"},
		"token revoke":      {"token", "revoke", id1, "--yes"},
	} {
		for how, set := range map[string]func(t *testing.T) []string{
			"the flag": func(t *testing.T) []string { t.Setenv("TRUSTATTIC_READONLY", ""); return []string{"--readonly"} },
			"the environment": func(t *testing.T) []string {
				t.Setenv("TRUSTATTIC_READONLY", "1")
				return nil
			},
		} {
			t.Run(name+" with "+how, func(t *testing.T) {
				calls := writable(t, map[string]answer{})
				extra := set(t)

				full := slices.Clone(args)
				if !slices.Contains([]string{"project", "account", "token"}, args[0]) {
					full = append(full, "--project", "acme")
				}
				_, _, err := run(t, context.Background(), noTerminal(t), append(full, extra...)...)

				require.Error(t, err)
				require.Equal(t, 2, cli.ExitCode(err))
				require.Contains(t, err.Error(), "read-only")
				require.Empty(t, *calls, "no request is sent")
			})
		}
	}
}

func TestWrites_ReadOnlyStillReadsAndChecks(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	calls := writable(t, map[string]answer{
		"GET /project/acme/connection":                   {200, envelope(item(id1))},
		"GET /project/acme/connection/" + id1 + "/check": {200, `{}`},
	})

	_, err := execute(t, "connection", "list", "--project", "acme")
	require.NoError(t, err)
	_, err = execute(t, "connection", "check", id1, "--project", "acme")
	require.NoError(t, err)
	require.Len(t, *calls, 2)
}

func TestWrites_TimeoutSaysResultUnknown(t *testing.T) {
	writable(t, map[string]answer{"POST /project/acme/schedule/" + id1 + "/run": {}})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	_, _, err := run(t, ctx, noTerminal(t), "schedule", "run", id1, "--project", "acme", "--yes")

	require.Error(t, err)
	require.Contains(t, err.Error(), "result is unknown")
	require.Equal(t, 1, cli.ExitCode(err))
}

func TestConnectionDelete_DoesNotPrintControlCharactersOfTheName(t *testing.T) {
	name := "prod\x1b]0;owned\x07"
	doc, err := json.Marshal(map[string]any{"id": id1, "name": name})
	require.NoError(t, err)
	writable(t, map[string]answer{
		"GET /project/acme/connection":           {200, envelope(string(doc))},
		"DELETE /project/acme/connection/" + id1: {204, ""},
	})

	out, errOut, err := run(t, context.Background(), noTerminal(t), "connection", "delete", id1, "--project", "acme", "--yes")

	require.NoError(t, err)
	require.NotContains(t, out+errOut, "\x1b")
	require.NotContains(t, out+errOut, "\x07")
}
