package action_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

const (
	liveConnection = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	goneConnection = "dddddddd-dddd-dddd-dddd-dddddddddddd"
)

func schedule(id, selector string) string {
	return fmt.Sprintf(`{"id":%q,"name":"s","cron_expression":"0 2 * * *","status":"ENABLED","newer":"field","selector":%s,"settings":{},"next_run":"2026-12-26T02:00:00Z"}`, id, selector)
}

// schedulesAPI serves the given schedules and one live connection, and counts the reads of the connection list.
func schedulesAPI(t *testing.T, schedules ...string) (action.Fetch, *atomic.Int32) {
	t.Helper()
	var connectionReads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/project/acme/schedule":
			list := `{"data":[`
			for i, s := range schedules {
				if i > 0 {
					list += ","
				}
				list += s
			}
			_, _ = io.WriteString(w, list+fmt.Sprintf(`],"meta":{"total":%d}}`, len(schedules)))
		case "/project/acme/connection":
			connectionReads.Add(1)
			_, _ = io.WriteString(w, fmt.Sprintf(`{"data":[{"id":%q,"name":"prod","provider_kind":"aws","status":"AVAILABLE"}],"meta":{"total":1}}`, liveConnection))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return action.ScheduleFetch(api, "acme", client.ScheduleGetParams{}), &connectionReads
}

func missing(t *testing.T, fetch action.Fetch) []map[string]any {
	t.Helper()
	body, status, err := fetch(context.Background(), &client.Pagination{})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	var list struct{ Data []map[string]any }
	require.NoError(t, json.Unmarshal(body, &list), string(body))
	return list.Data
}

func TestScheduleFetch_MarksDeletedConnections(t *testing.T) {
	const (
		none = "11111111-1111-1111-1111-111111111111"
		one  = "22222222-2222-2222-2222-222222222222"
		two  = "33333333-3333-3333-3333-333333333333"
	)
	fetch, reads := schedulesAPI(t,
		schedule(none, `{"tags":["env:prod"]}`),
		schedule(one, fmt.Sprintf(`{"connection_ids":[%q]}`, liveConnection)),
		schedule(two, fmt.Sprintf(`{"connection_ids":[%q,%q]}`, goneConnection, liveConnection)),
	)

	items := missing(t, fetch)

	require.Len(t, items, 3)
	require.NotContains(t, items[0], "missing_connection_ids", "a schedule that names no connection")
	require.NotContains(t, items[1], "missing_connection_ids", "a schedule whose connection exists")
	require.Equal(t, []any{goneConnection}, items[2]["missing_connection_ids"], "only the deleted connection of two")
	for _, item := range items {
		require.Equal(t, "field", item["newer"], "fields the CLI does not know stay")
	}
	require.EqualValues(t, 1, reads.Load(), "one read of the connections for the page")
}

func TestScheduleFetch_ReadsNoConnectionsWhenNoScheduleNamesOne(t *testing.T) {
	fetch, reads := schedulesAPI(t, schedule("11111111-1111-1111-1111-111111111111", `{}`))

	items := missing(t, fetch)

	require.Len(t, items, 1)
	require.NotContains(t, items[0], "missing_connection_ids")
	require.Zero(t, reads.Load())
}

func TestScheduleFetch_ConnectionsReadFailsStillListsSchedules(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/project/acme/schedule" {
			http.Error(w, `{"message":"down"}`, http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, fmt.Sprintf(`{"data":[%s],"meta":{"total":1}}`, schedule(id, fmt.Sprintf(`{"connection_ids":[%q]}`, goneConnection))))
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	items := missing(t, action.ScheduleFetch(api, "acme", client.ScheduleGetParams{}))

	require.Len(t, items, 1)
	require.Equal(t, id, items[0]["id"])
	require.NotContains(t, items[0], "missing_connection_ids")
}

func TestScheduleFetch_NoSchedules(t *testing.T) {
	fetch, reads := schedulesAPI(t)

	require.Empty(t, missing(t, fetch))
	require.Zero(t, reads.Load())
}
