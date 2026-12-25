package action_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var (
	project      = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	otherProject = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

func account(kind client.AccountType, grants ...client.PermissionsScope) client.AccountPermission {
	return client.AccountPermission{
		Account: client.Account{
			Id:        uuid.New(),
			Name:      "name",
			Type:      kind,
			Status:    "ACTIVE",
			CreatedAt: time.Now(),
		},
		PermissionsScope: grants,
	}
}

func grant(projectID uuid.UUID, permissions ...string) client.PermissionsScope {
	return client.PermissionsScope{ProjectId: projectID, Permissions: permissions}
}

// accountsAPI serves GET /account with the given status and accounts, and
// records the query of the request.
func accountsAPI(t *testing.T, status int, accounts ...client.AccountPermission) (*client.ClientWithResponses, *url.Values) {
	t.Helper()
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		require.NoError(t, json.NewEncoder(w).Encode(client.AccountPermissionsResponse{Data: accounts}))
	}))
	t.Cleanup(srv.Close)

	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api, &query
}

func ids(actions []action.Action) []string {
	out := make([]string, 0, len(actions))
	for _, a := range actions {
		out = append(out, a.ID)
	}
	return out
}

func requireViewingOnly(t *testing.T, actions []action.Action) {
	t.Helper()
	require.Contains(t, ids(actions), "backup.list")
	for _, a := range actions {
		require.Contains(t, []string{"", action.ProjectView}, a.Permission, "action %s is not a viewing action", a.ID)
	}
}

func TestOffered_PersonWithViewGrantGetsTheViewingActionsOfTheProject(t *testing.T) {
	api, query := accountsAPI(t, http.StatusOK, account(client.USER, grant(project, "project/view")))

	actions, reason := action.Offered(context.Background(), api, project)

	require.Empty(t, reason)
	require.Equal(t, "USER", query.Get("type"))
	require.Contains(t, ids(actions), "project.list")
	require.Contains(t, ids(actions), "backup.list")
	require.NotContains(t, ids(actions), "activity.list")
}

func TestOffered_ManagerGetsTheActionsThatNeedManage(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusOK, account(client.USER, grant(project, "project/view", "project/manage")))

	actions, reason := action.Offered(context.Background(), api, project)

	require.Empty(t, reason)
	require.Contains(t, ids(actions), "activity.list")
}

func TestOffered_GrantsOfAnotherProjectDoNotCount(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusOK, account(client.USER, grant(otherProject, "project/view", "project/manage")))

	actions, reason := action.Offered(context.Background(), api, project)

	require.Empty(t, reason, "a person with no grant here is known, not unknown")
	require.Contains(t, ids(actions), "project.list")
	require.NotContains(t, ids(actions), "backup.list")
	require.NotContains(t, ids(actions), "activity.list")
}

func TestOffered_PersonIsTheOnlyAccountOfTypeUSER(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusOK,
		account(client.SERVICEACCOUNT, grant(project, "project/view", "project/manage")),
		account(client.USER, grant(project, "project/view")),
		account(client.SERVICEACCOUNT, grant(project, "project/view", "project/manage")),
	)

	actions, reason := action.Offered(context.Background(), api, project)

	require.Empty(t, reason)
	require.NotContains(t, ids(actions), "activity.list", "the grants of the service accounts are not the person's")
}

func TestOffered_NoAccountOfTypeUSEROffersViewingActionsAndSaysWhy(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusOK, account(client.SERVICEACCOUNT, grant(project, "project/view", "project/manage")))

	actions, reason := action.Offered(context.Background(), api, project)

	require.Contains(t, reason, "0 accounts of type USER")
	requireViewingOnly(t, actions)
}

func TestOffered_TwoAccountsOfTypeUSEROffersViewingActionsAndSaysWhy(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusOK,
		account(client.USER, grant(project, "project/view", "project/manage")),
		account(client.USER, grant(project, "project/view", "project/manage")),
	)

	actions, reason := action.Offered(context.Background(), api, project)

	require.Contains(t, reason, "2 accounts of type USER")
	requireViewingOnly(t, actions)
}

func TestOffered_FailedRequestOffersViewingActionsAndSaysWhy(t *testing.T) {
	api, _ := accountsAPI(t, http.StatusInternalServerError)

	actions, reason := action.Offered(context.Background(), api, project)

	require.Contains(t, reason, "status 500")
	requireViewingOnly(t, actions)
}

func TestOffered_UnreachableAPIOffersViewingActionsAndSaysWhy(t *testing.T) {
	api, err := client.NewClientWithResponses("http://127.0.0.1:1")
	require.NoError(t, err)

	actions, reason := action.Offered(context.Background(), api, project)

	require.NotEmpty(t, reason)
	requireViewingOnly(t, actions)
}
