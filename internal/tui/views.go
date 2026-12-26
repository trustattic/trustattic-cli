package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var (
	errNoProject  = errors.New("no project is open: open one on :projects")
	errNoSchedule = errors.New("runs belong to a schedule: open one on :schedules, or filter with /schedule_id=<id>")
)

// Views is every screen of the app, in the order of the design.
func Views(api client.ClientWithResponsesInterface) []View {
	return []View{
		ProjectsView(api), connectionsView(api), resourcesView(api), schedulesView(api), runsView(api), backupsView(api),
		restoresView(api), activityView(api), membersView(api), accountsView(api), tokensView(api),
	}
}

// NewApp builds the app on the connections of the project, or on the projects when none is set.
func NewApp(api client.ClientWithResponsesInterface, project string) *Model {
	views := Views(api)
	first := "projects"
	if project != "" {
		first = "connections"
	}
	i := slices.IndexFunc(views, func(v View) bool { return v.Name == first })
	return New(api, project, slices.Concat(views[i:], views[:i])...)
}

// withFilters adds the `/key=value` filters to a request, as the API's own query.
func withFilters(filters map[string]string) client.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		query := req.URL.Query()
		for k, v := range filters {
			query.Set(k, v)
		}
		req.URL.RawQuery = query.Encode()
		return nil
	}
}

