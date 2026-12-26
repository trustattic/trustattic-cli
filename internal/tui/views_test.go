package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	acmeID    = "22222222-2222-2222-2222-222222222222"
	meID      = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	memberID  = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	connID    = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	goneID    = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	resID     = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	schedID   = "55555555-5555-5555-5555-555555555555"
	backupID  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	restoreID = "99999999-9999-9999-9999-999999999999"
	runUUID   = "0abc1230-0000-0000-0000-000000000000"
)

func list(items ...string) string {
	return fmt.Sprintf(`{"data":[%s],"meta":{"total":%d}}`, strings.Join(items, ","), len(items))
}

func accountRow(id, name, email string) string {
	return fmt.Sprintf(`{"account":{"id":%q,"name":%q,"email":%q,"type":"USER","status":"ACTIVE","created_at":"2026-12-01T00:00:00Z"},"permissions_scope":[{"project_id":%q,"permissions":["project/view","project/manage"]}]}`, id, name, email, shopID)
}

// routes are the answers of the fake platform. The slug of a project is `p`: every project gets the same lists.
var routes = map[string]string{
	"/project": list(
		fmt.Sprintf(`{"id":%q,"slug":"shop","name":"Shop","active":true}`, shopID),
		fmt.Sprintf(`{"id":%q,"slug":"acme","name":"Acme","active":true}`, acmeID),
	),
	"/project/p/connection":                       list(fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"AVAILABLE"}`, connID)),
	"/project/p/resource":                         list(fmt.Sprintf(`{"id":%q,"name":"orders-db","resource_type":"database","provider_kind":"aws","provider_region":"eu-west-1","region":"europe-west","status":"AVAILABLE","connection_id":%q,"created_at":"2026-12-01T02:00:00Z","tags":[{"key":"env","value":["prod"]},{"key":"team","value":["a","b"]},{"key":"owner","value":[]}]}`, resID, connID)),
	"/project/p/schedule":                         list(fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","selector":{"connection_ids":[%q,%q]},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID, connID, goneID)),
	"/project/p/schedule/" + schedID + "/history": list(fmt.Sprintf(`{"id":"88888888-8888-8888-8888-888888888888","run_id":"abc123","schedule_id":%q,"run_at":"2026-12-26T02:00:00Z","status":"COMPLETED"}`, schedID)),
	"/project/p/backup":                           list(fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":true,"created_internally":true,"created_at":"2026-12-26T02:00:00Z","run_id":%q,"resource_id":%q,"connection_id":%q}`, backupID, runUUID, resID, connID)),
	"/project/p/restore":                          list(fmt.Sprintf(`{"id":%q,"status":"AVAILABLE","provider_kind":"aws","provider_resource_id":"db-1","provider_region":"eu-west-1","backup_id":%q,"created_at":"2026-12-26T03:00:00Z"}`, restoreID, backupID)),
	"/activity-log":                               list(fmt.Sprintf(`{"id":"77777777-7777-7777-7777-777777777777","occurred_at":"2026-12-26T04:00:00Z","project_id":%q,"action":"Project.Update","kind":"write","subject":"project","payload":{}}`, shopID)),
	"/project/p/accounts":                         list(accountRow(memberID, "Max", "max@example.com")),
	"/account":                                    list(accountRow(meID, "Jane", "jane@example.com")),
	"/account/" + meID + "/token":                 list(fmt.Sprintf(`{"id":"66666666-6666-6666-6666-666666666666","account_id":%q,"name":"ci","created_at":"2026-12-01T00:00:00Z","expire_at":"2027-12-01T00:00:00Z"}`, meID)),
	"/project/shop":                               fmt.Sprintf(`{"id":%q,"slug":"shop","name":"Shop","active":true}`, shopID),
	"/project/acme":                               fmt.Sprintf(`{"id":%q,"slug":"acme","name":"Acme","active":true}`, acmeID),
}

type request struct {
	Path  string
	Query url.Values
}

// fake is the platform: it answers from routes and records every request.
type fake struct {
	mu   sync.Mutex
	seen []request
}

func (f *fake) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.seen)
}

// query is the query of the last request to the path.
func (f *fake) query(path string) (url.Values, bool) {
	seen := f.requests()
	for i := len(seen) - 1; i >= 0; i-- {
		if seen[i].Path == path {
			return seen[i].Query, true
		}
	}
	return nil, false
}

// has tells whether a request to the path carried the query value.
func (f *fake) has(path, key, value string) bool {
	return slices.ContainsFunc(f.requests(), func(r request) bool { return r.Path == path && r.Query.Get(key) == value })
}

var projectPath = regexp.MustCompile(`^/project/(shop|acme)/`)

