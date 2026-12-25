package action_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// uid is the id of the n-th item: the typed client parses ids as UUIDs.
func uid(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }

// pageLength as announced makes the API report the length of the page as the total,
// as platform does for resources, schedules and restores.
const pageLength = -1

// pagedAPI serves GET /project with `items` items, honouring page and per_page,
// and records the pages asked for. announced is the total the API reports.
func pagedAPI(t *testing.T, items, announced int) (action.Fetch, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		asked = append(asked, fmt.Sprintf("page=%d per_page=%d", page, perPage))

		data := []map[string]string{}
		for n := (page - 1) * perPage; n < min(page*perPage, items); n++ {
			data = append(data, map[string]string{"id": uid(n)})
		}
		total := announced
		if announced == pageLength {
			total = len(data)
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]int{"total": total}}))
	}))
	t.Cleanup(srv.Close)

	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return func(ctx context.Context, page *client.Pagination) ([]byte, int, error) {
		resp, err := api.ProjectGetWithResponse(ctx, &client.ProjectGetParams{Pagination: page})
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	}, &asked
}

func decode(t *testing.T, body []byte) (ids []string, total int) {
	t.Helper()
	var list struct {
		Data []struct{ ID string }
		Meta struct{ Total int }
	}
	require.NoError(t, json.Unmarshal(body, &list))
	for _, item := range list.Data {
		ids = append(ids, item.ID)
	}
	return ids, list.Meta.Total
}

func TestListAll_NoItems(t *testing.T) {
	fetch, asked := pagedAPI(t, 0, 0)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, total := decode(t, body)
	require.Empty(t, ids)
	require.Zero(t, total)
	require.Equal(t, []string{"page=1 per_page=1000"}, *asked)
	require.JSONEq(t, `{"data":[],"meta":{"total":0}}`, string(body), "an empty list is an empty array, never null")
}

func TestListAll_OnePage(t *testing.T) {
	fetch, asked := pagedAPI(t, 3, 3)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, total := decode(t, body)
	require.Equal(t, []string{uid(0), uid(1), uid(2)}, ids)
	require.Equal(t, 3, total)
	require.Len(t, *asked, 1)
}

func TestListAll_EveryPage(t *testing.T) {
	fetch, asked := pagedAPI(t, 2500, 2500)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, total := decode(t, body)
	require.Len(t, ids, 2500)
	require.Equal(t, uid(0), ids[0])
	require.Equal(t, uid(2499), ids[2499])
	require.Equal(t, 2500, total)
	require.Equal(t, []string{"page=1 per_page=1000", "page=2 per_page=1000", "page=3 per_page=1000"}, *asked)
}

func TestListAll_ExactMultipleOfPageSizeNeedsOneMorePageToSeeTheEnd(t *testing.T) {
	fetch, asked := pagedAPI(t, 2000, 2000)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, _ := decode(t, body)
	require.Len(t, ids, 2000)
	require.Len(t, *asked, 3)
}

func TestListAll_StopsOnAShortPageWhateverTheTotalSays(t *testing.T) {
	fetch, asked := pagedAPI(t, 5, 9999)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, total := decode(t, body)
	require.Len(t, ids, 5)
	require.Equal(t, 5, total, "the total is the number of items returned")
	require.Len(t, *asked, 1)
}

func TestListAll_TotalThatIsOnlyThePageLengthDoesNotEndTheWalk(t *testing.T) {
	fetch, asked := pagedAPI(t, 2500, pageLength)

	body, err := action.ListAll(context.Background(), fetch)

	require.NoError(t, err)
	ids, total := decode(t, body)
	require.Len(t, ids, 2500)
	require.Equal(t, 2500, total)
	require.Len(t, *asked, 3)
}

func TestListAll_APIErrorStopsTheWalk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"no access"}`))
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	_, err = action.ListAll(context.Background(), func(ctx context.Context, page *client.Pagination) ([]byte, int, error) {
		resp, err := api.ProjectGetWithResponse(ctx, &client.ProjectGetParams{Pagination: page})
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	})

	var apiErr *cli.APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	require.Contains(t, apiErr.Error(), "no access")
}

func TestListAll_NetworkErrorIsReturned(t *testing.T) {
	api, err := client.NewClientWithResponses("http://127.0.0.1:1")
	require.NoError(t, err)

	_, err = action.ListAll(context.Background(), func(ctx context.Context, page *client.Pagination) ([]byte, int, error) {
		resp, err := api.ProjectGetWithResponse(ctx, &client.ProjectGetParams{Pagination: page})
		if err != nil {
			return nil, 0, err
		}
		return resp.Body, resp.StatusCode(), nil
	})

	require.Error(t, err)
}

func TestFind_PicksTheItemWithTheID(t *testing.T) {
	list := []byte(`{"data":[{"id":"a","name":"one"},{"id":"b","name":"two"}],"meta":{"total":2}}`)

	item, err := action.Find(list, "b")

	require.NoError(t, err)
	require.JSONEq(t, `{"id":"b","name":"two"}`, string(item))
}

func TestFind_MissingIDIsErrNotFound(t *testing.T) {
	_, err := action.Find([]byte(`{"data":[{"id":"a"}],"meta":{"total":1}}`), "zzz")
	require.ErrorIs(t, err, action.ErrNotFound)
	require.Contains(t, err.Error(), "zzz")

	_, err = action.Find([]byte(`{"data":[],"meta":{"total":0}}`), "a")
	require.ErrorIs(t, err, action.ErrNotFound)
}
