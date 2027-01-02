package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func titlesOf(v View, extra bool) []string {
	var titles []string
	for _, c := range v.Columns {
		if c.Extra == extra {
			titles = append(titles, c.Title)
		}
	}
	return titles
}

func TestViews_ColumnsOfTheDesign(t *testing.T) {
	api, _ := fullAPI(t)
	shown := map[string][]string{
		"connections": {"NAME", "PROVIDER", "STATUS", "RESOURCES", "ISSUES"},
		"resources":   {"NAME", "TYPE", "CONNECTION", "STATUS", "REGION", "LAST SEEN"},
		"schedules":   {"NAME", "FREQUENCY", "STATUS", "NEXT RUN", "LAST RUN", "ISSUES"},
		"runs":        {"RUN AT", "STATUS", "DETAILS"},
		"backups":     {"RESOURCE", "TYPE", "CONNECTION", "STATUS", "CREATED"},
		"restores":    {"SOURCE", "STATUS", "RESTORED AS", "STARTED", "COMPLETED"},
		"activity":    {"WHEN", "ACCOUNT", "ACTION", "SUBJECT", "ERROR"},
	}
	wide := map[string][]string{
		"resources": {"PROVIDER", "CREATED"},
		"runs":      {"RUN"},
		"backups":   {"SCHEDULE", "RESTORABLE", "HELD", "REGION", "LAST SEEN"},
		"restores":  {"REGION"},
		"activity":  {"KIND"},
	}
	for name, titles := range shown {
		v := viewNamed(t, api, name)
		require.Equal(t, titles, titlesOf(v, false), name)
		require.Equal(t, wide[name], titlesOf(v, true), name)
	}
}

func TestColumns_ExtraHideFromTheRight(t *testing.T) {
	m, _ := startSized(t, "shop", 200, 30)
	goTo(m, "backups")
	for _, title := range []string{"RESOURCE", "TYPE", "CONNECTION", "STATUS", "CREATED", "SCHEDULE", "RESTORABLE", "HELD", "REGION", "LAST SEEN"} {
		require.Contains(t, frame(m), title)
	}

	m, _ = startSized(t, "shop", 80, 30)
	goTo(m, "backups")
	for _, title := range []string{"RESOURCE", "TYPE", "CONNECTION", "STATUS", "CREATED"} {
		require.Contains(t, frame(m), title, "the columns that are not wide stay")
	}
	require.NotContains(t, frame(m), "LAST SEEN", "the last wide column goes first")
}

func TestConnections_IssuesLikeTheWeb(t *testing.T) {
	report := func(regions string, types string, extra string) Row {
		return row(t, fmt.Sprintf(`{"status":"STATUS_OK","status_details":{"regions":{"status":%q},"resource_types":{%s}%s}}`, regions, types, extra))
	}
	limited := func(missing ...string) string {
		return fmt.Sprintf(`"DATABASE":{"read":{"status":"NOK","missing":[%s]},"backup":{"DATABASE_SNAPSHOT":{"status":"NOK","missing":["rds:Dump"]}}}`, `"`+strings.Join(missing, `","`)+`"`)
	}
	cases := map[string]struct {
		row  Row
		want string
	}{
		"healthy":               {report("OK", `"DATABASE":{"read":{"status":"OK"}}`, ""), ""},
		"rejected":              {report("NOK", ``, ""), "credentials rejected"},
		"limited, two":          {report("OK", limited("rds:Read"), ""), "2 permissions missing"},
		"limited, counted once": {report("OK", limited("rds:Dump"), ""), "1 permission missing"},
		"limited, no names":     {report("OK", `"DATABASE":{"read":{"status":"NOK","message":"Access denied"}}`, ""), "0 permissions missing"},
		"incomplete":            {report("OK", `"DATABASE":{"read":{"status":"OK"}}`, `,"error":"timeout"`), "permissions not checked"},
		"unverified":            {report("OK", ``, ""), "permissions not checked"},
		"pending":               {row(t, `{"status":"STATUS_PENDING"}`), "being verified"},
		"no report":             {row(t, `{"status":"STATUS_OK"}`), ""},
		"failed, no report":     {row(t, `{"status":"STATUS_FAILED"}`), ""},
	}
	for name, c := range cases {
		require.Equal(t, c.want, connectionIssues(c.row), name)
	}
}