func fullAPI(t *testing.T) (*client.ClientWithResponses, *fake) {
	t.Helper()
	f := &fake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, request{r.URL.Path, r.URL.Query()})
		f.mu.Unlock()
		body, ok := routes[projectPath.ReplaceAllString(r.URL.Path, "/project/p/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, f
}

func viewNamed(t *testing.T, api client.ClientWithResponsesInterface, name string) View {
	t.Helper()
	for _, v := range Views(api) {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no screen %q", name)
	return View{}
}

func row(t *testing.T, doc string) Row {
	t.Helper()
	var r Row
	require.NoError(t, json.Unmarshal([]byte(doc), &r))
	return r
}

func TestViews_OneForEveryViewingAction(t *testing.T) {
	api, _ := fullAPI(t)
	views := Views(api)

	names := make([]string, len(views))
	for i, v := range views {
		names[i] = v.Name
		require.NotEmpty(t, v.Columns, v.Name)
		require.NotEmpty(t, v.Title, v.Name)
	}
	require.Equal(t, []string{"projects", "connections", "resources", "schedules", "runs", "backups", "restores", "activity", "members", "accounts", "tokens"}, names)

	for _, v := range views {
		if v.Open != nil {
			require.Contains(t, names, v.Open(Row{}).Screen, "Enter on %s opens a screen that exists", v.Name)
		}
	}

	for _, a := range action.All {
		id := a.ID
		if noun, isGet := strings.CutSuffix(id, ".get"); isGet {
			id = noun + ".list"
		}
		require.True(t, slices.ContainsFunc(views, func(v View) bool { return v.Action == id }), "no screen shows %s", a.ID)
	}
}

func TestViews_RequestPathAndFilters(t *testing.T) {
	for _, c := range []struct {
		view, filter, value, path string
		// notInQuery is set for a filter that is part of the path.
		notInQuery bool
		extra      map[string]string
	}{
		{view: "projects", path: "/project"},
		{view: "members", path: "/project/acme/accounts"},
		{view: "connections", filter: "status", value: "FAILED", path: "/project/acme/connection"},
		{view: "connections", filter: "provider_kind", value: "aws", path: "/project/acme/connection"},
		{view: "resources", filter: "connection_id", value: connID, path: "/project/acme/resource"},
		{view: "resources", filter: "tags", value: "env:prod", path: "/project/acme/resource"},
		{view: "schedules", filter: "status", value: "DISABLED", path: "/project/acme/schedule"},
		{view: "runs", filter: "schedule_id", value: schedID, path: "/project/acme/schedule/" + schedID + "/history", notInQuery: true},
		{view: "backups", filter: "resource_id", value: resID, path: "/project/acme/backup"},
		{view: "backups", filter: "status", value: "FAILED", path: "/project/acme/backup"},
		{view: "restores", filter: "backup_id", value: backupID, path: "/project/acme/restore"},
		{view: "activity", filter: "kind", value: "write", path: "/activity-log", extra: map[string]string{"project_id": acmeID}},
		{view: "accounts", filter: "type", value: "SERVICE_ACCOUNT", path: "/account"},
		{view: "tokens", filter: "account_id", value: meID, path: "/account/" + meID + "/token", notInQuery: true},
		{view: "tokens", path: "/account/" + meID + "/token"},
	} {
		t.Run(c.view+" "+c.filter, func(t *testing.T) {
			api, platform := fullAPI(t)
			v := viewNamed(t, api, c.view)
			q := Query{Project: "acme", Page: 2, PerPage: 50, OrderField: "created_at", Desc: true}
			if c.filter != "" {
				require.Contains(t, v.Filters, c.filter)
				q.Filters = map[string]string{c.filter: c.value}
			}

			page, err := v.Fetch(context.Background(), q)

			require.NoError(t, err)
			require.NotEmpty(t, page.Rows)
			require.Equal(t, len(page.Rows), page.Total)
			query, ok := platform.query(c.path)
			require.True(t, ok, "no request to %s in %v", c.path, platform.requests())
			require.Equal(t, "2", query.Get("page"))
			require.Equal(t, "50", query.Get("per_page"))
			require.Equal(t, "created_at", query.Get("order_field"))
			require.Equal(t, "DESC", query.Get("order_direction"))
			if c.filter != "" && !c.notInQuery {
				require.Equal(t, c.value, query.Get(c.filter))
			}
			for k, want := range c.extra {
				require.Equal(t, want, query.Get(k), k)
			}
		})
	}
}

func TestViews_ProjectNeeded(t *testing.T) {
	for _, name := range []string{"connections", "resources", "schedules", "runs", "backups", "restores", "activity", "members"} {
		t.Run(name, func(t *testing.T) {
			api, platform := fullAPI(t)

			_, err := viewNamed(t, api, name).Fetch(context.Background(), Query{Page: 1, PerPage: 100, Filters: map[string]string{"schedule_id": schedID}})

			require.ErrorIs(t, err, errNoProject)
			require.Empty(t, platform.requests())
		})
	}
}

func TestRunsView_NeedsASchedule(t *testing.T) {
	api, platform := fullAPI(t)

	_, err := viewNamed(t, api, "runs").Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100})

	require.ErrorContains(t, err, "schedule")
	require.Empty(t, platform.requests())
}

