package cli_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

func TestNewAPIClient_SendsAuthTokenHeader(t *testing.T) {
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Auth-Token")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	t.Setenv("TRUSTATTIC_API_URL", srv.URL)
	t.Setenv("TRUSTATTIC_TOKEN", "svc-abc123")

	c, err := cli.NewAPIClient(cli.Config{})
	require.NoError(t, err)

	_, err = c.CommonHealthcheckWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, "svc-abc123", gotHeader)
}

// retryServer answers each request with the next status of statuses, the last
// one repeating, and counts the requests. A status of 0 drops the connection.
func retryServer(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := statuses[min(int(calls.Add(1))-1, len(statuses)-1)]
		if status == 0 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TRUSTATTIC_API_URL", srv.URL)
	t.Setenv("TRUSTATTIC_TOKEN", "svc-abc123")
	return srv, &calls
}

func TestNewAPIClient_RetriesReadsOnGatewayErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			_, calls := retryServer(t, status, http.StatusOK)
			c, err := cli.NewAPIClient(cli.Config{})
			require.NoError(t, err)

			resp, err := c.CommonHealthcheckWithResponse(context.Background())
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode())
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func TestNewAPIClient_RetriesReadsTwice(t *testing.T) {
	_, calls := retryServer(t, http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusOK)
	c, err := cli.NewAPIClient(cli.Config{})
	require.NoError(t, err)

	resp, err := c.CommonHealthcheckWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode())
	require.EqualValues(t, 3, calls.Load())
}

func TestNewAPIClient_GivesUpAfterTwoRetriesAndReturnsTheLastResponse(t *testing.T) {
	_, calls := retryServer(t, http.StatusServiceUnavailable)
	c, err := cli.NewAPIClient(cli.Config{})
	require.NoError(t, err)

	resp, err := c.CommonHealthcheckWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode())
	require.EqualValues(t, 3, calls.Load())
}

func TestNewAPIClient_RetriesReadsOnNetworkError(t *testing.T) {
	_, calls := retryServer(t, 0, http.StatusOK)
	c, err := cli.NewAPIClient(cli.Config{})
	require.NoError(t, err)

	resp, err := c.CommonHealthcheckWithResponse(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode())
	require.EqualValues(t, 2, calls.Load())
}

func TestNewAPIClient_DoesNotRetryOtherStatuses(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			_, calls := retryServer(t, status, http.StatusOK)
			c, err := cli.NewAPIClient(cli.Config{})
			require.NoError(t, err)

			resp, err := c.CommonHealthcheckWithResponse(context.Background())
			require.NoError(t, err)
			require.Equal(t, status, resp.StatusCode())
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestNewAPIClient_NeverRetriesWrites(t *testing.T) {
	for name, statuses := range map[string][]int{
		"gateway error": {http.StatusServiceUnavailable, http.StatusOK},
		"network error": {0, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			_, calls := retryServer(t, statuses...)
			c, err := cli.NewAPIClient(cli.Config{})
			require.NoError(t, err)

			_, _ = c.ProjectPostWithBodyWithResponse(context.Background(), &client.ProjectPostParams{}, "application/json", strings.NewReader(`{}`))
			require.EqualValues(t, 1, calls.Load())
		})
	}
}
