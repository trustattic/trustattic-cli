package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/client"
)

func projectsAPI(t *testing.T, status int, body string) (*client.ClientWithResponses, *url.Values) {
	t.Helper()
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, &query
}

func TestProjectsView_SendsPaginationToTheAPI(t *testing.T) {
	api, query := projectsAPI(t, http.StatusOK, `{"data":[{"id":"11111111-1111-1111-1111-111111111111","name":"Shop","slug":"shop","active":true,"newer":"field"}],"meta":{"total":7}}`)

	page, err := ProjectsView(api).Fetch(context.Background(), Query{Page: 2, PerPage: 50, OrderField: "name", Desc: true})
	require.NoError(t, err)

	require.Equal(t, "2", query.Get("page"))
	require.Equal(t, "50", query.Get("per_page"))
	require.Equal(t, "name", query.Get("order_field"))
	require.Equal(t, "DESC", query.Get("order_direction"))
	require.Equal(t, 7, page.Total)
	require.Equal(t, []Row{{"id": "11111111-1111-1111-1111-111111111111", "name": "Shop", "slug": "shop", "active": true, "newer": "field"}}, page.Rows)
}

func TestProjectsView_AscendingAndUnsorted(t *testing.T) {
	api, query := projectsAPI(t, http.StatusOK, `{"data":[],"meta":{"total":0}}`)

	_, err := ProjectsView(api).Fetch(context.Background(), Query{Page: 1, PerPage: 100, OrderField: "slug"})
	require.NoError(t, err)
	require.Equal(t, "ASC", query.Get("order_direction"))

	_, err = ProjectsView(api).Fetch(context.Background(), Query{Page: 1, PerPage: 100})
	require.NoError(t, err)
	require.False(t, query.Has("order_field"))
	require.False(t, query.Has("order_direction"))
}

func TestProjectsView_FailedRequestIsAnError(t *testing.T) {
	api, _ := projectsAPI(t, http.StatusUnauthorized, `{"code":"unauthorized","message":"bad token"}`)

	_, err := ProjectsView(api).Fetch(context.Background(), Query{Page: 1, PerPage: 100})
	require.ErrorContains(t, err, "401")
	require.ErrorContains(t, err, "bad token")
}