func TestBackupsView_ResolvesAShortRunID(t *testing.T) {
	ask := func(t *testing.T, runID string) (Page, *fake) {
		t.Helper()
		api, platform := fullAPI(t)
		page, err := viewNamed(t, api, "backups").Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100, Filters: map[string]string{"run_id": runID}})
		require.NoError(t, err)
		return page, platform
	}

	t.Run("short id of a run", func(t *testing.T) {
		page, platform := ask(t, "abc123")
		require.NotEmpty(t, page.Rows)
		require.True(t, platform.has("/project/shop/backup", "run_id", runUUID), "%v", platform.requests())
	})

	t.Run("short id of no run", func(t *testing.T) {
		page, platform := ask(t, "zzz")
		require.Empty(t, page.Rows)
		require.Zero(t, page.Total)
		require.False(t, slices.ContainsFunc(platform.requests(), func(r request) bool { return r.Query.Has("run_id") }))
	})

	t.Run("uuid goes as it is", func(t *testing.T) {
		_, platform := ask(t, runUUID)
		require.Len(t, platform.requests(), 1, "no lookup of the run ids")
		require.True(t, platform.has("/project/shop/backup", "run_id", runUUID))
	})
}

func TestExplain_ResourceTags(t *testing.T) {
	api, _ := fullAPI(t)
	explain := viewNamed(t, api, "resources").Explain

	require.NotContains(t, explain(row(t, `{"tags":[]}`)), "tags", "no tags: the field stays as it is")
	require.Equal(t, "env:prod", explain(row(t, `{"tags":[{"key":"env","value":["prod"]}]}`))["tags"])
	require.Equal(t,
		"env:prod, team:a, team:b, owner",
		explain(row(t, `{"tags":[{"key":"env","value":["prod"]},{"key":"team","value":["a","b"]},{"key":"owner","value":[]}]}`))["tags"],
	)
}

func TestExplain_BackupRestore(t *testing.T) {
	api, _ := fullAPI(t)
	explain := viewNamed(t, api, "backups").Explain

	for name, c := range map[string]struct{ doc, want string }{
		"restorable":                     {`{"status":"AVAILABLE","restorable":true}`, "This backup can be restored"},
		"not scanned yet":                {`{"status":"AVAILABLE","restorable":false,"created_internally":true}`, "No scan has checked this backup for restore yet"},
		"scanned, connection down":       {`{"status":"AVAILABLE","restorable":false,"created_internally":true,"last_seen_at":"2026-12-26T00:00:00Z"}`, "The connection is down or not allowed to restore this backup"},
		"found in the cloud, not ours":   {`{"status":"AVAILABLE","restorable":false,"created_internally":false}`, "The connection is down or not allowed to restore this backup"},
		"failed":                         {`{"status":"FAILED","restorable":false}`, "The backup failed"},
		"deleted":                        {`{"status":"DELETED","restorable":false}`, "The backup was deleted"},
		"missing":                        {`{"status":"MISSING","restorable":false}`, "The backup is missing in the cloud"},
		"queued":                         {`{"status":"QUEUED","restorable":false}`, "The backup isn't ready yet"},
		"pending":                        {`{"status":"PENDING","restorable":false}`, "The backup isn't ready yet"},
		"a status the CLI does not know": {`{"status":"NEWER","restorable":true}`, "The backup isn't ready yet"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, c.want, explain(row(t, c.doc))["restore"])
		})
	}
}

func TestBackupsView_LooksUpAShortRunOnce(t *testing.T) {
	api, platform := fullAPI(t)
	backups := viewNamed(t, api, "backups")

	for range 3 {
		page, err := backups.Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100, Filters: map[string]string{"run_id": "abc123"}})
		require.NoError(t, err)
		require.NotEmpty(t, page.Rows)
	}

	lookups := 0
	for _, r := range platform.requests() {
		if r.Path == "/project/shop/backup" && !r.Query.Has("run_id") {
			lookups++
		}
	}
	require.Equal(t, 1, lookups, "every refresh would list all the backups again")
}

func TestBackupsView_LooksUpAShortRunWithoutBackupsOnce(t *testing.T) {
	api, platform := fullAPI(t)
	backups := viewNamed(t, api, "backups")

	for range 2 {
		page, err := backups.Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100, Filters: map[string]string{"run_id": "ffffff"}})
		require.NoError(t, err)
		require.Empty(t, page.Rows)
	}

	lookups := 0
	for _, r := range platform.requests() {
		if r.Path == "/project/shop/backup" {
			lookups++
		}
	}
	require.Equal(t, 1, lookups, "a run with no backup would list every backup of the project on each refresh")
}

func TestActivityView_ProjectAnswerThatIsNotJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "a proxy page")
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	_, err = viewNamed(t, api, "activity").Fetch(context.Background(), Query{Project: "shop", Page: 1, PerPage: 100})

	require.Error(t, err)
}