func TestSchedules_IssuesAndPausedNextRun(t *testing.T) {
	require.Equal(t, "", scheduleIssues(row(t, `{}`)))
	require.Equal(t, "1 deleted connection", scheduleIssues(row(t, `{"missing_connection_ids":["a"]}`)))
	require.Equal(t, "2 deleted connections", scheduleIssues(row(t, `{"missing_connection_ids":["a","b"]}`)))

	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, frame(m), "1 deleted connection", "the default schedule names a connection that is gone")
	require.NotContains(t, frame(m), "DELETED CONNECTIONS")
	require.Contains(t, frame(m), "2026-12-27", "the next run of an enabled schedule")
	nextRun := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC).Local().Format("2006-01-02 15:04:05 MST")
	require.Contains(t, frame(m), nextRun, "the next run carries its local time zone")

	paused := fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"DISABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID)
	m, _ = startAppWith(t, "shop", withRoute("/project/p/schedule", list(paused)))
	goTo(m, "schedules")
	require.NotContains(t, frame(m), "2026-12-27", "a paused schedule has no next run")
	require.Regexp(t, `Paused\s+-\s`, frame(m))
}

func TestRuns_Details(t *testing.T) {
	require.Equal(t, "", runDetails(row(t, `{"status":"COMPLETED"}`)))
	require.Equal(t, "disk full", runDetails(row(t, `{"status":"COMPLETED","status_details":{"message":"disk full"}}`)))
	require.Equal(t, "1 resource skipped", runDetails(row(t, `{"status":"COMPLETED","status_details":{"skipped":[{"resource_id":"a","code":"MISSING_FROM_CLOUD"}]}}`)))
	require.Equal(t, "3 resources skipped", runDetails(row(t, `{"status":"COMPLETED","status_details":{"skipped":[{},{},{}]}}`)))
	require.Equal(t, "No details were reported", runDetails(row(t, `{"status":"FAILED"}`)))
	require.Equal(t, "boom", runDetails(row(t, `{"status":"FAILED","status_details":{"message":"boom"}}`)))
}

func TestBackups_ColumnsAndNewestFirst(t *testing.T) {
	m, f := startApp(t, "shop")
	goTo(m, "backups")
	query, ok := f.query("/project/shop/backup")
	require.True(t, ok)
	require.Equal(t, "created_at", query.Get("order_field"))
	require.Equal(t, "DESC", query.Get("order_direction"))
	require.NotContains(t, frame(m), "▲")
	require.NotContains(t, frame(m), "▼", "the first order is not a sort the person chose")

	press(m, 's')
	query, _ = f.query("/project/shop/backup")
	require.Equal(t, "ASC", query.Get("order_direction"), "s sorts as before")

	for _, name := range []string{"restores", "runs"} {
		m, f = startApp(t, "shop")
		goTo(m, "schedules")
		if name == "runs" {
			typ(m, "H")
		} else {
			goTo(m, name)
		}
		path := map[string]string{"restores": "/project/shop/restore", "runs": "/project/shop/schedule/" + schedID + "/history"}[name]
		query, _ = f.query(path)
		require.Equal(t, "DESC", query.Get("order_direction"), name)
	}
}

func TestRestores_SourceAndRestoredAs(t *testing.T) {
	restore := func(id, original, restored, provider string) string {
		ids := ""
		if original != "" {
			ids += fmt.Sprintf(`"original_resource_id":%q,`, original)
		}
		if restored != "" {
			ids += fmt.Sprintf(`"restored_resource_id":%q,`, restored)
		}
		return fmt.Sprintf(`{"id":%q,"status":"AVAILABLE","provider_kind":"aws","provider_resource_id":%q,"provider_region":"eu-west-1","backup_id":%q,%s"created_at":"2026-12-26T03:00:00Z"}`, id, provider, backupID, ids)
	}
	m, _ := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/restore"] = list(restore(restoreID, resID, newResID, "arn:aws:rds:eu-west-1:1:db:db-1"), restore(copyID, "", "", "arn:aws:rds:eu-west-1:1:db:old-db"))
		f.routes["/project/p/resource"] = list(resourceNamed(resID, "orders-db"), resourceNamed(newResID, "fresh-db"))
	})
	goTo(m, "restores")
	lines := strings.Split(frame(m), "\n")
	var first, second string
	for _, l := range lines {
		if strings.Contains(l, "orders-db") {
			first = l
		}
		if strings.Contains(l, "old-db") {
			second = l
		}
	}
	require.Contains(t, first, "fresh-db", "the resource the restore made")
	require.NotEmpty(t, second, "a restore with no resource shows the last part of its cloud id")
	require.NotContains(t, second, "arn:")
}
