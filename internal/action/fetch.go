package action

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// The builders below make the Fetch of each list, so the commands and the app send the same requests; editors apply to every request.

func ProjectFetch(api client.ClientWithResponsesInterface, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		resp, err := api.ProjectGetWithResponse(ctx, &client.ProjectGetParams{Pagination: pg}, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func MemberFetch(api client.ClientWithResponsesInterface, slug string, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		resp, err := api.ProjectAccountsGetWithResponse(ctx, slug, &client.ProjectAccountsGetParams{Pagination: pg}, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func ConnectionFetch(api client.ClientWithResponsesInterface, slug string, params client.ConnectionGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.ConnectionGetWithResponse(ctx, slug, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func ResourceFetch(api client.ClientWithResponsesInterface, slug string, params client.ResourceGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.ResourceGetWithResponse(ctx, slug, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

// ScheduleFetch also adds missing_connection_ids to a schedule that selects a connection the project no longer has.
func ScheduleFetch(api client.ClientWithResponsesInterface, slug string, params client.ScheduleGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.ScheduleGetWithResponse(ctx, slug, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		if cli.CheckStatus(resp.StatusCode(), resp.Body) != nil {
			return resp.Body, resp.StatusCode(), nil
		}
		body, err := markDeletedConnections(ctx, api, slug, resp.Body)
		if err != nil {
			return nil, 0, err
		}
		return body, resp.StatusCode(), nil
	}
}

func HistoryFetch(api client.ClientWithResponsesInterface, slug string, scheduleID uuid.UUID, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		resp, err := api.ScheduleGetHistoryWithResponse(ctx, slug, scheduleID, &client.ScheduleGetHistoryParams{Pagination: pg}, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func BackupFetch(api client.ClientWithResponsesInterface, slug string, params client.BackupGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.BackupGetWithResponse(ctx, slug, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func RestoreFetch(api client.ClientWithResponsesInterface, slug string, params client.RestoreGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.RestoreGetWithResponse(ctx, slug, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func ActivityFetch(api client.ClientWithResponsesInterface, params client.ActivityLogGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.ActivityLogGetWithResponse(ctx, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func AccountFetch(api client.ClientWithResponsesInterface, params client.AccountGetParams, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		params.Pagination = pg
		resp, err := api.AccountGetWithResponse(ctx, &params, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

func TokenFetch(api client.ClientWithResponsesInterface, accountID uuid.UUID, editors ...client.RequestEditorFn) Fetch {
	return func(ctx context.Context, pg *client.Pagination) ([]byte, int, error) {
		resp, err := api.AccountTokensGetWithResponse(ctx, accountID, &client.AccountTokensGetParams{Pagination: pg}, editors...)
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}
}

// markDeletedConnections adds missing_connection_ids to the schedules of a list body; the connections are read only when one selects a connection.
func markDeletedConnections(ctx context.Context, api client.ClientWithResponsesInterface, slug string, body []byte) ([]byte, error) {
	var list map[string]json.RawMessage
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("parse schedules: %w", err)
	}
	var schedules []map[string]json.RawMessage
	if err := json.Unmarshal(list["data"], &schedules); err != nil {
		return nil, fmt.Errorf("parse schedules: %w", err)
	}

	selected := make([][]string, len(schedules))
	named := false
	for i, schedule := range schedules {
		var selector struct {
			ConnectionIDs []string `json:"connection_ids"`
		}
		if raw, ok := schedule["selector"]; ok {
			if err := json.Unmarshal(raw, &selector); err != nil {
				return nil, fmt.Errorf("parse selector: %w", err)
			}
		}
		selected[i] = selector.ConnectionIDs
		named = named || len(selector.ConnectionIDs) > 0
	}
	if !named {
		return body, nil
	}

	all, err := ListAll(ctx, ConnectionFetch(api, slug, client.ConnectionGetParams{}))
	if err != nil {
		// The mark is extra information: a failed connection read leaves the schedules as the API sent them.
		return body, nil
	}
	var connections struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(all, &connections); err != nil {
		return nil, fmt.Errorf("parse connections: %w", err)
	}
	exists := make(map[string]bool, len(connections.Data))
	for _, c := range connections.Data {
		exists[c.ID] = true
	}

	for i, schedule := range schedules {
		gone := slices.DeleteFunc(selected[i], func(id string) bool { return exists[id] })
		if len(gone) == 0 {
			continue
		}
		if schedule["missing_connection_ids"], err = json.Marshal(gone); err != nil {
			return nil, fmt.Errorf("encode missing connections: %w", err)
		}
	}

	if list["data"], err = json.Marshal(schedules); err != nil {
		return nil, fmt.Errorf("encode schedules: %w", err)
	}
	out, err := json.Marshal(list)
	if err != nil {
		return nil, fmt.Errorf("encode schedules: %w", err)
	}
	return out, nil
}