// listPage reads the page q names through the action's fetch.
func listPage(ctx context.Context, q Query, fetch action.Fetch) (Page, error) {
	pg := &client.Pagination{Page: &q.Page, PerPage: &q.PerPage}
	if q.OrderField != "" {
		direction := "ASC"
		if q.Desc {
			direction = "DESC"
		}
		pg.OrderField, pg.OrderDirection = &q.OrderField, &direction
	}

	body, status, err := fetch(ctx, pg)
	if err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	if err := cli.CheckStatus(status, body); err != nil {
		return Page{}, fmt.Errorf("list: %w", err)
	}
	var list struct {
		Data []Row       `json:"data"`
		Meta client.Meta `json:"meta"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return Page{}, fmt.Errorf("parse list: %w", err)
	}
	return Page{Rows: list.Data, Total: list.Meta.Total}, nil
}

// inProject is the Fetch of a screen that needs a project.
func inProject(fetch func(ctx context.Context, q Query) (Page, error)) func(ctx context.Context, q Query) (Page, error) {
	return func(ctx context.Context, q Query) (Page, error) {
		if q.Project == "" {
			return Page{}, errNoProject
		}
		return fetch(ctx, q)
	}
}

// ProjectsView lists the projects the account can see. Enter opens one on its connections.
func ProjectsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "projects",
		Title:  "Projects",
		Action: "project.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "SLUG", Key: "slug"},
			{Title: "ACTIVE", Key: "active"},
		},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ProjectFetch(api, withFilters(q.Filters)))
		},
		Open: func(r Row) Target { return Target{Screen: "connections", Project: text(r["slug"])} },
	}
}

func connectionsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "connections",
		Title:  "Connections",
		Action: "connection.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "PROVIDER", Key: "provider_kind", NoSort: true},
			{Title: "STATUS", Key: "status", Status: true},
		},
		Filters: []string{"provider_kind", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ConnectionFetch(api, q.Project, client.ConnectionGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "resources", Scope: map[string]string{"connection_id": text(r["id"])}}
		},
	}
}

func resourcesView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "resources",
		Title:  "Resources",
		Action: "resource.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "TYPE", Key: "resource_type", NoSort: true},
			{Title: "PROVIDER", Key: "provider_kind"},
			{Title: "REGION", Key: "provider_region"},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "CREATED", Key: "created_at"},
		},
		Filters: []string{"provider_kind", "connection_id", "resource_type", "region", "provider_region", "tags", "has_backup_by_schedule_id", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ResourceFetch(api, q.Project, client.ResourceGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "backups", Scope: map[string]string{"resource_id": text(r["id"])}}
		},
		Explain: func(r Row) map[string]string {
			tags, _ := r["tags"].([]any)
			if len(tags) == 0 {
				return nil
			}
			var shown []string
			for _, t := range tags {
				tag, _ := t.(map[string]any)
				values, _ := tag["value"].([]any)
				if len(values) == 0 {
					shown = append(shown, text(tag["key"]))
				}
				for _, v := range values {
					shown = append(shown, text(tag["key"])+":"+text(v))
				}
			}
			return map[string]string{"tags": strings.Join(shown, ", ")}
		},
	}
}

func schedulesView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "schedules",
		Title:  "Schedules",
		Action: "schedule.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "CRON", Key: "cron_expression"},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "NEXT RUN", Key: "next_run"},
			{Title: "LAST RUN", Key: "last_run"},
			{Title: "DELETED CONNECTIONS", Key: "missing_connection_ids", NoSort: true},
		},
		Filters: []string{"status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.ScheduleFetch(api, q.Project, client.ScheduleGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "runs", Scope: map[string]string{"schedule_id": text(r["id"])}}
		},
	}
}

func runsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "runs",
		Title:  "Runs",
		Action: "schedule.history",
		Columns: []Column{
			{Title: "RUN", Key: "run_id"},
			{Title: "RUN AT", Key: "run_at"},
			{Title: "STATUS", Key: "status", Status: true},
		},
		Filters: []string{"schedule_id"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			id, err := uuid.Parse(q.Filters["schedule_id"])
			if err != nil {
				return Page{}, errNoSchedule
			}
			filters := maps.Clone(q.Filters)
			delete(filters, "schedule_id")
			return listPage(ctx, q, action.HistoryFetch(api, q.Project, id, withFilters(filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "backups", Scope: map[string]string{"run_id": text(r["run_id"])}}
		},
	}
}

func backupsView(api client.ClientWithResponsesInterface) View {
	// runs maps a project and a short run id to its lookup, so a refresh does not list the backups again; a run with no backup yet is looked up again after a minute.
	var runs sync.Map
	return View{
		Name:   "backups",
		Title:  "Backups",
		Action: "backup.list",
		Columns: []Column{
			{Title: "TYPE", Key: "backup_type"},
			{Title: "RESOURCE", Key: "provider_resource_id"},
			{Title: "REGION", Key: "provider_region"},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "RESTORABLE", Key: "restorable"},
			{Title: "CREATED", Key: "created_at"},
		},
		Filters: []string{"schedule_id", "resource_id", "connection_id", "run_id", "backup_type", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			if run := q.Filters["run_id"]; run != "" && uuid.Validate(run) != nil {
				lookup, _ := runs.Load(q.Project + "/" + run)
				known, _ := lookup.(runLookup)
				if known.id == "" {
					if time.Now().Before(known.retryAt) {
						return Page{}, nil
					}
					found, err := fullRunID(ctx, api, q.Project, run)
					if err != nil {
						return Page{}, err
					}
					known = runLookup{id: found, retryAt: time.Now().Add(time.Minute)}
					runs.Store(q.Project+"/"+run, known)
					if found == "" {
						return Page{}, nil
					}
				}
				q.Filters = maps.Clone(q.Filters)
				q.Filters["run_id"] = known.id
			}
			return listPage(ctx, q, action.BackupFetch(api, q.Project, client.BackupGetParams{}, withFilters(q.Filters)))
		}),
		Open: func(r Row) Target {
			return Target{Screen: "restores", Scope: map[string]string{"backup_id": text(r["id"])}}
		},
		Explain: func(r Row) map[string]string {
			reason := "This backup can be restored"
			switch status, _ := r["status"].(string); {
			case status == "FAILED":
				reason = "The backup failed"
			case status == "DELETED":
				reason = "The backup was deleted"
			case status == "MISSING":
				reason = "The backup is missing in the cloud"
			case status != "AVAILABLE":
				reason = "The backup isn't ready yet"
			case r["restorable"] == true:
			case r["created_internally"] == true && text(r["last_seen_at"]) == "":
				reason = "No scan has checked this backup for restore yet"
			default:
				reason = "The connection is down or not allowed to restore this backup"
			}
			return map[string]string{"restore": reason}
		},
	}
}

type runLookup struct {
	id      string
	retryAt time.Time
}

// fullRunID is the UUID of the run a schedule's history names by its short form (leading and trailing 0 and - cut); empty when no backup has it.
func fullRunID(ctx context.Context, api client.ClientWithResponsesInterface, project, short string) (string, error) {
	all, err := action.ListAll(ctx, action.BackupFetch(api, project, client.BackupGetParams{}))
	if err != nil {
		return "", fmt.Errorf("find run %s: %w", short, err)
	}
	var backups struct {
		Data []struct {
			RunID string `json:"run_id"`
		}
	}
	if err := json.Unmarshal(all, &backups); err != nil {
		return "", fmt.Errorf("parse backups: %w", err)
	}
	for _, b := range backups.Data {
		if b.RunID != "" && strings.Trim(strings.ToLower(b.RunID), "0-") == strings.Trim(strings.ToLower(short), "0-") {
			return b.RunID, nil
		}
	}
	return "", nil
}

func restoresView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "restores",
		Title:  "Restores",
		Action: "restore.list",
		Columns: []Column{
			{Title: "BACKUP", Key: "backup_id"},
			{Title: "RESOURCE", Key: "provider_resource_id", NoSort: true},
			{Title: "STATUS", Key: "status", Status: true},
			{Title: "CREATED", Key: "created_at"},
			{Title: "COMPLETED", Key: "completed_at"},
		},
		Filters: []string{"backup_id", "restored_resource_id", "original_resource_id", "status"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.RestoreFetch(api, q.Project, client.RestoreGetParams{}, withFilters(q.Filters)))
		}),
	}
}

// activityView shows the activity of the open project, as the web UI does.
func activityView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "activity",
		Title:  "Activity",
		Action: "activity.list",
		// The API documents no order fields for the activity log, so no column sorts.
		Columns: []Column{
			{Title: "WHEN", Key: "occurred_at", NoSort: true},
			{Title: "ACTION", Key: "action", NoSort: true},
			{Title: "KIND", Key: "kind", NoSort: true},
			{Title: "SUBJECT", Key: "subject", NoSort: true},
			{Title: "ERROR", Key: "error", NoSort: true},
		},
		Filters: []string{"account_id", "token_id", "action", "kind"},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			resp, err := api.ProjectSlugGetWithResponse(ctx, q.Project, &client.ProjectSlugGetParams{})
			if err != nil {
				return Page{}, fmt.Errorf("read project: %w", err)
			}
			if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
				return Page{}, fmt.Errorf("read project: %w", err)
			}
			if resp.JSON200 == nil {
				return Page{}, errors.New("read project: the answer is not JSON")
			}
			filters := maps.Clone(q.Filters)
			if filters == nil {
				filters = map[string]string{}
			}
			filters["project_id"] = resp.JSON200.Id.String()
			return listPage(ctx, q, action.ActivityFetch(api, client.ActivityLogGetParams{}, withFilters(filters)))
		}),
	}
}

func membersView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "members",
		Title:  "Members",
		Action: "member.list",
		ID:     "account.id",
		Columns: []Column{
			{Title: "NAME", Key: "account.name", NoSort: true},
			{Title: "EMAIL", Key: "account.email", NoSort: true},
			{Title: "TYPE", Key: "account.type", NoSort: true},
			{Title: "STATUS", Key: "account.status", Status: true, NoSort: true},
		},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.MemberFetch(api, q.Project, withFilters(q.Filters)))
		}),
	}
}

func accountsView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "accounts",
		Title:  "Accounts",
		Action: "account.list",
		ID:     "account.id",
		Columns: []Column{
			{Title: "NAME", Key: "account.name", NoSort: true},
			{Title: "EMAIL", Key: "account.email", NoSort: true},
			{Title: "TYPE", Key: "account.type", NoSort: true},
			{Title: "STATUS", Key: "account.status", Status: true, NoSort: true},
		},
		Filters: []string{"type"},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			return listPage(ctx, q, action.AccountFetch(api, client.AccountGetParams{}, withFilters(q.Filters)))
		},
		Open: func(r Row) Target {
			return Target{Screen: "tokens", Scope: map[string]string{"account_id": text(lookup(r, "account.id"))}}
		},
	}
}

// tokensView lists the tokens of an account: the one in the account_id filter, else your own.
func tokensView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:   "tokens",
		Title:  "Tokens",
		Action: "token.list",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "CREATED", Key: "created_at"},
			{Title: "EXPIRES", Key: "expire_at", NoSort: true},
			{Title: "REVOKED", Key: "revoked_at"},
		},
		Filters: []string{"account_id"},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			var id uuid.UUID
			if given := q.Filters["account_id"]; given != "" {
				var err error
				if id, err = uuid.Parse(given); err != nil {
					return Page{}, fmt.Errorf("account_id: %w", err)
				}
			} else {
				own, err := action.OwnAccount(ctx, api)
				if err != nil {
					return Page{}, err
				}
				id = own.Account.Id
			}
			filters := maps.Clone(q.Filters)
			delete(filters, "account_id")
			return listPage(ctx, q, action.TokenFetch(api, id, withFilters(filters)))
		},
	}
}
